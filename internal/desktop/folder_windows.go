// SPDX-License-Identifier: GPL-3.0-only

package desktop

import (
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	clsidFileOpenDialog = windows.GUID{Data1: 0xdc1c5a9c, Data2: 0xe88a, Data3: 0x4dde,
		Data4: [8]byte{0xa5, 0xa1, 0x60, 0xf8, 0x2a, 0x20, 0xae, 0xf7}}
	iidFileOpenDialog = windows.GUID{Data1: 0xd57c7288, Data2: 0xd4ad, Data3: 0x4768,
		Data4: [8]byte{0xbe, 0x02, 0x9d, 0x96, 0x95, 0x32, 0xd9, 0x60}}
	iidShellItem = windows.GUID{Data1: 0x43826d1e, Data2: 0xe718, Data3: 0x42ee,
		Data4: [8]byte{0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}}
)

// fileDialog is the memory layout of IFileOpenDialog, as far as it is used.
type fileDialog struct {
	vtbl *struct {
		queryInterface, addRef, release                  uintptr
		show                                             uintptr
		setFileTypes, setFileTypeIndex, getFileTypeIndex uintptr
		advise, unadvise                                 uintptr
		setOptions, getOptions                           uintptr
		setDefaultFolder, setFolder, getFolder           uintptr
		getCurrentSelection                              uintptr
		setFileName, getFileName                         uintptr
		setTitle, setOkButtonLabel, setFileNameLabel     uintptr
		getResult                                        uintptr
	}
}

// shellItem is the memory layout of IShellItem, as far as it is used.
type shellItem struct {
	vtbl *struct {
		queryInterface, addRef, release          uintptr
		bindToHandler, getParent, getDisplayName uintptr
	}
}

// chooseFolder lets the user pick a folder in the dialog of Windows, starting at
// current. It returns nothing if the user cancels. The dialog blocks its thread,
// so it must not run on that of the window.
func chooseFolder(owner uintptr, current string) (string, error) {
	runtime.LockOSThread() // COM belongs to the thread that initialised it
	defer runtime.UnlockOSThread()
	const apartmentThreaded = 2
	if hr, _, _ := pCoInit.Call(0, apartmentThreaded); int32(hr) >= 0 {
		defer pCoUninit.Call()
	}
	var d *fileDialog
	const inProcess = 1
	if hr, _, _ := pCoCreate.Call(uintptr(unsafe.Pointer(&clsidFileOpenDialog)), 0, inProcess,
		uintptr(unsafe.Pointer(&iidFileOpenDialog)), uintptr(unsafe.Pointer(&d))); int32(hr) < 0 || d == nil {
		return "", syscall.Errno(uint32(hr))
	}
	self := uintptr(unsafe.Pointer(d))
	defer syscall.SyscallN(d.vtbl.release, self)

	var options uint32
	syscall.SyscallN(d.vtbl.getOptions, self, uintptr(unsafe.Pointer(&options)))
	const pickFolders, forceFileSystem = 0x20, 0x40
	if hr, _, _ := syscall.SyscallN(d.vtbl.setOptions, self, uintptr(options|pickFolders|forceFileSystem)); int32(hr) < 0 {
		return "", syscall.Errno(uint32(hr))
	}
	if p, err := syscall.UTF16PtrFromString(current); err == nil {
		var folder *shellItem
		pParseItem.Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&folder)))
		if folder != nil { // it may be on a drive that is not connected
			syscall.SyscallN(d.vtbl.setFolder, self, uintptr(unsafe.Pointer(folder)))
			syscall.SyscallN(folder.vtbl.release, uintptr(unsafe.Pointer(folder)))
		}
	}
	const cancelled = 0x800704C7
	if hr, _, _ := syscall.SyscallN(d.vtbl.show, self, owner); uint32(hr) == cancelled {
		return "", nil
	} else if int32(hr) < 0 {
		return "", syscall.Errno(uint32(hr))
	}
	var item *shellItem
	if hr, _, _ := syscall.SyscallN(d.vtbl.getResult, self, uintptr(unsafe.Pointer(&item))); int32(hr) < 0 || item == nil {
		return "", syscall.Errno(uint32(hr))
	}
	defer syscall.SyscallN(item.vtbl.release, uintptr(unsafe.Pointer(item)))
	const fileSystemPath = 0x80058000
	var name *uint16
	if hr, _, _ := syscall.SyscallN(item.vtbl.getDisplayName, uintptr(unsafe.Pointer(item)), fileSystemPath,
		uintptr(unsafe.Pointer(&name))); int32(hr) < 0 || name == nil {
		return "", syscall.Errno(uint32(hr))
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(name))
	return windows.UTF16PtrToString(name), nil
}
