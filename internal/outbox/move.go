// SPDX-License-Identifier: GPL-3.0-only

package outbox

import (
	"errors"
	"io"
	"os"
	"path/filepath"

	"foldkite/internal/files"
)

// When the user chooses another folder, files that are still waiting for a phone
// come along. Those that have arrived stay behind.

// Move is a change that has been prepared. Exactly one of its methods is to be called.
type Move struct {
	from, to *Outbox
	added    []string // paths of new files
	old      []entry  // what they were made from
}

// TakeWaiting prepares taking over what waits in another outbox. That one stays
// as it is until Finish. After an error nothing has changed.
func (o *Outbox) TakeWaiting(from *Outbox) (*Move, error) {
	m := &Move{from: from, to: o}
	entries, err := from.entries()
	if err != nil { // its disk is gone, and the files with it
		return m, nil
	}
	for _, e := range entries {
		p := from.waitingParcel(e.id)
		if p == nil {
			continue
		}
		if err := m.take(e, p); err != nil {
			return nil, errors.Join(err, m.Undo())
		}
	}
	return m, nil
}

// waitingParcel returns a copy of a parcel if a phone still waits for it.
func (o *Outbox) waitingParcel(id string) *parcel {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.expire()
	p := o.parcels[id]
	if p == nil {
		return nil
	}
	c, isWaiting := *p, false
	c.To = map[string]*target{}
	for phone, t := range p.To {
		c.To[phone] = &target{t.State, t.Since, t.Count}
		isWaiting = isWaiting || t.State == Waiting
	}
	if !isWaiting {
		return nil
	}
	return &c
}

func (m *Move) take(e entry, p *parcel) error {
	sum, err := m.from.hash(e)
	if err != nil {
		return err
	}
	path, exists, err := files.FreePath(m.to.dir, e.name, sum, e.info.Size())
	if err != nil {
		return err
	}
	if !exists {
		if err := place(filepath.Join(m.from.dir, e.name), path, e.info); err != nil {
			return err
		}
		m.added = append(m.added, path)
	}
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	m.old = append(m.old, e)
	p.Sum = sum
	id := newEntry(fi).id // the same as before, unless the name was taken
	m.to.mu.Lock()
	defer m.to.mu.Unlock()
	if known := m.to.parcels[id]; known != nil { // this folder was in use before
		for phone, t := range known.To {
			if mine := p.To[phone]; mine == nil {
				p.To[phone] = t
			} else {
				mine.Count += t.Count
			}
		}
	}
	m.to.parcels[id] = p
	return nil
}

// place makes a file appear at another path, without copying if that is possible.
func place(from, to string, info os.FileInfo) error {
	if os.Link(from, to) == nil {
		return nil
	}
	if free, err := files.FreeSpace(filepath.Dir(to)); err == nil && free < info.Size() {
		return ErrSpace
	}
	source, err := os.Open(from)
	if err != nil {
		return err
	}
	defer source.Close()
	f, err := os.CreateTemp(filepath.Dir(to), incomingPrefix+"*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // no effect after the rename
	_, err = io.Copy(f, source)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := os.Chtimes(f.Name(), info.ModTime(), info.ModTime()); err != nil {
		return err
	}
	return os.Rename(f.Name(), to)
}

// Undo removes what TakeWaiting has added. The new outbox must not be used then.
func (m *Move) Undo() error {
	var problems []error
	for _, path := range m.added {
		problems = append(problems, os.Remove(path))
	}
	return errors.Join(problems...)
}

// Finish keeps the change and removes the files from where they were.
func (m *Move) Finish() error {
	if len(m.old) == 0 {
		return nil
	}
	m.to.mu.Lock()
	err := m.to.save()
	m.to.mu.Unlock()
	if err != nil {
		return err
	}
	m.from.mu.Lock()
	defer m.from.mu.Unlock()
	var problems []error
	for _, e := range m.old {
		delete(m.from.parcels, e.id)
		problems = append(problems, os.Remove(filepath.Join(m.from.dir, e.name)))
	}
	return errors.Join(append(problems, m.from.save())...)
}
