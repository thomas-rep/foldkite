// SPDX-License-Identifier: GPL-3.0-only

package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	unicode16 "unicode/utf16"

	"foldkite/internal/updates"
)

func TestPageOpensOnlyHarmlessThings(t *testing.T) {
	dir := t.TempDir()
	path := func(name string) string { return filepath.Join(dir, name) }
	for _, name := range []string{"a.pdf", "a.exe", "a.lnk", "a.bat"} {
		if err := os.WriteFile(path(name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for target, want := range map[string]bool{
		dir:                        true,
		path("a.pdf"):              true,
		path("a.exe"):              false,
		path("a.lnk"):              false,
		path("a.bat"):              false,
		path("none.pdf"):           false,
		"ms-settings:network-wifi": true,
		"https://example.com":      true,
		"http://example.com/a?b=1": true,
		"https://":                 false,
		"file:///C:/Windows":       false,
		"javascript:alert(1)":      false,
		"ms-msdt:/id":              false,
		"https://a.b/\" /x":        false,
		updates.Page:               true,
		updates.Page + "/../x":     true,
		"cmd.exe":                  false,
	} {
		if got := mayOpen(target); got != want {
			t.Errorf("mayOpen(%q) = %v", target, got)
		}
	}
}

func TestPageRevealsOnlyFiles(t *testing.T) {
	dir := t.TempDir()
	quoted := filepath.Join(dir, `a",b.exe`) // not possible on Windows
	_ = os.WriteFile(quoted, nil, 0o600)
	for target, want := range map[string]bool{dir: true, quoted: false, filepath.Join(dir, "none"): false, ".": false} {
		if got := mayReveal(target); got != want {
			t.Errorf("mayReveal(%q) = %v", target, got)
		}
	}
}

func TestFileList(t *testing.T) {
	want := "\x14\x00\x00\x00" + strings.Repeat("\x00", 12) + "\x01\x00\x00\x00" + "a\x00\x00\x00" + "\x2b\x73\x3d\xd8\x00\xde\x00\x00" + "\x00\x00"
	if got := string(fileList([]string{"a", "猫😀"})); got != want {
		t.Fatalf("%q", got)
	}
}

func TestTextsAreCutBetweenCharacters(t *testing.T) {
	for text, want := range map[string]string{"ab": "ab", "abcdef": "abcd", "ab猫d": "ab猫d", "abc😀": "abc", "ab😀c": "ab😀"} {
		field := []uint16{9, 9, 9, 9, 9}
		fill(field, text)
		if got := strings.TrimRight(string(unicode16.Decode(field)), "\x00"); got != want || field[4] != 0 {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}
