// SPDX-License-Identifier: GPL-3.0-only

package server

import (
	"cmp"
	"slices"
	"sync"
	"time"

	"foldkite/internal/files"
	"foldkite/internal/store"
)

const (
	speedWindow = 4 * time.Second
	// uploadWindow is how long an upload is shown without news of it. The phone
	// announces the file again when it returns.
	uploadWindow = 20 * time.Second
	maxSamples   = 4096
)

// upload is a file arriving right now.
type upload struct {
	Key    string     `json:"key"`
	Name   string     `json:"name"`
	Kind   files.Kind `json:"kind"`
	Size   int64      `json:"size"`
	Offset int64      `json:"offset"`
	File   bool       `json:"file"` // chosen by hand, not from the photo library
	Auto   bool       `json:"-"`    // sent by an automatic backup
	Folder string     `json:"-"`
	From   string     `json:"from"` // ID of the phone

	seen time.Time
}

type sample struct {
	at    time.Time
	bytes int64
}

// activity is what the window shows about files on their way to this PC.
type activity struct {
	mu      sync.Mutex
	uploads map[string]*upload
	samples []sample  // oldest first
	moved   time.Time // the last sign of a transfer, in either direction
}

func (a *activity) begin(it store.Item, offset int64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.uploads == nil {
		a.uploads = map[string]*upload{}
	}
	a.uploads[it.Key] = &upload{Key: it.Key, Name: files.SafeName(it.Name), Kind: files.KindOf(it.Name), Size: it.Size,
		Offset: offset, File: it.Kind == store.KindFile, Auto: it.Auto, Folder: it.Folder, From: it.From, seen: time.Now()}
	a.moved = time.Now()
}

// progress notes that a chunk brought a file up to offset.
func (a *activity) progress(key string, offset, chunk int64) {
	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.moved = now
	if u := a.uploads[key]; u != nil {
		u.Offset, u.seen = max(u.Offset, offset), now // answers can overtake each other
	}
	if len(a.samples) >= maxSamples { // nobody asks for the speed while the window is closed
		a.samples = slices.Clone(a.samples[maxSamples/2:])
	}
	a.samples = append(a.samples, sample{now, chunk})
}

func (a *activity) finish(key string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.moved = time.Now()
	delete(a.uploads, key)
}

// find returns what is known about a file that is arriving.
func (a *activity) find(key string) (u upload, ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if p := a.uploads[key]; p != nil {
		return *p, true
	}
	return upload{}, false
}

// touch notes a transfer that is not an upload, or that takes long.
func (a *activity) touch() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.moved = time.Now()
}

func (a *activity) movedWithin(d time.Duration) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return !a.moved.IsZero() && time.Since(a.moved) < d
}

// receiving reports whether a file is on its way to this PC.
func (a *activity) receiving() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, u := range a.uploads {
		if time.Since(u.seen) <= uploadWindow {
			return true
		}
	}
	return false
}

// current returns the files arriving now and the speed in bytes per second.
func (a *activity) current() (uploads []upload, speed int64) {
	now := time.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	uploads = []upload{}
	for key, u := range a.uploads {
		if now.Sub(u.seen) > uploadWindow {
			delete(a.uploads, key)
			continue
		}
		uploads = append(uploads, *u)
	}
	slices.SortFunc(uploads, func(a, b upload) int { return cmp.Compare(a.Key, b.Key) })

	a.samples = slices.DeleteFunc(a.samples, func(s sample) bool { return now.Sub(s.at) > speedWindow })
	var sum int64
	for _, s := range a.samples {
		sum += s.bytes
	}
	return uploads, int64(float64(sum) / speedWindow.Seconds())
}
