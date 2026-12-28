// SPDX-License-Identifier: GPL-3.0-only

//go:build !windows

package desktop

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"foldkite/internal/files"
)

// There is no tray icon and no window of its own here: the program runs in the
// terminal and the page opens in the browser.

var errWindowsOnly = errors.New("only on Windows")

// Open opens a folder, file or address with its default program.
func (*Shell) Open(target string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", target).Start()
	}
	return exec.Command("xdg-open", target).Start()
}

// Reveal opens the folder of a file.
func (s *Shell) Reveal(path string) error { return s.Open(filepath.Dir(path)) }

// Recycle deletes a file or folder.
func (*Shell) Recycle(path string) error { return os.RemoveAll(path) }

// Copy always fails.
func (*Shell) Copy([]string) error { return errWindowsOnly }

// ShowWindow opens the page in the browser.
func (s *Shell) ShowWindow() error { return s.Open(s.url) }

// Autostart is always off.
func (*Shell) Autostart() bool { return false }

// SetAutostart always fails.
func (*Shell) SetAutostart(bool) error { return errWindowsOnly }

// RefreshAutostart does nothing.
func (*Shell) RefreshAutostart() {}

// Thumbnail returns the photo itself: browsers scale it.
func (*Shell) Thumbnail(path string) ([]byte, error) {
	switch filepath.Ext(path) {
	case ".heic", ".HEIC":
		return nil, errWindowsOnly
	}
	if files.KindOf(path) != files.Photo {
		return nil, errWindowsOnly
	}
	return os.ReadFile(path)
}

// Run waits until an error arrives on failed.
func (t Tray) Run(failed <-chan error) error {
	fmt.Println(appName + ": " + t.Shell.url)
	return <-failed
}

// RunWindow does nothing.
func RunWindow(url, dataDir string) {}

// AllowForeground does nothing.
func AllowForeground() {}

// ShowMessage prints an error.
func ShowMessage(text string) { fmt.Fprintln(os.Stderr, text) }

// Ask prints a question. Nobody is there to answer.
func Ask(text string) Answer {
	ShowMessage(text)
	return Cancel
}

// Languages returns the language of the terminal.
func Languages() []string { return []string{os.Getenv("LANG")} }
