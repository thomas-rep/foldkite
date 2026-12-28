// SPDX-License-Identifier: GPL-3.0-only

package phones

import (
	"errors"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

func open(t *testing.T, path string) *Registry {
	t.Helper()
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func pair(t *testing.T, r *Registry, id, name string) string {
	t.Helper()
	token, err := r.Pair(id, name)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestPairing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	r := open(t, path)
	one := pair(t, r, "phone-one", "iPhone")
	two := pair(t, r, "phone-two", " iPhone\n")
	if pair(t, r, "phone-one", "iPhone") != one || one == two {
		t.Fatal("each phone has one secret of its own")
	}
	if list := r.List(); len(list) != 2 || list[1].Name != "iPhone (2)" {
		t.Fatal(list)
	}
	if err := r.Rename("phone-two", "小明"); err != nil {
		t.Fatal(err)
	}
	if err := r.Remove("phone-one"); err != nil {
		t.Fatal(err)
	}

	r = open(t, path) // as after a restart
	if _, ok := r.Authenticate(one); ok {
		t.Fatal("a removed phone got in")
	}
	if p, ok := r.Authenticate(two); !ok || p.ID != "phone-two" || p.Name != "小明" {
		t.Fatal(p, ok)
	}
	if _, ok := r.Authenticate(""); ok {
		t.Fatal("an empty secret got in")
	}
}

func TestInvalidRequests(t *testing.T) {
	r := open(t, filepath.Join(t.TempDir(), "devices.json"))
	pair(t, r, "phone-one", "iPhone")
	if _, err := r.Pair("12345678,87654321", "iPhone"); !errors.Is(err, ErrInvalid) { // the window separates IDs by commas
		t.Error(err)
	}
	_, short := r.Pair("short", "iPhone")
	for name, err := range map[string]error{
		"short ID":       short,
		"rename unknown": r.Rename("phone-two", "x"),
		"empty name":     r.Rename("phone-one", " \n"),
		"remove unknown": r.Remove("phone-two"),
	} {
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPhoneGoesOffline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := open(t, filepath.Join(t.TempDir(), "devices.json"))
		pair(t, r, "phone-one", "iPhone")
		time.Sleep(OnlineWindow - time.Second)
		if !r.List()[0].Online {
			t.Fatal("offline too early")
		}
		time.Sleep(time.Second)
		if r.List()[0].Online {
			t.Fatal("still online")
		}
		r.Touch("phone-one")
		if !r.List()[0].Online {
			t.Fatal("did not come back")
		}
	})
}

// Starting without the phones would replace the list with an empty one.
func TestUnreadableListIsAnError(t *testing.T) {
	if _, err := Open(t.TempDir()); err == nil { // a folder cannot be read as a file
		t.Fatal("the list was taken for empty")
	}
}
