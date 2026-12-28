// SPDX-License-Identifier: GPL-3.0-only

package store

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"foldkite/internal/files"
)

// Users move the folders Photos and Files, together with a change of folder or
// just so. As long as they end up in a place Foldkite knows, files are found.

// reachablePlaces remembers for a moment which places exist. Asking for a drive
// that is not connected can take long, and the window asks for many files.
type reachablePlaces struct {
	list []string
	at   time.Time
}

const placesLast = 2 * time.Second

// rootOf returns the folder a file was received into.
func (s *Store) rootOf(r Record) string {
	if r.Root == "" {
		return s.root
	}
	return r.Root
}

func placeKey(root, path string) string { return strings.ToLower(filepath.Clean(root) + "|" + path) }

// PathOf returns where a received file is, or where it was put if it is gone.
func (s *Store) PathOf(r Record) string {
	recorded := s.rootOf(r)
	path := filepath.Join(recorded, filepath.FromSlash(r.Path))
	if _, err := os.Stat(path); err == nil {
		return path
	}
	for _, place := range s.places() {
		if place == recorded || s.isPlaced(place, r.Path) { // that is another file
			continue
		}
		moved := filepath.Join(place, filepath.FromSlash(r.Path))
		if fi, err := os.Stat(moved); err == nil && fi.Mode().IsRegular() && fi.Size() == r.Size {
			return moved
		}
	}
	return path
}

func (s *Store) isPlaced(root, path string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.placed[placeKey(root, path)]
	return ok
}

// places lists the folders that may hold Photos and Files: this one and earlier
// ones. A folder the user chooses gets a folder of ours inside; some users put
// their files next to that instead.
func (s *Store) places() []string {
	s.mu.Lock()
	known, former := s.reachable, slices.Clone(s.former)
	s.mu.Unlock()
	if time.Since(known.at) < placesLast {
		return known.list
	}
	var list []string // looked up without the lock, so that a slow drive holds up nobody else
	for _, root := range append([]string{s.root}, former...) {
		candidates := []string{root}
		if strings.EqualFold(filepath.Base(root), HomeFolder) {
			candidates = append(candidates, filepath.Dir(root))
		}
		for _, place := range candidates {
			if fi, err := os.Stat(place); err == nil && fi.IsDir() && !slices.Contains(list, place) {
				list = append(list, place)
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reachable = reachablePlaces{list, time.Now()}
	return list
}

// The records tell only which folders files were received into. Files may also
// have been moved to one where none was received, so all of them are kept.

func (s *Store) readPlaces() {
	b, err := os.ReadFile(filepath.Join(s.work, placesFile))
	if err != nil {
		return
	}
	var former []string
	if json.Unmarshal(b, &former) == nil {
		s.former = former
	}
}

// writePlaces notes in next that s was used before it.
func (s *Store) writePlaces(next *Store) error {
	former := slices.Clone(next.former)
	for _, root := range append([]string{s.root}, s.former...) {
		if root != next.root && !slices.Contains(former, root) {
			former = append(former, root)
		}
	}
	return files.WriteJSON(filepath.Join(next.work, placesFile), former)
}

// FormerState tells whether a folder used earlier can go.
type FormerState string

const (
	FormerUsed  FormerState = "used"  // holds received files
	FormerMixed FormerState = "mixed" // holds something that is not ours
	FormerEmpty FormerState = "empty" // nothing would be lost
)

// Former is a folder for received files that was used before this one.
type Former struct {
	Path  string      `json:"path"`
	State FormerState `json:"state"`
}

// Former lists the folders used earlier that still exist.
func (s *Store) Former() []Former {
	s.mu.Lock()
	roots := slices.Clone(s.former)
	s.mu.Unlock()
	list := []Former{}
	current, err := os.Stat(s.root)
	if err != nil {
		return list
	}
	for _, root := range roots {
		if fi, err := os.Stat(root); err == nil && Exists(root) && !os.SameFile(fi, current) {
			list = append(list, Former{root, stateOf(root)})
		}
	}
	return list
}

// stateOf looks at what is really there, not at the records, and in doubt says
// that a folder is needed.
func stateOf(root string) FormerState {
	entries, err := os.ReadDir(root)
	if err != nil {
		return FormerUsed
	}
	state := FormerEmpty
	for _, e := range entries {
		switch {
		case strings.EqualFold(e.Name(), photoFolder), strings.EqualFold(e.Name(), fileFolder):
			if holdsFiles(filepath.Join(root, e.Name())) {
				return FormerUsed
			}
		case e.Name() == workFolder, e.Name() == OutboxFolder, isLitter(e.Name()):
		default:
			state = FormerMixed
		}
	}
	return state
}

func holdsFiles(dir string) bool {
	err := filepath.WalkDir(dir, func(_ string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !e.IsDir() && !isLitter(e.Name()) {
			return fs.ErrExist
		}
		return nil
	})
	return err != nil && !errors.Is(err, fs.ErrNotExist)
}

// isLitter recognises what Explorer and the Finder leave behind.
func isLitter(name string) bool {
	return slices.ContainsFunc([]string{"desktop.ini", "Thumbs.db", ".DS_Store"}, func(litter string) bool { return strings.EqualFold(name, litter) })
}
