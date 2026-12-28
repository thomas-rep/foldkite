// SPDX-License-Identifier: GPL-3.0-only

package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func continueIn(t *testing.T, s *Store, root string) *Store {
	t.Helper()
	next, err := s.Continue(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := next.TakeUnfinished(s); err != nil {
		t.Fatal(err)
	}
	s.Close()
	t.Cleanup(func() { next.Close() })
	return next
}

func isStored(s *Store, it Item) bool { return len(s.Stored([]string{it.Key})) == 1 }

func TestAnotherFolderKnowsWhatHasArrived(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	s := open(t, first)
	b := data(5000, 1)
	one := photo("one", "IMG_1.HEIC", b)
	old := receive(t, s, one, b)

	s = continueIn(t, s, second)
	if done, _, err := s.Begin(one); !done || err != nil {
		t.Fatal("would be sent again", err)
	}
	if !isStored(s, one) || s.PathOf(latest(s)) != filepath.Join(first, filepath.FromSlash(old.Path)) {
		t.Fatal("file in the first folder not found")
	}
	time.Sleep(2 * time.Millisecond) // records of the same millisecond have no order
	c := data(6000, 2)
	two := photo("two", "IMG_2.HEIC", c)
	receive(t, s, two, c)
	if _, err := os.Stat(filepath.Join(second, photoFolder, two.Folder, "IMG_2.HEIC")); err != nil {
		t.Fatal(err)
	}

	// The same after a restart, and after going back to the first folder.
	s.Close()
	s = open(t, second)
	for _, root := range []string{second, first, second} {
		if root != s.Root() {
			s = continueIn(t, s, root)
		}
		if n, _ := s.Counts(); n != 2 || !isStored(s, one) || !isStored(s, two) {
			t.Fatal(root, n, isStored(s, one), isStored(s, two))
		}
		if latest(s).Key != two.Key {
			t.Fatal("wrong order")
		}
	}
}

func TestFilesMovedByTheUserAreFound(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	s := open(t, first)
	b, c := data(5000, 1), data(5000, 2)
	moved, clash := photo("moved", "IMG_1.HEIC", b), photo("clash", "IMG_2.HEIC", b)
	receive(t, s, moved, b)
	record := receive(t, s, clash, c)
	s = continueIn(t, s, second)
	if err := os.Remove(filepath.Join(first, filepath.FromSlash(record.Path))); err != nil {
		t.Fatal(err)
	}
	// Another photo with the same name and size takes the place of the deleted one.
	other := photo("other", "IMG_2.HEIC", b)
	d := data(5000, 3)
	receive(t, s, other, d)
	if isStored(s, clash) {
		t.Fatal("another photo was taken for a deleted one")
	}
	if err := os.Rename(filepath.Join(first, photoFolder, moved.Folder, "IMG_1.HEIC"),
		filepath.Join(second, photoFolder, moved.Folder, "IMG_1.HEIC")); err != nil {
		t.Fatal(err)
	}
	if !isStored(s, moved) || !isStored(s, other) {
		t.Fatal("moved file not found")
	}
}

func TestUnfinishedUploadGoesOnInAnotherFolder(t *testing.T) {
	parent := t.TempDir() // on one disk
	s := open(t, filepath.Join(parent, "a"))
	b := data(9000, 1)
	it := photo("one", "IMG_1.MOV", b)
	begin(t, s, it)
	appendChunk(t, s, it, 0, b[:4000])
	s = continueIn(t, s, filepath.Join(parent, "b"))
	if offset := begin(t, s, it); offset != 4000 {
		t.Fatal(offset)
	}
	appendChunk(t, s, it, 4000, b[4000:])
	finish(t, s, it, b)
}

func TestFolderThatCannotBeUsedChangesNothing(t *testing.T) {
	s := open(t, t.TempDir())
	b := data(100, 1)
	it := photo("one", "IMG_1.HEIC", b)
	receive(t, s, it, b)
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Continue(filepath.Join(file, "x")); err == nil {
		t.Fatal("no error")
	}
	other := photo("two", "IMG_2.HEIC", b)
	receive(t, s, other, b)
	if !isStored(s, it) {
		t.Fatal("lost")
	}
}

func TestIndexIsOpenedAgain(t *testing.T) {
	root := t.TempDir()
	s := open(t, root)
	s.index.Close() // as after the disk was disconnected
	b := data(100, 1)
	it := photo("one", "IMG_1.HEIC", b)
	receive(t, s, it, b)
	s.Close()
	if s = open(t, root); !isStored(s, it) {
		t.Fatal("not written down")
	}
}

func latest(s *Store) Record {
	photos, _ := s.RecentPhotos()
	return photos[0]
}

// Wherever the user puts the folders Photos and Files, as long as it is a place
// that has something to do with Foldkite, the files are still found.
func TestFoldersMovedByTheUserAreFound(t *testing.T) {
	move := func(t *testing.T, from, to string) {
		t.Helper()
		if err := os.MkdirAll(to, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(filepath.Join(from, photoFolder), filepath.Join(to, photoFolder)); err != nil {
			t.Fatal(err)
		}
	}
	b := data(5000, 1)
	one := photo("one", "IMG_1.HEIC", b)
	for name, run := range map[string]func(t *testing.T, s *Store, first, chosen string) *Store{
		"into the new folder": func(t *testing.T, s *Store, first, chosen string) *Store {
			s = continueIn(t, s, filepath.Join(chosen, HomeFolder))
			move(t, first, s.Root())
			return s
		},
		"next to the new folder": func(t *testing.T, s *Store, first, chosen string) *Store {
			s = continueIn(t, s, filepath.Join(chosen, HomeFolder))
			move(t, first, chosen)
			return s
		},
		"before choosing the folder": func(t *testing.T, s *Store, first, chosen string) *Store {
			move(t, first, chosen)
			return continueIn(t, s, filepath.Join(chosen, HomeFolder))
		},
		"and then back to the first folder": func(t *testing.T, s *Store, first, chosen string) *Store {
			s = continueIn(t, s, filepath.Join(chosen, HomeFolder))
			move(t, first, s.Root())
			return continueIn(t, s, first)
		},
		"and then on to a third folder": func(t *testing.T, s *Store, first, chosen string) *Store {
			s = continueIn(t, s, filepath.Join(chosen, HomeFolder))
			move(t, first, s.Root())
			return continueIn(t, s, filepath.Join(chosen, "third", HomeFolder))
		},
	} {
		t.Run(name, func(t *testing.T) {
			first := filepath.Join(t.TempDir(), HomeFolder)
			s := open(t, first)
			receive(t, s, one, b)
			s = run(t, s, first, t.TempDir())
			if !isStored(s, one) {
				t.Fatal("not found")
			}
			s.Close()
			if s = open(t, s.Root()); !isStored(s, one) {
				t.Fatal("not found after a restart")
			}
		})
	}
}

// A file of the same name and size elsewhere may be a photo of its own.
func TestOtherPhotosAreNotTakenForMissingOnes(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	s := open(t, first)
	one, two := photo("one", "IMG_1.HEIC", data(5000, 1)), photo("two", "IMG_1.HEIC", data(5000, 2))
	receive(t, s, one, data(5000, 1))
	s = continueIn(t, s, second)
	record := receive(t, s, two, data(5000, 2))
	if err := os.Remove(filepath.Join(second, filepath.FromSlash(record.Path))); err != nil {
		t.Fatal(err)
	}
	if isStored(s, two) || !isStored(s, one) {
		t.Fatal(isStored(s, two), isStored(s, one))
	}
}
