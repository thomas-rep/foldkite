// SPDX-License-Identifier: GPL-3.0-only

// Package theme remembers whether the window is light or dark.
package theme

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"

	"foldkite/internal/files"
)

// What the user can choose.
const (
	Auto  = "auto" // follows Windows
	Light = "light"
	Dark  = "dark"
)

// ErrUnknown means that there is no such theme.
var ErrUnknown = errors.New("unknown theme")

// Valid reports whether the user can choose it.
func Valid(choice string) bool { return choice == Auto || choice == Light || choice == Dark }

// Theme is safe for use by several goroutines.
type Theme struct {
	path string

	mu     sync.Mutex
	choice string
}

type settings struct {
	Theme string `json:"theme"`
}

// Open reads the user's choice from the folder with the settings. Without one the
// window follows Windows.
func Open(dir string) *Theme {
	t := &Theme{path: filepath.Join(dir, "theme.json"), choice: Auto}
	var s settings
	b, err := os.ReadFile(t.path)
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("%s: %v", t.path, err)
	}
	if Valid(s.Theme) {
		t.choice = s.Theme
	}
	return t
}

// Choice returns what the user chose.
func (t *Theme) Choice() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.choice
}

// Choose changes the theme and remembers it.
func (t *Theme) Choose(choice string) error {
	if !Valid(choice) {
		return fmt.Errorf("%w: %q", ErrUnknown, choice)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := files.WriteJSON(t.path, settings{choice}); err != nil {
		return err
	}
	t.choice = choice
	return nil
}
