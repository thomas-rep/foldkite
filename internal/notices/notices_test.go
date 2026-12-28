// SPDX-License-Identifier: GPL-3.0-only

package notices

import (
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestOneNoticeForEverythingTogether(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notices.json")
	synctest.Test(t, func(t *testing.T) {
		n := Open(path)
		if _, ok := n.Take(false); ok {
			t.Fatal("nothing has arrived")
		}
		for _, name := range []string{"IMG_1.HEIC", "IMG_1.MOV", "IMG_1_edited.HEIC", "IMG_2.MOV", "IMG_3.JPG"} {
			n.Add(Arrival{Name: name, Folder: "2026-12", From: "a"})
			time.Sleep(quiet / 2)
			if _, ok := n.Take(false); ok {
				t.Fatal("too early")
			}
		}
		n.Add(Arrival{Name: "IMG_1.HEIC", Folder: "2026-11", From: "a"}) // another photo
		n.Add(Arrival{Name: "a.pdf", File: true, From: "b"})
		time.Sleep(quiet)
		if _, ok := n.Take(true); ok {
			t.Fatal("more is on its way")
		}
		b, ok := n.Take(false)
		if !ok || b.Photos != 3 || b.Videos != 1 || !slices.Equal(b.Files, []string{"a.pdf"}) || !slices.Equal(b.From, []string{"a", "b"}) {
			t.Fatal(ok, b)
		}
		if _, ok := n.Take(false); ok {
			t.Fatal("told twice")
		}
	})
}

func TestSwitchedOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notices.json")
	synctest.Test(t, func(t *testing.T) {
		n := Open(path)
		if !n.Enabled() {
			t.Fatal("off at first")
		}
		n.Add(Arrival{Name: "a.pdf", File: true})
		if err := n.SetEnabled(false); err != nil {
			t.Fatal(err)
		}
		n = Open(path) // is remembered
		n.Add(Arrival{Name: "b.pdf", File: true})
		if err := n.SetEnabled(true); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		if b, ok := n.Take(false); ok {
			t.Fatal("arrived while it was off:", b)
		}
	})
}
