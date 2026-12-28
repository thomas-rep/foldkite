// SPDX-License-Identifier: GPL-3.0-only

// Package notices collects what has arrived, so that the user is told once about
// everything that came together and not once for every file.
package notices

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"foldkite/internal/files"
)

// quiet is how long nothing must have arrived before the user is told.
const quiet = 8 * time.Second

// Arrival is a file that has just been received.
type Arrival struct {
	Name   string
	Folder string // of a photo, such as "2026-12"
	File   bool   // chosen by hand, not from the photo library
	From   string // ID of the phone
}

// Batch is what arrived together.
type Batch struct {
	Photos, Videos int      // a Live Photo or an edited photo counts once
	Files          []string // their names
	From           []string // IDs of the phones
	Texts          int      // if there are any, the rest is empty
}

// Notices is safe for use by several goroutines.
type Notices struct {
	path string // where the user's choice is kept

	mu     sync.Mutex
	choice choice
	photos map[string]bool // whether it is a photo or only a video
	files  []string
	from   []string
	last   time.Time

	texts     int
	textsFrom []string
}

type choice struct {
	Off bool `json:"off"`
}

// Open reads the user's choice from a file.
func Open(path string) *Notices {
	n := &Notices{path: path}
	b, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(b, &n.choice)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("%s: %v", path, err)
	}
	return n
}

// Enabled reports whether the user wants to be told.
func (n *Notices) Enabled() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return !n.choice.Off
}

// SetEnabled switches the notices on or off and remembers it.
func (n *Notices) SetEnabled(on bool) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	next := choice{Off: !on}
	if err := files.WriteJSON(n.path, next); err != nil {
		return err
	}
	n.choice = next
	n.clear()
	n.texts, n.textsFrom = 0, nil
	return nil
}

// Add notes a file.
func (n *Notices) Add(a Arrival) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.choice.Off {
		return
	}
	n.last = time.Now()
	if !slices.Contains(n.from, a.From) {
		n.from = append(n.from, a.From)
	}
	if a.File {
		n.files = append(n.files, a.Name)
		return
	}
	if n.photos == nil {
		n.photos = map[string]bool{}
	}
	// The parts of a Live Photo and the edited version share the name.
	name := strings.TrimSuffix(strings.TrimSuffix(a.Name, path.Ext(a.Name)), "_edited")
	key := a.From + "/" + a.Folder + "/" + name
	n.photos[key] = n.photos[key] || files.KindOf(a.Name) != files.Video
}

// AddText notes a text or link.
func (n *Notices) AddText(from string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.choice.Off {
		return
	}
	n.texts++
	if !slices.Contains(n.textsFrom, from) {
		n.textsFrom = append(n.textsFrom, from)
	}
}

// Take returns what has arrived, once, when nothing more seems to come. busy
// tells that a file is on its way. Texts do not wait for that: the user is about
// to paste them.
func (n *Notices) Take(busy bool) (b Batch, ok bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.texts > 0 {
		b = Batch{Texts: n.texts, From: n.textsFrom}
		n.texts, n.textsFrom = 0, nil
		return b, true
	}
	if busy || n.last.IsZero() || time.Since(n.last) < quiet {
		return Batch{}, false
	}
	b = Batch{Files: n.files, From: n.from}
	for _, isPhoto := range n.photos {
		if isPhoto {
			b.Photos++
		} else {
			b.Videos++
		}
	}
	n.clear()
	return b, true
}

func (n *Notices) clear() { n.photos, n.files, n.from, n.last = nil, nil, nil, time.Time{} }
