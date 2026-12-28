// SPDX-License-Identifier: GPL-3.0-only

package desktop

import (
	"os"
	"syscall"
	"unsafe"

	"foldkite/internal/i18n"
)

// Starting with Windows uses the current user's Run key: no administrator
// rights, and it is listed in Task Manager's startup page.
const (
	runKey  = `Software\Microsoft\Windows\CurrentVersion\Run`
	runName = "Foldkite"
)

func autostartCommand() string {
	const typeString = 2
	var buf [2048]uint16
	n := uint32(unsafe.Sizeof(buf))
	r, _, _ := pRegGet.Call(currentUser, uintptr(unsafe.Pointer(utf16(runKey))), uintptr(unsafe.Pointer(utf16(runName))),
		typeString, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if r != 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:])
}

// Autostart reports whether the program starts with Windows.
func (*Shell) Autostart() bool { return autostartCommand() != "" }

// SetAutostart makes the program start with Windows, or no longer.
func (*Shell) SetAutostart(on bool) error {
	key, name := uintptr(unsafe.Pointer(utf16(runKey))), uintptr(unsafe.Pointer(utf16(runName)))
	if !on {
		if r, _, _ := pRegDelete.Call(currentUser, key, name); r != 0 && syscall.Errno(r) != syscall.ERROR_FILE_NOT_FOUND {
			return &i18n.Error{Key: "error.autostartOff", Err: syscall.Errno(r)}
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	v, err := syscall.UTF16FromString(`"` + exe + `" -no-browser`)
	if err != nil {
		return err
	}
	const regSZ = 1
	if r, _, _ := pRegSet.Call(currentUser, key, name, regSZ, uintptr(unsafe.Pointer(&v[0])), uintptr(len(v)*2)); r != 0 {
		return &i18n.Error{Key: "error.autostartOn", Err: syscall.Errno(r)}
	}
	return nil
}

// RefreshAutostart follows the program if the user moved it since switching this on.
func (s *Shell) RefreshAutostart() {
	if s.Autostart() {
		_ = s.SetAutostart(true) // the user can still switch it on again
	}
}
