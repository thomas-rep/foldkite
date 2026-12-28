// SPDX-License-Identifier: GPL-3.0-only

package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func data(n int, seed int64) []byte {
	b := make([]byte, n)
	rand.New(rand.NewSource(seed)).Read(b)
	return b
}

func photo(id, name string, b []byte) Item {
	return Item{Key: sum([]byte(id)), Name: name, Size: int64(len(b)), Folder: "2026-12", Kind: KindPhoto, Created: 1700000000000}
}

func begin(t *testing.T, s *Store, it Item) (offset int64) {
	t.Helper()
	done, offset, err := s.Begin(it)
	if err != nil || done {
		t.Fatal(done, err)
	}
	return offset
}

func appendChunk(t *testing.T, s *Store, it Item, offset int64, chunk []byte) {
	t.Helper()
	if _, err := s.Append(it.Key, offset, chunk); err != nil {
		t.Fatal(err)
	}
}

func finish(t *testing.T, s *Store, it Item, b []byte) Record {
	t.Helper()
	r, err := s.Finish(it.Key, sum(b))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func receive(t *testing.T, s *Store, it Item, b []byte) Record {
	t.Helper()
	offset := begin(t, s, it)
	appendChunk(t, s, it, offset, b[offset:])
	return finish(t, s, it, b)
}

func TestResumeAcrossDropAndRestart(t *testing.T) {
	const half = 1_234_567
	dir, b := t.TempDir(), data(3_000_000, 1)
	it := photo("a", "IMG_1.HEIC", b)
	s := open(t, dir)
	begin(t, s, it)
	appendChunk(t, s, it, 0, b[:half])
	if _, err := s.Finish(it.Key, sum(b)); !errors.Is(err, ErrOffset) {
		t.Fatal("incomplete file accepted:", err)
	}

	s = open(t, dir)
	if offset := begin(t, s, it); offset != half {
		t.Fatal("offset", offset)
	}
	if n, err := s.Append(it.Key, 0, b); !errors.Is(err, ErrOffset) || n != half {
		t.Fatal("stale offset accepted", n, err)
	}
	appendChunk(t, s, it, half, b[half:])
	r := finish(t, s, it, b)
	if got, _ := os.ReadFile(s.PathOf(r)); !bytes.Equal(got, b) {
		t.Fatal("content differs")
	}
	if fi, _ := os.Stat(s.PathOf(r)); fi.ModTime().UnixMilli() != it.Created {
		t.Fatal("capture time lost")
	}
	if again := finish(t, s, it, b); again.Path != r.Path {
		t.Fatal("finish must be repeatable: its answer may get lost")
	}
	if known := s.Known([]string{it.Key, sum([]byte("x"))}); len(known) != 1 {
		t.Fatal(known)
	}
}

func TestCorruptionIsNeverSaved(t *testing.T) {
	b := data(1000, 2)
	s, it := open(t, t.TempDir()), photo("a", "a.jpg", b)
	begin(t, s, it)
	appendChunk(t, s, it, 0, data(1000, 3))
	if _, err := s.Finish(it.Key, sum(b)); !errors.Is(err, ErrChecksum) {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.Root(), photoFolder)); err == nil {
		t.Fatal("a damaged file became visible")
	}
	receive(t, s, it, b) // and the phone can simply start over
}

func TestSameNameKeepsBothSameContentKeepsOne(t *testing.T) {
	s := open(t, t.TempDir())
	a, b := data(10, 1), data(10, 2)
	p1 := receive(t, s, photo("1", "IMG.JPG", a), a).Path
	p2 := receive(t, s, photo("2", "IMG.JPG", b), b).Path
	p3 := receive(t, s, photo("3", "IMG.JPG", b), b).Path
	if p1 == p2 || p2 != p3 || !strings.HasSuffix(p2, "IMG (2).JPG") {
		t.Fatal(p1, p2, p3)
	}
}

func TestPhotoWithTwoKeysIsListedOnce(t *testing.T) {
	dir, b := t.TempDir(), data(10, 1)
	s := open(t, dir)
	receive(t, s, photo("shared", "IMG.JPG", b), b)
	receive(t, s, photo("other", "OTHER.JPG", data(10, 2)), data(10, 2))
	last := receive(t, s, photo("library", "IMG.JPG", b), b)
	for _, s := range []*Store{s, open(t, dir)} {
		list, _ := s.RecentPhotos()
		if len(list) != 2 || list[0].Key != last.Key {
			t.Fatal(list)
		}
		if list, _, err := s.PhotosTakenBefore(""); len(list) != 2 || err != nil {
			t.Fatal(list, err)
		}
		// The phone must still not send either of them again.
		if keys := []string{sum([]byte("shared")), last.Key}; len(s.Known(keys)) != 2 || len(s.Stored(keys)) != 2 {
			t.Fatal("forgotten")
		}
	}
}

func TestIndexCutShortByCrash(t *testing.T) {
	dir, b := t.TempDir(), data(10, 1)
	s := open(t, dir)
	receive(t, s, photo("1", "a", b), b)
	if _, err := s.index.WriteString(`{"key":"abc`); err != nil {
		t.Fatal(err)
	}
	receive(t, open(t, dir), photo("2", "b", b), b)
	if photos, _ := open(t, dir).Counts(); photos != 2 {
		t.Fatal(photos)
	}
}

func TestInvalidItems(t *testing.T) {
	s := open(t, t.TempDir())
	good := photo("a", "a", nil)
	for name, change := range map[string]func(*Item){
		"key":    func(it *Item) { it.Key = "../../x" },
		"folder": func(it *Item) { it.Folder = "../.." },
		"size":   func(it *Item) { it.Size = -1 },
		"name":   func(it *Item) { it.Name = "" },
	} {
		it := good
		change(&it)
		if _, _, err := s.Begin(it); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := s.Append("../x", 0, nil); !errors.Is(err, ErrInvalid) {
		t.Error(err)
	}
	huge := good
	huge.Size = 1 << 60
	if _, _, err := s.Begin(huge); !errors.Is(err, ErrSpace) {
		t.Error(err)
	}
	finishEmpty := begin(t, s, good)
	if finishEmpty != 0 {
		t.Error(finishEmpty)
	}
	finish(t, s, good, nil) // empty files are legal
}

func TestConcurrentUploads(t *testing.T) {
	s := open(t, t.TempDir())
	paths := make([]string, 40)
	var wg sync.WaitGroup
	for i := range paths {
		wg.Go(func() {
			b := data(50_000, int64(i))
			it := photo(fmt.Sprint(i), "same.jpg", b)
			_, _, err1 := s.Begin(it)
			_, err2 := s.Append(it.Key, 0, b)
			r, err3 := s.Finish(it.Key, sum(b))
			if err := errors.Join(err1, err2, err3); err != nil {
				t.Error(err)
			}
			paths[i] = r.Path
		})
	}
	wg.Wait()
	seen := map[string]bool{}
	for _, p := range paths {
		if seen[p] {
			t.Fatal("overwritten", p)
		}
		seen[p] = true
	}
}

func TestAbandonedUploadsAreRemoved(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	old, fresh := photo("old", "a.jpg", data(10, 1)), photo("fresh", "b.jpg", data(10, 2))
	for _, it := range []Item{old, fresh} {
		begin(t, s, it)
		appendChunk(t, s, it, 0, data(4, 1))
	}
	past := time.Now().Add(-abandonedAfter - time.Hour)
	if err := os.Chtimes(s.itemPath(old.Key), past, past); err != nil {
		t.Fatal(err)
	}
	s = open(t, dir)
	if _, err := os.Stat(s.partPath(old.Key)); err == nil {
		t.Fatal("an abandoned upload was kept")
	}
	if offset := begin(t, s, fresh); offset != 4 {
		t.Fatal("a recent upload must resume", offset)
	}
}

// Photos are sent in bulk: deleting one on the PC must not bring it back. A file
// chosen by hand is wanted again.
func TestDeletedOnThePC(t *testing.T) {
	s, b := open(t, t.TempDir()), []byte("x")
	pic, doc := photo("pic", "a.jpg", b), photo("doc", "a.pdf", b)
	doc.Kind, doc.Folder = KindFile, ""
	for _, it := range []Item{pic, doc} {
		if err := os.Remove(s.PathOf(receive(t, s, it, b))); err != nil {
			t.Fatal(err)
		}
	}
	if done, _, err := s.Begin(pic); !done || err != nil {
		t.Fatal("the photo would come back", err)
	}
	receive(t, s, doc, b)
	if photos, files := s.Counts(); photos != 1 || files != 1 || len(s.RecentFiles()) != 1 {
		t.Fatal(photos, files, s.RecentFiles())
	}
}

// What the user picks once more is listed as new, although nothing is transferred.
func TestSentAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir, b := t.TempDir(), []byte("x")
		s := open(t, dir)
		bulk, shared, doc, other := photo("bulk", "a.jpg", b), photo("shared", "b.jpg", b), photo("doc", "a.pdf", b), photo("other", "b.pdf", b)
		shared.Again = true
		doc.Kind, doc.Folder, other.Kind, other.Folder = KindFile, "", KindFile, ""
		for _, it := range []Item{shared, bulk, doc, other} {
			receive(t, s, it, b)
			time.Sleep(time.Second)
		}
		renew := func(it Item, want bool) {
			t.Helper()
			if done, _, err := s.Begin(it); !done || err != nil {
				t.Fatal(done, err)
			}
			if got, err := s.Renew(it); got != want || err != nil {
				t.Fatal(got, err)
			}
		}
		renew(doc, false) // the answer was lost
		time.Sleep(time.Minute)
		renew(bulk, false)
		renew(doc, true)
		renew(doc, false)
		doc.From = "another"
		time.Sleep(time.Minute)
		renew(doc, true)
		renew(shared, true)
		for range 2 {
			photos, _ := s.RecentPhotos()
			list := s.RecentFiles()
			if len(photos) != 2 || photos[0].Key != shared.Key || len(list) != 2 || list[0].Key != doc.Key || list[0].From != "another" {
				t.Fatal(photos, list)
			}
			if photos, files := s.Counts(); photos != 2 || files != 2 {
				t.Fatal(photos, files)
			}
			s.Close()
			s = open(t, dir) // the same after a restart
		}

		// A photo that was deleted comes back if the user picks it.
		if _, _, err := s.PhotosTakenBefore(""); err != nil {
			t.Fatal(err)
		}
		path, _ := s.Path(shared.Key)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if done, _, err := s.Begin(shared); done || err != nil {
			t.Fatal("not wanted", err)
		}
		if list, _, err := s.PhotosTakenBefore(""); len(list) != 1 || err != nil {
			t.Fatal(list, err)
		}
		receive(t, s, shared, b)
		if photos, files := s.Counts(); photos != 2 || files != 2 {
			t.Fatal(photos, files)
		}
	})
}

func TestRecentListsAreLimited(t *testing.T) {
	s := &Store{received: map[string]Record{}, placed: map[string]string{}}
	const total = 3 * MaxRecent
	for i := range total {
		s.remember(Record{Key: fmt.Sprint(i), Path: "Files/x"})
	}
	recent := s.RecentFiles()
	if _, files := s.Counts(); files != total || len(recent) != MaxRecent || recent[0].Key != fmt.Sprint(total-1) {
		t.Fatal(files, len(recent), recent[0])
	}
}

func TestAllPhotosCanBeListed(t *testing.T) {
	s := &Store{received: map[string]Record{}, placed: map[string]string{}}
	const total = 2*MaxRecent + 10
	for i := range total {
		s.remember(Record{Key: fmt.Sprint(i), Path: fmt.Sprintf("Photos/%d", i), At: int64(i)})
	}
	s.remember(Record{Key: "0", Path: "Photos/0", At: total}) // the first one once more

	list, older := s.RecentPhotos()
	s.remember(Record{Key: "new", Path: "Photos/new", At: total + 1}) // must not shift the rest
	for older > 0 {
		var page []Record
		if page, older = s.PhotosBefore(older); len(page) > MaxRecent {
			t.Fatal(len(page))
		}
		list = append(list, page...)
	}
	if len(list) != total || list[0].Key != "0" || list[total-1].Key != "1" {
		t.Fatal(len(list), list[0], list[len(list)-1])
	}
	for i := 1; i < total; i++ {
		if list[i].At >= list[i-1].At {
			t.Fatal(i, list[i-1], list[i])
		}
	}
	for _, position := range []int{-5, 0} {
		if list, older := s.PhotosBefore(position); len(list) != 0 || older != 0 {
			t.Fatal(position, list, older)
		}
	}
	if list, _ := s.PhotosBefore(1 << 40); list[0].Key != "new" {
		t.Fatal(list[0])
	}
}

func TestPhotosByDateTaken(t *testing.T) {
	s := open(t, t.TempDir())
	old := photo("old", "old.jpg", []byte("old"))
	old.Created = 1_600_000_000_000
	receive(t, s, old, []byte("old"))
	s.mu.Lock()
	r := s.received[old.Key]
	r.Created = 0 // as written by earlier versions: the date is that of the file
	s.received[old.Key] = r
	const total = MaxRecent + 10
	for i := range total { // the later one arrives, the earlier it was taken; two at a time
		s.remember(Record{Key: fmt.Sprintf("%03d", i), Path: fmt.Sprintf("Photos/%d", i), At: int64(i), Created: 1_700_000_000_000 - int64(i/2)})
	}
	s.mu.Unlock()

	list, next, err := s.PhotosTakenBefore("")
	if err != nil || len(list) != MaxRecent || next == "" || list[0].Key != "001" || list[1].Key != "000" {
		t.Fatal(len(list), next, err)
	}
	s.mu.Lock()
	s.remember(Record{Key: "new", Path: "Photos/new", At: total, Created: 1_800_000_000_000}) // must not shift the rest
	s.mu.Unlock()
	rest, next, err := s.PhotosTakenBefore(next)
	if err != nil || len(rest) != 11 || next != "" || rest[10].Key != old.Key {
		t.Fatal(len(rest), next, err)
	}
	seen := map[string]bool{}
	for _, r := range append(list, rest...) {
		seen[r.Key] = true
	}
	if len(seen) != total+1 {
		t.Fatal(len(seen))
	}
	if list, _, _ := s.PhotosTakenBefore(""); list[0].Key != "new" {
		t.Fatal(list[0])
	}
	if _, _, err := s.PhotosTakenBefore("x"); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func TestStoredLooksAtTheDisk(t *testing.T) {
	s := open(t, t.TempDir())
	var keys []string
	paths := map[string]string{}
	for i, name := range []string{"kept.jpg", "deleted.jpg", "changed.jpg", "folder.jpg"} {
		b := data(100+i, int64(i))
		it := photo(name, name, b)
		paths[name] = s.PathOf(receive(t, s, it, b))
		keys = append(keys, it.Key)
	}
	unfinished := photo("unfinished", "unfinished.jpg", data(50, 9))
	begin(t, s, unfinished)
	keys = append(keys, unfinished.Key)

	for _, err := range []error{
		os.Remove(paths["deleted.jpg"]),
		os.WriteFile(paths["changed.jpg"], []byte("shorter"), 0o644),
		os.Remove(paths["folder.jpg"]),
		os.Mkdir(paths["folder.jpg"], 0o755),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if stored := s.Stored(keys); len(stored) != 1 || stored[keys[0]] != 100 {
		t.Fatal(stored)
	}
	if known := s.Known(keys); len(known) != 4 {
		t.Fatal("deleted photos must still be known:", known)
	}
}

// Freeing space on the phone relies on this: another photo in the place of a deleted
// one must not pass for it, even if both have the same size.
func TestStoredKnowsAnotherFileInTheSamePlace(t *testing.T) {
	dir, old, other := t.TempDir(), data(100, 1), data(100, 2)
	s := open(t, dir)
	first, second := photo("first", "IMG_1.PNG", old), photo("second", "IMG_1.PNG", other)
	path := s.PathOf(receive(t, s, first, old))
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if again := s.PathOf(receive(t, s, second, other)); again != path {
		t.Fatal(again)
	}
	for _, s := range []*Store{s, open(t, dir)} {
		if stored := s.Stored([]string{first.Key, second.Key}); len(stored) != 1 || stored[second.Key] != 100 {
			t.Error(stored)
		}
	}
}

func TestFinishedUploadsAreForgotten(t *testing.T) {
	s := open(t, t.TempDir())
	b := data(1000, 1)
	receive(t, s, photo("one", "IMG_1.HEIC", b), b)
	if n := len(s.uploads); n != 0 {
		t.Fatal(n, "uploads still in memory")
	}
}

func TestFileLargerThanAnyDisk(t *testing.T) {
	s := open(t, t.TempDir())
	it := photo("one", "IMG_1.HEIC", nil)
	it.Size = math.MaxInt64
	if _, _, err := s.Begin(it); !errors.Is(err, ErrSpace) {
		t.Fatal(err)
	}
}

func TestEmptyMonthsAreRemoved(t *testing.T) {
	dir, b := t.TempDir(), []byte("x")
	s := open(t, dir)
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name)))
		return err == nil
	}
	remove := func(r Record) {
		t.Helper()
		path := s.PathOf(r)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		s.TidyUp(path)
	}
	one, two := photo("a", "a.jpg", b), photo("b", "b.jpg", []byte("y"))
	first, second := receive(t, s, one, b), receive(t, s, two, []byte("y"))
	month := "Photos/" + one.Folder
	remove(first)
	if !exists(month) {
		t.Fatal("removed although a photo is left")
	}
	remove(second)
	if exists(month) || !exists("Photos") {
		t.Fatal("the empty month should be gone, and nothing else")
	}
	receive(t, s, photo("c", "c.jpg", b), b) // comes back when it is needed

	doc := photo("d", "d.pdf", b)
	doc.Kind, doc.Folder = KindFile, ""
	remove(receive(t, s, doc, b))
	if !exists("Files") || !exists(month) {
		t.Fatal("only months may go")
	}

	// Emptied in Explorer; folders of the user stay.
	for _, name := range []string{"Photos/2020-01", "Photos/Holidays", "Photos/2020-02/mine"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(name)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()
	s = open(t, dir)
	if exists("Photos/2020-01") || !exists("Photos/Holidays") || !exists("Photos/2020-02/mine") || !exists(month) {
		t.Fatal("wrong folders removed")
	}
}
