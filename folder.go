// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"encoding/json"
	"errors"
	"os"
	"time"

	"foldkite/internal/desktop"
	"foldkite/internal/files"
	"foldkite/internal/i18n"
	"foldkite/internal/store"
)

const (
	// Drives may appear a while after signing in.
	folderAttempts = 15
	folderPause    = 2 * time.Second
)

// ask is replaced in tests, or a message box would wait there for somebody.
var ask = desktop.Ask

// folderChoice remembers the folder the user chose in the window.
type folderChoice struct{ path string }

type folderSetting struct {
	Folder string `json:"folder"`
}

func (c folderChoice) load() (string, error) {
	if c.path == "" {
		return "", nil
	}
	b, err := os.ReadFile(c.path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var s folderSetting
	return s.Folder, json.Unmarshal(b, &s)
}

func (c folderChoice) save(folder string) error {
	return files.WriteJSON(c.path, folderSetting{folder})
}

// openFolder opens the folder for received files. ok is false if the user would
// rather quit.
func openFolder(o options, choice folderChoice, t *i18n.Translator) (received *store.Store, ok bool, err error) {
	chosen, err := choice.load()
	if err != nil { // better than silently receiving everything again elsewhere
		return nil, false, err
	}
	if chosen == "" {
		received, err = store.Open(o.folder)
		return received, true, err
	}
	return openChosen(chosen, o.folder, o.background, t)
}

// openChosen opens the folder the user chose. It may be on a drive that is not
// connected; then the user decides whether to use the standard folder again. ok
// is false if the user would rather quit.
func openChosen(chosen, standard string, background bool, t *i18n.Translator) (received *store.Store, ok bool, err error) {
	attempts := 1
	if background {
		attempts = folderAttempts
	}
	for {
		for i := range attempts {
			if i > 0 {
				time.Sleep(folderPause)
			}
			// Not created again if it is gone: an empty folder would hide the problem.
			if store.Exists(chosen) {
				if received, err = store.Open(chosen); err == nil {
					return received, true, nil
				}
			}
		}
		text := t.Text("folder.missing", i18n.Args{"path": chosen, "standard": standard})
		switch ask(text) {
		case desktop.TryAgain:
			attempts = 1
		case desktop.Continue:
			received, err = store.Open(standard)
			return received, true, err
		default:
			return nil, false, nil
		}
	}
}
