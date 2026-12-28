// SPDX-License-Identifier: GPL-3.0-only

// Package desktop is everything that is specific to Windows: the icon in the
// notification area, the window, opening files, thumbnails and starting with
// Windows. On other systems it does just enough to work on the rest of the
// program.
package desktop

import (
	"encoding/binary"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	unicode16 "unicode/utf16"

	"foldkite/internal/files"
	"foldkite/internal/i18n"
	"foldkite/internal/updates"
)

const appName = "Foldkite"

// Shell opens files and folders, and the window.
type Shell struct {
	url string // of the page shown in the window
}

// NewShell returns a Shell whose window shows the page at url.
func NewShell(url string) *Shell { return &Shell{url} }

// Tray is the icon in the notification area. Closing the window does not stop the
// program; this icon does.
type Tray struct {
	Shell     *Shell
	Folder    func() string // opened from the menu
	Status    func() string // shown in the menu and when pointing at the icon
	Text      func(key string, args i18n.Args) string
	ShowError func(error)
	Working   func() bool                          // files are moving: the PC has to stay awake
	Notice    func() (title, text string, ok bool) // something to tell the user, once
	ShowNews  func() error                         // the user clicked on the notice
}

// Answer is what the user chose in Ask.
type Answer int

// The answers to Ask.
const (
	Cancel Answer = iota
	TryAgain
	Continue
)

// mayOpen limits what the page can ask the window to open.
func mayOpen(target string) bool {
	if strings.HasPrefix(target, "ms-settings:network-") || target == updates.Page || isWebLink(target) {
		return true
	}
	fi, err := os.Stat(target)
	return err == nil && filepath.IsAbs(target) && (fi.IsDir() || files.OpensDirectly(target))
}

// isWebLink reports whether Windows would open the target in the browser. A text
// from a phone may contain any address, but nothing else may be started by it.
func isWebLink(target string) bool {
	u, err := url.Parse(target)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && !strings.ContainsAny(target, "\" \t\r\n")
}

// mayReveal keeps anything but a path from Explorer's command line.
func mayReveal(target string) bool {
	_, err := os.Stat(target)
	return err == nil && filepath.IsAbs(target) && !strings.Contains(target, `"`)
}

// fill copies a text into a field of fixed size in UTF-16, ended by a zero. What
// does not fit is cut off, but never in the middle of a character.
func fill(field []uint16, text string) {
	clear(field)
	units := unicode16.Encode([]rune(text))
	if room := len(field) - 1; len(units) > room {
		if unicode16.IsSurrogate(rune(units[room])) && units[room] >= 0xDC00 { // its first half would be left
			room--
		}
		units = units[:room]
	}
	copy(field, units)
}

// fileList lays paths out the way Windows passes files between programs: a
// DROPFILES structure, then the paths, each ended by a zero, then another zero.
func fileList(paths []string) []byte {
	const headerSize = 20
	b := make([]byte, headerSize)
	binary.LittleEndian.PutUint32(b, headerSize)
	b[16] = 1 // the paths are UTF-16
	for _, path := range paths {
		for _, unit := range unicode16.Encode([]rune(path)) {
			b = binary.LittleEndian.AppendUint16(b, unit)
		}
		b = append(b, 0, 0)
	}
	return append(b, 0, 0)
}
