// SPDX-License-Identifier: GPL-3.0-only

package store

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"foldkite/internal/files"
)

// The user can choose another folder at any time. Files that have arrived stay
// where they are, but the new folder gets a list of all of them. Otherwise the
// phones would send everything once more.

// Exists reports whether root has been used as a folder for received files.
func Exists(root string) bool {
	_, err := os.Stat(filepath.Join(root, workFolder, indexFile))
	return err == nil
}

// Continue opens another folder that also knows what s has received. If that
// folder was in use before, what it knows is kept. s itself does not change, so
// after an error it can still be used.
func (s *Store) Continue(root string) (*Store, error) {
	next, err := Open(root)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	merged := next.received
	for key, r := range s.received {
		if known, ok := merged[key]; ok && known.At > r.At {
			continue
		}
		merged[key] = r.seenFrom(s.root, root)
	}
	s.mu.Unlock()
	records := make([]Record, 0, len(merged))
	for _, r := range merged {
		records = append(records, r)
	}
	slices.SortFunc(records, func(a, b Record) int { return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.Key, b.Key)) })

	if err := s.writePlaces(next); err != nil {
		return nil, errors.Join(err, next.Close())
	}
	if err := next.Close(); err != nil { // Windows does not replace open files
		return nil, err
	}
	if err := writeIndex(filepath.Join(root, workFolder, indexFile), records); err != nil {
		return nil, err
	}
	return Open(root)
}

// seenFrom changes a record of the folder from into one of the folder to.
func (r Record) seenFrom(from, to string) Record {
	if r.Root == "" {
		r.Root = from
	}
	if r.Root == to {
		r.Root = ""
	}
	return r
}

func writeIndex(path string, records []Record) error {
	return files.Replace(path, 0o644, func(f *os.File) error {
		w := json.NewEncoder(f)
		for _, r := range records {
			if err := w.Encode(r); err != nil {
				return err
			}
		}
		return nil
	})
}

// TakeUnfinished moves uploads that are not complete here from another store. On
// another disk they are dropped instead, and the phone starts them over.
func (s *Store) TakeUnfinished(from *Store) error {
	entries, err := os.ReadDir(from.work)
	if err != nil {
		return err
	}
	var problems []error
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		if key := e.Name()[:len(e.Name())-len(ext)]; !hashPattern.MatchString(key) || ext != ".part" && ext != ".json" {
			continue
		}
		old := filepath.Join(from.work, e.Name())
		if os.Rename(old, filepath.Join(s.work, e.Name())) != nil {
			problems = append(problems, os.Remove(old))
		}
	}
	return errors.Join(problems...)
}
