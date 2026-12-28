// SPDX-License-Identifier: GPL-3.0-only

// Package outbox sends files from this PC to phones.
//
// Each file remembers the phones it was sent to and which of them have it. A
// phone fetches what is waiting for it, and only that: a file never goes to a
// phone it was not sent to. One that is away gets it when it returns, but not by
// surprise long after: then it has missed the file until the user sends it again.
package outbox

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"foldkite/internal/files"
	"foldkite/internal/phones"
)

const (
	// missedAfter is how long a file waits for a phone.
	missedAfter = 7 * 24 * time.Hour
	// progressWindow is how long the window shows a download without news of it.
	progressWindow = 20 * time.Second
	spareSpace     = 100 << 20 // left free on the disk

	stateFile       = "outbox.json"
	legacyStateFile = "delivered.json" // written by versions that knew only one phone
	incomingPrefix  = ".incoming-"
)

var (
	// ErrNoTarget means that none of the chosen phones is paired.
	ErrNoTarget = errors.New("no phone to send to")
	// ErrUnknown means that there is no such file, or not for this phone.
	ErrUnknown = errors.New("unknown file")
	// ErrInvalid means that a name cannot belong to a file in the outbox.
	ErrInvalid = errors.New("invalid file name")
	// ErrSpace means that the disk has no room for the waiting files.
	ErrSpace = errors.New("not enough free space")
)

// State is how far a file has got on its way to one phone.
type State string

const (
	Waiting State = "waiting"
	Done    State = "done"
	Missed  State = "missed" // the phone has not come for the file in time
)

// parcel is a file in the outbox and the phones it was sent to.
type parcel struct {
	At  int64              `json:"at"`  // when it was last sent, Unix milliseconds
	Old bool               `json:"old"` // delivered before phones were told apart
	Sum string             `json:"sum"` // SHA-256 in hex, empty until somebody asks
	To  map[string]*target `json:"to"`  // by phone ID
}

type target struct {
	State State `json:"state"`
	Since int64 `json:"since"` // Unix milliseconds
	// Count is part of the ID the phone sees, so that the same file can be sent twice.
	Count int `json:"count"`
}

func (t *target) id(file string) string { return fmt.Sprintf("%s|%d", file, t.Count) }

type download struct {
	offset int64
	at     time.Time
}

type downloadKey struct{ phone, name string }

// Outbox is safe for use by several goroutines.
type Outbox struct {
	dir       string
	statePath string
	phones    *phones.Registry

	// mu may be held while calling phones, never the other way round.
	mu        sync.Mutex
	parcels   map[string]*parcel // by the ID of the file
	downloads map[downloadKey]download

	naming sync.Mutex // serialises choosing a free name and renaming onto it
}

// Open prepares the folder dir and reads the state kept in workFolder.
func Open(dir, workFolder string, registry *phones.Registry) (*Outbox, error) {
	o := &Outbox{dir: dir, statePath: filepath.Join(workFolder, stateFile), phones: registry,
		parcels: map[string]*parcel{}, downloads: map[downloadKey]download{}}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	o.removeIncomplete()
	if b, err := os.ReadFile(o.statePath); err == nil {
		if err := json.Unmarshal(b, &o.parcels); err != nil || o.parcels == nil {
			log.Printf("%s: %v; starting over", o.statePath, err)
			o.parcels = map[string]*parcel{}
		}
		return o, nil
	}
	var ids []string
	if b, err := os.ReadFile(filepath.Join(workFolder, legacyStateFile)); err == nil && json.Unmarshal(b, &ids) == nil {
		for _, id := range ids {
			o.parcels[id] = &parcel{Old: true}
		}
	}
	return o, nil
}

// removeIncomplete deletes files whose copying was cut short when the program
// was last stopped.
func (o *Outbox) removeIncomplete() {
	entries, _ := os.ReadDir(o.dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), incomingPrefix) {
			_ = os.Remove(filepath.Join(o.dir, e.Name()))
		}
	}
}

// save is called with o.mu held.
func (o *Outbox) save() error { return files.WriteJSON(o.statePath, o.parcels) }

// Path returns where a file in the outbox is, if the name can belong to one.
func (o *Outbox) Path(name string) (string, error) {
	if name == "" || name != files.SafeName(name) {
		return "", ErrInvalid
	}
	return filepath.Join(o.dir, name), nil
}

// CheckSpace returns ErrSpace if a file of this size does not fit on the disk. It
// saves the user from waiting for a large copy that has to fail.
func (o *Outbox) CheckSpace(size int64) error {
	if free, err := files.FreeSpace(o.dir); err == nil && free-spareSpace < size {
		return ErrSpace
	}
	return nil
}

// Add stores a file and sends it to phones. They need not be online.
func (o *Outbox) Add(name string, content io.Reader, to []string) error {
	if to = o.paired(to); len(to) == 0 {
		return ErrNoTarget
	}
	// Hidden files are not offered to phones. Without the dot the name may need another look.
	name = files.SafeName(strings.TrimLeft(files.SafeName(name), ". "))
	f, err := os.CreateTemp(o.dir, incomingPrefix+"*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // no effect after the rename
	_, err = io.Copy(f, content)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	sum, size, err := files.Hash(f.Name())
	if err != nil {
		return err
	}
	o.naming.Lock()
	defer o.naming.Unlock()
	path, exists, err := files.FreePath(o.dir, name, sum, size)
	if err != nil {
		return err
	}
	if !exists {
		if err := os.Rename(f.Name(), path); err != nil {
			return err
		}
	}
	return o.send(path, sum, to)
}

// Send sends a file that is already in the outbox, again if a phone had it before.
func (o *Outbox) Send(name string, to []string) error {
	path, err := o.Path(name)
	if err != nil {
		return err
	}
	if to = o.paired(to); len(to) == 0 {
		return ErrNoTarget
	}
	return o.send(path, "", to)
}

func (o *Outbox) paired(ids []string) []string {
	var paired []string
	for _, p := range o.phones.List() {
		if slices.Contains(ids, p.ID) {
			paired = append(paired, p.ID)
		}
	}
	return paired
}

// send takes the checksum of the file if it is known.
func (o *Outbox) send(path, sum string, to []string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	e := newEntry(fi)
	now := time.Now().UnixMilli()
	o.mu.Lock()
	defer o.mu.Unlock()
	p := o.parcels[e.id]
	if p == nil {
		p = &parcel{}
		o.parcels[e.id] = p
	}
	if p.To == nil {
		p.To = map[string]*target{}
	}
	p.At, p.Old, p.Sum = now, false, cmp.Or(sum, p.Sum)
	for _, id := range to {
		count := 1
		if t := p.To[id]; t != nil {
			if t.State == Waiting { // already on its way
				t.Since = now
				continue
			}
			count = t.Count + 1
		}
		p.To[id] = &target{State: Waiting, Since: now, Count: count}
		delete(o.downloads, downloadKey{id, e.name})
	}
	return o.save()
}

// Forget drops what a removed phone has not received.
func (o *Outbox) Forget(phone string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, p := range o.parcels {
		if t := p.To[phone]; t != nil && t.State != Done {
			delete(p.To, phone)
		}
	}
	return o.save()
}

// entry is a file in the folder of the outbox.
type entry struct {
	id, name string
	info     os.FileInfo
}

func newEntry(fi os.FileInfo) entry {
	return entry{fmt.Sprintf("%s|%d|%d", fi.Name(), fi.Size(), fi.ModTime().UnixNano()), fi.Name(), fi}
}

func (o *Outbox) entries() ([]entry, error) {
	list, err := os.ReadDir(o.dir)
	if err != nil {
		return nil, err
	}
	var out []entry
	for _, e := range list {
		fi, err := e.Info()
		// Names a phone could not ask for, and files still being copied, stay hidden.
		if err != nil || !fi.Mode().IsRegular() || e.Name() != files.SafeName(e.Name()) || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		out = append(out, newEntry(fi))
	}
	return out, nil
}

// expire gives up on phones that have not come for a file. It is called with o.mu
// held.
func (o *Outbox) expire() {
	changed := false
	for _, p := range o.parcels {
		for _, t := range p.To {
			if t.State == Waiting && time.Since(time.UnixMilli(t.Since)) > missedAfter {
				t.State = Missed
				changed = true
			}
		}
	}
	if changed {
		if err := o.save(); err != nil {
			log.Printf("outbox: %v", err)
		}
	}
}
