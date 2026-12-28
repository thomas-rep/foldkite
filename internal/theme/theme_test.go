// SPDX-License-Identifier: GPL-3.0-only

package theme

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestChoiceIsRemembered(t *testing.T) {
	dir := t.TempDir()
	if got := Open(dir).Choice(); got != Auto {
		t.Errorf("at first %q", got)
	}
	if err := Open(dir).Choose(Dark); err != nil {
		t.Fatal(err)
	}
	th := Open(dir)
	if err := th.Choose("pink"); !errors.Is(err, ErrUnknown) {
		t.Errorf("pink: %v", err)
	}
	if th.Choice() != Dark || Open(dir).Choice() != Dark {
		t.Error("the choice is lost")
	}
}

func TestDamagedFileFollowsWindows(t *testing.T) {
	for _, content := range []string{"{", `{"theme":"pink"}`, ""} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "theme.json"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := Open(dir).Choice(); got != Auto {
			t.Errorf("%q: %q", content, got)
		}
	}
}
