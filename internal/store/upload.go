// SPDX-License-Identifier: GPL-3.0-only

package store

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"foldkite/internal/files"
)

// Begin registers an upload and reports how many bytes are already here. If the
// file has been received before, done is true.
func (s *Store) Begin(it Item) (done bool, offset int64, err error) {
	if !it.valid() {
		return false, 0, ErrInvalid
	}
	defer s.lock(it.Key)()
	if it.chosen() {
		s.forgetMissing(it.Key)
	}
	if _, known := s.lookUp(it.Key); known {
		return true, it.Size, nil
	}
	if fi, err := os.Stat(s.partPath(it.Key)); err == nil {
		offset = fi.Size()
	}
	if offset > it.Size {
		if err := os.Remove(s.partPath(it.Key)); err != nil {
			return false, 0, err
		}
		offset = 0
	}
	if free, err := files.FreeSpace(s.root); err == nil && free-spareSpace < it.Size-offset {
		return false, offset, ErrSpace
	}
	b, err := json.Marshal(it)
	if err != nil {
		return false, 0, err
	}
	if err := os.WriteFile(s.itemPath(it.Key), b, 0o644); err != nil {
		return false, 0, err
	}
	return false, offset, nil
}

// repeatedAfter tells a file that is sent again from a request that is repeated
// because the answer to the first one was lost.
const repeatedAfter = 10 * time.Second

// Renew lists a file as just received if the user has sent it once more although
// it is already here. It returns whether that is so.
func (s *Store) Renew(it Item) (bool, error) {
	if !it.chosen() {
		return false, nil
	}
	defer s.lock(it.Key)()
	r, known := s.lookUp(it.Key)
	if !known || time.Since(time.UnixMilli(r.At)) < repeatedAfter {
		return false, nil
	}
	r.At, r.From = time.Now().UnixMilli(), it.From
	return true, s.add(r)
}

func (s *Store) item(key string) (Item, error) {
	var it Item
	b, err := os.ReadFile(s.itemPath(key))
	if err != nil || json.Unmarshal(b, &it) != nil || it.Key != key {
		return Item{}, ErrUnknown
	}
	return it, nil
}

// AppendInTurn is Append for a chunk that may have overtaken the ones before it.
// It waits for them until ctx ends.
func (s *Store) AppendInTurn(ctx context.Context, key string, offset int64, chunk []byte) (length int64, err error) {
	if !hashPattern.MatchString(key) {
		return 0, ErrInvalid
	}
	u, done := s.use(key)
	defer done()
	for {
		length, grown, err := s.append(u, key, offset, chunk)
		if !errors.Is(err, ErrOffset) || offset < length {
			return length, err
		}
		select {
		case <-grown:
		case <-ctx.Done():
			return length, err
		}
	}
}

// Append adds one complete, already verified chunk and returns the new length.
// It is all or nothing, so every byte in a .part file is known to be right.
func (s *Store) Append(key string, offset int64, chunk []byte) (length int64, err error) {
	if !hashPattern.MatchString(key) {
		return 0, ErrInvalid
	}
	u, done := s.use(key)
	defer done()
	length, _, err = s.append(u, key, offset, chunk)
	return length, err
}

// append also returns a channel that is closed when the upload grows next.
func (s *Store) append(u *upload, key string, offset int64, chunk []byte) (length int64, grown <-chan struct{}, err error) {
	u.Lock()
	defer u.Unlock()
	length, err = s.write(key, offset, chunk)
	if err == nil {
		close(u.grown)
		u.grown = make(chan struct{})
	}
	return length, u.grown, err
}

// write is called with the upload locked.
func (s *Store) write(key string, offset int64, chunk []byte) (length int64, err error) {
	it, err := s.item(key)
	if err != nil {
		return 0, err
	}
	f, err := os.OpenFile(s.partPath(key), os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	length, err = f.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	if offset != length {
		return length, ErrOffset
	}
	if int64(len(chunk)) > it.Size-length {
		return length, ErrInvalid
	}
	if _, err := f.Write(chunk); err != nil {
		_ = f.Truncate(length) // disk full: drop the incomplete chunk
		return length, err
	}
	return length + int64(len(chunk)), nil
}

// Finish compares the whole file with the phone's SHA-256 and only then gives it
// its real name.
func (s *Store) Finish(key, sum string) (Record, error) {
	if !hashPattern.MatchString(key) || !hashPattern.MatchString(sum) {
		return Record{}, ErrInvalid
	}
	defer s.lock(key)()
	if r, known := s.lookUp(key); known { // the previous reply was lost on the way to the phone
		return r, nil
	}
	it, err := s.item(key)
	if err != nil {
		return Record{}, err
	}
	if err := s.verify(it, sum); err != nil {
		return Record{}, err
	}
	path, err := s.publish(it, sum)
	if err != nil {
		return Record{}, err
	}
	relative, err := filepath.Rel(s.root, path)
	if err != nil {
		return Record{}, err
	}
	r := Record{Key: key, Path: filepath.ToSlash(relative), Size: it.Size, At: time.Now().UnixMilli(), From: it.From, Created: it.Created, Sum: sum}
	if err := s.add(r); err != nil {
		return Record{}, err
	}
	_ = os.Remove(s.itemPath(key))
	return r, nil
}

// verify checks a completed .part file. A damaged one is removed, so that the
// phone can start over.
func (s *Store) verify(it Item, sum string) error {
	part := s.partPath(it.Key)
	if it.Size == 0 { // no chunk ever created the file
		f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	got, size, err := files.SyncAndHash(part)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return ErrOffset
	case err != nil:
		return err
	case size < it.Size:
		return ErrOffset
	case size == it.Size && got == sum:
		return nil
	}
	if err := os.Remove(part); err != nil {
		return err
	}
	return ErrChecksum
}

// TidyUp removes the folder of a month after its last photo, which was at path,
// has been deleted.
func (s *Store) TidyUp(path string) {
	month := filepath.Dir(path)
	if filepath.Base(filepath.Dir(month)) == photoFolder && folderPattern.MatchString(filepath.Base(month)) {
		s.naming.Lock() // or a photo that arrives now could lose its folder
		defer s.naming.Unlock()
		_ = os.Remove(month) // fails if there is anything left in it
	}
}

// removeEmptyMonths does the same for photos deleted outside of Foldkite.
func (s *Store) removeEmptyMonths() {
	photos := filepath.Join(s.root, photoFolder)
	months, _ := os.ReadDir(photos)
	for _, month := range months {
		if month.IsDir() {
			s.TidyUp(filepath.Join(photos, month.Name(), "any"))
		}
	}
}

// publish moves a verified file to where the user finds it.
func (s *Store) publish(it Item, sum string) (path string, err error) {
	part := s.partPath(it.Key)
	dir := filepath.Join(s.root, fileFolder)
	if it.Kind == KindPhoto {
		dir = filepath.Join(s.root, photoFolder, it.Folder)
	}
	if it.Created > 0 {
		// Wrong timestamps are not worth failing a verified file over.
		_ = files.SetTimes(part, time.UnixMilli(it.Created))
	}
	s.naming.Lock()
	defer s.naming.Unlock()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path, exists, err := files.FreePath(dir, files.SafeName(it.Name), sum, it.Size)
	if err != nil {
		return "", err
	}
	if exists {
		return path, os.Remove(part)
	}
	return path, os.Rename(part, path)
}
