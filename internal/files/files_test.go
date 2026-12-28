// SPDX-License-Identifier: GPL-3.0-only

package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{
		`..\..\evil.exe`:     ".._.._evil.exe",
		"../x":               ".._x",
		"..":                 "unnamed",
		"":                   "unnamed",
		"CON.jpg":            "_CON.jpg",
		"con .txt":           "_con .txt",
		"COM¹.txt":           "_COM¹.txt",
		"CONOUT$":            "_CONOUT$",
		"Console.txt":        "Console.txt",
		"a. ":                "a",
		"照片?.HEIC":           "照片_.HEIC",
		"C:x":                "C_x",
		"photo\u202egpj.exe": "photogpj.exe", // would be shown as photoexe.jpg
	} {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
	long := SafeName(strings.Repeat("长", 300) + ".jpg")
	if len([]rune(long)) != 120 || !strings.HasSuffix(long, ".jpg") {
		t.Errorf("a long name must be cut but keep its extension: %q", long)
	}
}

func TestOpensDirectly(t *testing.T) {
	for name, want := range map[string]bool{"a.jpg": true, "a.PDF": true, "a.exe": false, "a.bat": false, "a.lnk": false, "a": false} {
		if got := OpensDirectly(name); got != want {
			t.Errorf("OpensDirectly(%q) = %v", name, got)
		}
	}
}

func TestWriteJSONReplacesTheWholeFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.json")
	for _, v := range []any{strings.Repeat("x", 100), 1} {
		if err := WriteJSON(path, v); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(path)
	if err != nil || strings.TrimSpace(string(b)) != "1" {
		t.Fatalf("%q, %v", b, err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Fatalf("temporary files left: %v", entries)
	}
}
