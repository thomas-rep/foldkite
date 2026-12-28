// SPDX-License-Identifier: GPL-3.0-only

package desktop

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Handing files to other programs, through the clipboard or by dragging. Both use
// the same two formats: the list of files, and the wish to copy, not to move them.

const (
	formatFiles = 15 // CF_HDROP
	effectCopy  = 1  // DROPEFFECT_COPY
)

// effectFormat says whether the files are to be copied or moved.
func effectFormat() uintptr {
	f, _, _ := pRegisterFormat.Call(uintptr(unsafe.Pointer(utf16("Preferred DropEffect"))))
	return f
}

// globalCopy puts bytes into memory that can be given to the system.
func globalCopy(b []byte) (uintptr, error) {
	const moveable = 2
	h, _, err := pGlobalAlloc.Call(moveable, uintptr(len(b)))
	if h == 0 {
		return 0, err
	}
	p, _, err := pGlobalLock.Call(h)
	if p == 0 {
		pGlobalFree.Call(h)
		return 0, err
	}
	pMoveMemory.Call(p, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	pGlobalUnlock.Call(h)
	return h, nil
}

// Copy puts files on the clipboard.
func (*Shell) Copy(paths []string) error {
	runtime.LockOSThread() // the clipboard belongs to the thread that opened it
	defer runtime.UnlockOSThread()
	// The clipboard needs an owner. What is on it stays when this window goes.
	const messageOnly = ^uintptr(2) // HWND_MESSAGE
	owner, _, err := pCreateWindow.Call(0, uintptr(unsafe.Pointer(utf16("STATIC"))), 0, 0, 0, 0, 0, 0, messageOnly, 0, 0, 0)
	if owner == 0 {
		return fmt.Errorf("clipboard window: %w", err)
	}
	defer pDestroyWindow.Call(owner)
	if err := openClipboard(owner); err != nil {
		return err
	}
	defer pCloseClipboard.Call()
	if r, _, err := pEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("empty the clipboard: %w", err)
	}
	if err := setClipboard(formatFiles, fileList(paths)); err != nil {
		return err
	}
	return setClipboard(effectFormat(), []byte{effectCopy, 0, 0, 0})
}

// openClipboard waits a moment if another program is using the clipboard.
func openClipboard(owner uintptr) error {
	var err error
	for range 10 {
		var r uintptr
		if r, _, err = pOpenClipboard.Call(owner); r != 0 {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("open the clipboard: %w", err)
}

func setClipboard(format uintptr, b []byte) error {
	h, err := globalCopy(b)
	if err != nil {
		return err
	}
	if r, _, err := pSetClipboard.Call(format, h); r == 0 { // otherwise it now belongs to the system
		pGlobalFree.Call(h)
		return fmt.Errorf("set the clipboard: %w", err)
	}
	return nil
}

var iidDataObject = windows.GUID{Data1: 0x0000010e, Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}

// dataObject is the memory layout of IDataObject, as far as it is used.
type dataObject struct {
	vtbl *struct {
		queryInterface, addRef, release          uintptr
		getData, getDataHere, queryGetData       uintptr
		getCanonicalFormat, setData, enumFormats uintptr
		dAdvise, dUnadvise, enumDAdvise          uintptr
	}
}

type formatEtc struct {
	format uint16
	device uintptr
	aspect uint32
	index  int32
	medium uint32
}

type storageMedium struct {
	kind   uint32
	handle uintptr
	owner  uintptr
}

func (d *dataObject) set(format uintptr, b []byte) error {
	h, err := globalCopy(b)
	if err != nil {
		return err
	}
	const content, globalMemory, handOver = 1, 1, 1
	f := formatEtc{format: uint16(format), aspect: content, index: -1, medium: globalMemory}
	m := storageMedium{kind: globalMemory, handle: h}
	hr, _, _ := syscall.SyscallN(d.vtbl.setData, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&f)),
		uintptr(unsafe.Pointer(&m)), handOver)
	if int32(hr) < 0 {
		pGlobalFree.Call(h)
		return syscall.Errno(uint32(hr))
	}
	return nil
}

// isMouseDown tells whether the main button is still pressed.
func isMouseDown() bool {
	const swapped, left, right = 23, 1, 2
	button := uintptr(left)
	if r, _, _ := pGetMetrics.Call(swapped); r != 0 {
		button = right
	}
	state, _, _ := pGetKeyState.Call(button)
	return state&0x8000 != 0
}

// dragFiles lets the user drop files on another program. It returns when the mouse
// button is released, and must run on the thread of the window.
func dragFiles(hwnd uintptr, paths []string) error {
	if len(paths) == 0 || !isMouseDown() {
		return nil
	}
	var d *dataObject
	hr, _, _ := pCreateData.Call(0, 0, 0, 0, uintptr(unsafe.Pointer(&iidDataObject)), uintptr(unsafe.Pointer(&d)))
	if int32(hr) < 0 || d == nil {
		return fmt.Errorf("create data object: %w", syscall.Errno(uint32(hr)))
	}
	defer syscall.SyscallN(d.vtbl.release, uintptr(unsafe.Pointer(d)))
	if err := errors.Join(d.set(formatFiles, fileList(paths)), d.set(effectFormat(), []byte{effectCopy, 0, 0, 0})); err != nil {
		return err
	}
	var effect uint32
	hr, _, _ = pDoDragDrop.Call(hwnd, uintptr(unsafe.Pointer(d)), 0, effectCopy, uintptr(unsafe.Pointer(&effect)))
	if int32(hr) < 0 {
		return fmt.Errorf("drag: %w", syscall.Errno(uint32(hr)))
	}
	return nil
}
