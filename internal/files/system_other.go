// SPDX-License-Identifier: GPL-3.0-only

//go:build !windows

package files

import (
	"os"
	"syscall"
	"time"
)

// FreeSpace returns how many bytes can still be stored on the disk of a folder.
func FreeSpace(dir string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize), nil
}

// SetTimes sets the time a file was last modified.
func SetTimes(path string, t time.Time) error { return os.Chtimes(path, t, t) }

// Hide does nothing: here the dot at the start of the name hides a folder.
func Hide(string) error { return nil }
