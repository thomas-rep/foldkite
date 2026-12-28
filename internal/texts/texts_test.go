// SPDX-License-Identifier: GPL-3.0-only

package texts

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func open(t *testing.T) *Texts {
	t.Helper()
	return Open(filepath.Join(t.TempDir(), "texts.json"))
}

func TestReceiveOnce(t *testing.T) {
	x := open(t)
	for i, want := range []bool{true, false} {
		if isNew, err := x.Receive("12345678", "https://example.com", "one"); err != nil || isNew != want {
			t.Fatal(i, isNew, err)
		}
	}
	if _, err := x.Receive("12345678", "mine", "two"); !errors.Is(err, ErrInvalid) {
		t.Error("another phone took the ID:", err)
	}
	for _, bad := range []string{"", " \n", strings.Repeat("a", MaxLength+1), "\xff"} {
		if _, err := x.Receive("abcdefgh", bad, "one"); !errors.Is(err, ErrInvalid) {
			t.Errorf("%.10q: %v", bad, err)
		}
	}
	// The window puts IDs into addresses.
	for _, bad := range []string{"short", strings.Repeat("a", 65), "../../device/remove?id=1", "12345678 ", "1234,5678"} {
		if _, err := x.Receive(bad, "text", "one"); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if list := x.List(); len(list) != 1 || list[0].From != "one" || x.Summary().Latest != list[0].At {
		t.Error(list)
	}
}

func TestSendWaitsForEachPhone(t *testing.T) {
	x := open(t)
	before := x.Summary().Version
	if err := x.Send("hello", []string{"one", "two"}); err != nil {
		t.Fatal(err)
	}
	if err := x.Send("nobody", nil); !errors.Is(err, ErrInvalid) {
		t.Error(err)
	}
	if x.Summary().Version == before || x.Summary().Latest != 0 {
		t.Error("summary", x.Summary())
	}
	x = Open(x.path) // survives a restart
	waiting := x.Waiting("one")
	if len(waiting) != 1 || waiting[0].Text != "hello" || x.Count("three") != 0 {
		t.Fatal(waiting)
	}
	if err := x.Received("three", []string{waiting[0].ID}); err != nil || x.Count("one") != 1 {
		t.Error("a phone it was not sent to:", err)
	}
	if err := x.Received("one", []string{waiting[0].ID}); err != nil || x.Count("one") != 0 || x.Count("two") != 1 {
		t.Error(err, x.List())
	}
	if err := x.Forget("two"); err != nil || x.Count("two") != 0 || len(x.List()[0].To) != 1 {
		t.Error(err, x.List())
	}
	if err := x.Remove(waiting[0].ID); err != nil || len(x.List()) != 0 {
		t.Error(err)
	}
	if err := x.Remove(waiting[0].ID); !errors.Is(err, ErrUnknown) {
		t.Error(err)
	}
}

func TestOldestGoFirst(t *testing.T) {
	x := open(t)
	for i := range maxKept + 5 {
		if _, err := x.Receive(fmt.Sprintf("number-%d", i), fmt.Sprint(i), "one"); err != nil {
			t.Fatal(err)
		}
	}
	if list := x.List(); len(list) != maxKept || list[0].Text != fmt.Sprint(maxKept+4) || list[maxKept-1].Text != "5" {
		t.Error(len(list), list[0], list[len(list)-1])
	}
	long := strings.Repeat("a", MaxLength)
	for i := range 50 {
		if _, err := x.Receive(fmt.Sprintf("long-one-%d", i), long, "one"); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(x.List()); n != maxTotal/MaxLength {
		t.Error("kept", n)
	}
}

func TestDamagedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "texts.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if x := Open(path); len(x.List()) != 0 || x.Send("works", []string{"one"}) != nil {
		t.Error("cannot start over")
	}
}
