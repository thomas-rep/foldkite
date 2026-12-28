// SPDX-License-Identifier: GPL-3.0-only

package store

import (
	"cmp"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// The window shows photos in the order they arrived or in the order they were
// taken. Store.photos is the first one; this is the second.

// Taken returns when a photo was taken, in Unix milliseconds. Records of
// early versions do not say so, but the file has carried that date since it arrived.
// If the phone did not know it either, it is the time of arrival.
func (r Record) Taken(file os.FileInfo) int64 {
	switch {
	case r.Created > 0:
		return r.Created
	case file != nil:
		return file.ModTime().UnixMilli()
	}
	return r.At
}

// moment is the place of a photo in the order of taking.
type moment struct {
	at  int64
	key string // tells photos of the same moment apart
}

// newerFirst sorts moments.
func newerFirst(a, b moment) int { return cmp.Or(cmp.Compare(b.at, a.at), cmp.Compare(b.key, a.key)) }

func (m moment) String() string { return strconv.FormatInt(m.at, 10) + "_" + m.key }

func parseMoment(text string) (moment, bool) {
	at, key, ok := strings.Cut(text, "_")
	n, err := strconv.ParseInt(at, 10, 64)
	return moment{n, key}, ok && err == nil
}

// takenOrder is worked out when the window first asks for it and again when more
// photos have arrived.
type takenOrder struct {
	sync.Mutex
	moments  []moment // newest first
	arrivals int      // how many there were in Store.photos
	fromDisk map[string]int64
}

// PhotosTakenBefore returns the photos taken before a place in the order, newest
// first, and the place to go on at. That is empty after the oldest photo. An empty
// place means the newest photo. Places stay valid when more photos arrive.
func (s *Store) PhotosTakenBefore(place string) (list []Record, next string, err error) {
	start := 0
	s.taken.Lock()
	defer s.taken.Unlock()
	s.sortByTaken()
	moments := s.taken.moments
	if place != "" {
		last, ok := parseMoment(place)
		if !ok {
			return nil, "", ErrInvalid
		}
		at, found := slices.BinarySearchFunc(moments, last, newerFirst)
		if start = at; found {
			start++
		}
	}
	end := min(start+MaxRecent, len(moments))
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range moments[start:end] {
		if r, ok := s.received[m.key]; ok && !s.isRepeated(r) { // or it is just being sent again
			list = append(list, r)
		}
	}
	if end < len(moments) {
		next = moments[end-1].String()
	}
	return list, next, nil
}

// sortByTaken is called with s.taken locked.
func (s *Store) sortByTaken() {
	s.mu.Lock()
	arrivals := len(s.photos)
	if arrivals == s.taken.arrivals {
		s.mu.Unlock()
		return
	}
	records := make([]Record, 0, arrivals)
	for _, r := range s.received {
		if !r.isFile() {
			records = append(records, r)
		}
	}
	s.mu.Unlock()

	if s.taken.fromDisk == nil {
		s.taken.fromDisk = map[string]int64{}
	}
	moments := make([]moment, len(records))
	for i, r := range records {
		moments[i] = moment{s.takenAt(r), r.Key}
	}
	slices.SortFunc(moments, newerFirst)
	s.taken.moments, s.taken.arrivals = moments, arrivals
}

// takenAt looks at each file only once, because there can be many thousands.
func (s *Store) takenAt(r Record) int64 {
	if r.Created > 0 {
		return r.Created
	}
	at, known := s.taken.fromDisk[r.Key]
	if !known {
		file, err := os.Stat(s.PathOf(r))
		if err != nil {
			file = nil
		}
		at = r.Taken(file)
		s.taken.fromDisk[r.Key] = at
	}
	return at
}
