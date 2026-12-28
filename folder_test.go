// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"os"
	"path/filepath"
	"testing"

	"foldkite/internal/desktop"
	"foldkite/internal/i18n"
	"foldkite/internal/store"
)

func TestChosenFolderIsUsedAgain(t *testing.T) {
	dir := t.TempDir()
	choice := folderChoice{filepath.Join(dir, "folder.json")}
	texts := i18n.New(filepath.Join(dir, "settings.json"), nil)
	o := options{folder: filepath.Join(dir, "standard")}

	start := func(want string) {
		t.Helper()
		received, ok, err := openFolder(o, choice, texts)
		if err != nil || !ok || received.Root() != want {
			t.Fatal(ok, err)
		}
		received.Close()
	}
	start(o.folder)
	chosen := filepath.Join(dir, "chosen")
	s, err := store.Open(chosen)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if err := choice.save(chosen); err != nil {
		t.Fatal(err)
	}
	start(chosen)

	// On a drive that is gone: neither created again nor replaced without asking.
	if err := os.RemoveAll(chosen); err != nil {
		t.Fatal(err)
	}
	asked := 0
	ask = func(string) desktop.Answer { asked++; return desktop.Cancel }
	defer func() { ask = desktop.Ask }()
	if _, ok, err := openFolder(o, choice, texts); ok || err != nil || asked != 1 {
		t.Fatal(ok, err, asked)
	}
	if _, err := os.Stat(chosen); err == nil {
		t.Fatal("created an empty folder")
	}
}
