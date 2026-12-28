// SPDX-License-Identifier: GPL-3.0-only

// Package files holds what the rest of the program needs to handle files
// safely: names that are valid on Windows, checksums, writes that survive a
// power cut, and which types may be opened with a click.
package files

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	maxNameLength      = 120 // in characters
	maxExtensionLength = 12
	maxCopies          = 100_000
)

// WriteJSON replaces a file in one step, so that a crash or a power cut leaves
// either the old content or the new.
func WriteJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return Replace(path, 0o600, func(f *os.File) error {
		_, err := f.Write(b)
		return err
	})
}

// Replace gives a file new content in one step, like WriteJSON.
func Replace(path string, mode os.FileMode, write func(*os.File) error) error {
	temporary := path + ".tmp"
	f, err := os.OpenFile(temporary, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	err = write(f)
	if err == nil {
		err = f.Sync() // or a power cut could leave an empty file under the real name
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

// Hash returns the SHA-256 of a file in hex, and its size.
func Hash(path string) (sum string, size int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	return hash(f)
}

// SyncAndHash flushes a file to disk before reading it back, so that a file
// found to be complete still is after a power cut.
func SyncAndHash(path string) (sum string, size int64, err error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	if err := f.Sync(); err != nil {
		return "", 0, err
	}
	return hash(f)
}

func hash(r io.Reader) (string, int64, error) {
	h := sha256.New()
	n, err := io.Copy(h, r)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

// FreePath returns a path in dir that does not exist yet, adding a number to
// the name if necessary. If a file with the same content is already there, it
// returns that one and exists is true, so sending twice creates no duplicates.
func FreePath(dir, name, sum string, size int64) (path string, exists bool, err error) {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for i := 1; i < maxCopies; i++ {
		path := filepath.Join(dir, name)
		if i > 1 {
			path = filepath.Join(dir, numbered(base, i, ext))
		}
		fi, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return path, false, nil
		}
		if err != nil {
			return "", false, err
		}
		if fi.Mode().IsRegular() && fi.Size() == size {
			if found, _, err := Hash(path); err == nil && found == sum {
				return path, true, nil
			}
		}
	}
	return "", false, errors.New("too many files with the same name")
}

// numbered adds a number to a name and keeps it within the length SafeName allows.
func numbered(base string, i int, ext string) string {
	if utf8.RuneCountInString(ext) > maxExtensionLength { // only a dot somewhere in the name
		base, ext = base+ext, ""
	}
	end := fmt.Sprintf(" (%d)%s", i, ext)
	if b, room := []rune(base), maxNameLength-utf8.RuneCountInString(end); len(b) > room {
		base = strings.TrimRight(string(b[:room]), ". ")
	}
	return base + end
}

// Windows gives these names to devices, with any extension.
var reservedName = regexp.MustCompile(`(?i)^(con|conin\$|conout\$|prn|aux|nul|com[0-9¹²³]|lpt[0-9¹²³]) *(\.|$)`)

// SafeName turns any text into a single path component that is valid on Windows.
func SafeName(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case isDirectionMark(r):
			return -1
		case r < ' ', r == utf8.RuneError, strings.ContainsRune(`<>:"/\|?*`, r):
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(strings.TrimSpace(name), ". ")
	if name == "" {
		return "unnamed"
	}
	if reservedName.MatchString(name) {
		name = "_" + name
	}
	if r := []rune(name); len(r) > maxNameLength {
		ext := []rune(filepath.Ext(name))
		if len(ext) > maxExtensionLength {
			ext = nil
		}
		name = strings.TrimRight(string(r[:maxNameLength-len(ext)]), ". ") + string(ext)
	}
	return name
}

// isDirectionMark finds characters that change the reading direction. They can
// make "gpj.exe" look like "exe.jpg".
func isDirectionMark(r rune) bool {
	return r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069 || r == 0x200E || r == 0x200F || r == 0x061C
}
