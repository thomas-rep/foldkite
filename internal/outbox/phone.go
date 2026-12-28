// SPDX-License-Identifier: GPL-3.0-only

package outbox

import (
	"cmp"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"foldkite/internal/files"
)

// This file is the side the phones see.

// File is what a phone is offered.
type File struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256,omitempty"`
}

type offer struct {
	File
	entry
	since int64
}

// offers lists what is waiting for a phone, in the order it was sent.
func (o *Outbox) offers(phone string) ([]offer, error) {
	entries, err := o.entries()
	if err != nil {
		return nil, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.expire()
	var out []offer
	for _, e := range entries {
		p := o.parcels[e.id]
		if p == nil {
			continue
		}
		if t := p.To[phone]; t != nil && t.State == Waiting {
			out = append(out, offer{File{ID: t.id(e.id), Name: e.name, Size: e.info.Size()}, e, t.Since})
		}
	}
	slices.SortStableFunc(out, func(a, b offer) int { return cmp.Compare(a.since, b.since) })
	return out, nil
}

// Waiting lists the files waiting for a phone, without checksums. It is cheap
// enough to be called every few seconds.
func (o *Outbox) Waiting(phone string) ([]File, error) {
	offers, err := o.offers(phone)
	list := make([]File, 0, len(offers))
	for _, f := range offers {
		list = append(list, f.File)
	}
	return list, err
}

// WaitingWithHashes is Waiting with checksums, for a phone about to download.
func (o *Outbox) WaitingWithHashes(phone string) ([]File, error) {
	offers, err := o.offers(phone)
	if err != nil {
		return nil, err
	}
	list := make([]File, 0, len(offers))
	for _, f := range offers {
		if f.SHA256, err = o.hash(f.entry); err != nil {
			continue // it was just deleted, or another program is writing it
		}
		list = append(list, f.File)
	}
	return list, nil
}

// hash reads a file only once, also over restarts: many large files may wait.
func (o *Outbox) hash(e entry) (string, error) {
	o.mu.Lock()
	p := o.parcels[e.id]
	if p != nil && p.Sum != "" {
		defer o.mu.Unlock()
		return p.Sum, nil
	}
	o.mu.Unlock()
	sum, _, err := files.Hash(filepath.Join(o.dir, e.name))
	if err != nil {
		return "", err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if p := o.parcels[e.id]; p != nil {
		p.Sum = sum // written to disk with the next change
	}
	return sum, nil
}

// Read opens a file for a phone it was sent to. The caller closes it.
func (o *Outbox) Read(phone, name string) (*os.File, os.FileInfo, error) {
	path, err := o.Path(name)
	if err != nil {
		return nil, nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, ErrUnknown
	}
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || !o.mayRead(phone, newEntry(fi)) {
		f.Close()
		return nil, nil, ErrUnknown
	}
	return f, fi, nil
}

func (o *Outbox) mayRead(phone string, e entry) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	p := o.parcels[e.id]
	if p == nil || p.To[phone] == nil {
		return false
	}
	if t := p.To[phone]; t.State == Missed { // it came back in the middle of the file
		t.State, t.Since = Waiting, time.Now().UnixMilli()
	}
	return true
}

// Progress notes how many bytes of a file a phone has fetched.
func (o *Outbox) Progress(phone, name string, offset int64) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.downloads[downloadKey{phone, name}] = download{offset, time.Now()}
}

// Active reports whether a phone is fetching a file right now.
func (o *Outbox) Active() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, d := range o.downloads {
		if time.Since(d.at) <= progressWindow {
			return true
		}
	}
	return false
}

// Received notes that a phone has a file, and forgets files that are gone.
func (o *Outbox) Received(phone, id string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	entries, err := o.entries() // locked, or a file sent just now would be missing and forgotten
	if err != nil {
		return err
	}
	kept, names := map[string]*parcel{}, map[string]bool{}
	for _, e := range entries {
		names[e.name] = true
		p := o.parcels[e.id]
		if p == nil {
			continue
		}
		kept[e.id] = p
		if t := p.To[phone]; t != nil && t.id(e.id) == id {
			t.State = Done
			delete(o.downloads, downloadKey{phone, e.name})
		}
	}
	o.parcels = kept
	maps.DeleteFunc(o.downloads, func(k downloadKey, _ download) bool { return !names[k.name] })
	return o.save()
}
