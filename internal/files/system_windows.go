// SPDX-License-Identifier: GPL-3.0-only

package files

import (
	"time"

	"golang.org/x/sys/windows"
)

// FreeSpace returns how many bytes can still be stored on the disk of a folder.
func FreeSpace(dir string) (int64, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var free uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, nil, nil); err != nil {
		return 0, err
	}
	return int64(free), nil
}

// SetTimes sets both the creation and the modification time shown in Explorer.
func SetTimes(path string, t time.Time) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(p, windows.FILE_WRITE_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	ft := windows.NsecToFiletime(t.UnixNano())
	return windows.SetFileTime(h, &ft, nil, &ft)
}

// Hide keeps a folder out of sight in Explorer.
func Hide(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	attributes, err := windows.GetFileAttributes(p)
	if err != nil || attributes&windows.FILE_ATTRIBUTE_HIDDEN != 0 {
		return err
	}
	return windows.SetFileAttributes(p, attributes|windows.FILE_ATTRIBUTE_HIDDEN)
}
