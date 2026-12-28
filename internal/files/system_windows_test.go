// SPDX-License-Identifier: GPL-3.0-only

package files

import (
	"testing"

	"golang.org/x/sys/windows"
)

func TestHide(t *testing.T) {
	dir := t.TempDir()
	for range 2 {
		if err := Hide(dir); err != nil {
			t.Fatal(err)
		}
	}
	p, _ := windows.UTF16PtrFromString(dir)
	if a, err := windows.GetFileAttributes(p); err != nil || a&windows.FILE_ATTRIBUTE_HIDDEN == 0 || a&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		t.Fatal(a, err)
	}
}
