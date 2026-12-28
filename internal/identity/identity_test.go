// SPDX-License-Identifier: GPL-3.0-only

package identity

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"foldkite/internal/files"
)

func load(t *testing.T, path string) *Identity {
	t.Helper()
	id, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestIdentitySurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "config.json")
	a, b := load(t, path), load(t, path)
	if a.PairingCode() != b.PairingCode() || a.WindowKey() != b.WindowKey() {
		t.Fatal("phones would have to pair again")
	}
	if _, err := b.TLS(); err != nil {
		t.Fatal(err)
	}
}

func TestRenewTokenIsRemembered(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	id := load(t, path)
	old := id.Token()
	if err := id.RenewToken(); err != nil {
		t.Fatal(err)
	}
	if id.Token() == old || load(t, path).Token() != id.Token() {
		t.Fatal("the old token is still in use")
	}
}

// Early versions had no key for the window.
func TestFileOfEarlierVersionGetsWindowKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	before := load(t, path)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(b, &fields); err != nil {
		t.Fatal(err)
	}
	delete(fields, "ui")
	if err := files.WriteJSON(path, fields); err != nil {
		t.Fatal(err)
	}
	after := load(t, path)
	if after.ID() != before.ID() || after.Token() != before.Token() || len(after.WindowKey()) != 64 {
		t.Fatal("the rest of the identity must not change")
	}
	if load(t, path).WindowKey() != after.WindowKey() {
		t.Fatal("the key must stay the same")
	}
}

// Replacing a damaged identity silently would lock out every phone.
func TestDamagedFileIsReported(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); !errors.Is(err, ErrDamaged) {
		t.Fatal(err)
	}
}
