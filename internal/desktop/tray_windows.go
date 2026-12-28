// SPDX-License-Identifier: GPL-3.0-only

package desktop

import (
	"log"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	nimAdd, nimModify, nimDelete = 0, 1, 2
	nifMessage, nifIcon, nifTip  = 1, 2, 4
	nifInfo                      = 0x10
	balloonClicked               = 0x405

	menuOpen, menuFolder, menuAutostart, menuQuit = 1, 2, 3, 4

	refreshInterval = 2000 // milliseconds
)

type notifyIconData struct {
	size                uint32
	hwnd                uintptr
	id, flags, callback uint32
	icon                uintptr
	tip                 [128]uint16
	state, stateMask    uint32
	info                [256]uint16
	version             uint32
	infoTitle           [64]uint16
	infoFlags           uint32
	guid                [16]byte
	balloonIcon         uintptr
}

type trayIcon struct {
	Tray
	window uintptr
	data   notifyIconData
	shown  bool
	awake  bool    // Windows has been asked not to sleep
	large  uintptr // the icon for notices
}

// refresh adds the icon if it is missing and keeps its tooltip current. Adding
// can fail while Windows is still signing in, so the timer keeps trying.
func (t *trayIcon) refresh() {
	var next [128]uint16
	fill(next[:], "Foldkite\n"+t.Status())
	if t.shown && next == t.data.tip {
		return
	}
	t.data.tip = next
	op := uintptr(nimAdd)
	if t.shown {
		op = nimModify
	}
	ok, _, _ := pNotifyIcon.Call(op, uintptr(unsafe.Pointer(&t.data)))
	t.shown = ok != 0
}

// stayAwake keeps the PC from falling asleep by itself during a transfer. The
// display may switch off, and the user can still send the PC to sleep. Windows
// keeps the request for each thread, so this has to run on the tray's own.
func (t *trayIcon) stayAwake() {
	working := t.Working()
	if working == t.awake {
		return
	}
	const continuous, systemRequired = 0x80000000, 1
	state := uintptr(continuous)
	if working {
		state |= systemRequired
	}
	if r, _, err := pSetExecution.Call(state); r == 0 {
		log.Printf("keep the PC awake: %v", err)
		return
	}
	t.awake = working
}

// notify tells the user what has arrived, unless they are looking at the window.
func (t *trayIcon) notify() {
	title, text, ok := t.Notice()
	if !ok || !t.shown {
		return
	}
	if front, _, _ := pGetForeground.Call(); front != 0 && front == findWindow() {
		return
	}
	const userIcon, noSound, largeIcon, respectQuietTime = 4, 0x10, 0x20, 0x80
	n := t.data // a copy, or the notice would appear again with the next change of the tip
	n.flags = nifInfo
	n.infoFlags = userIcon | noSound | largeIcon | respectQuietTime
	n.balloonIcon = t.large
	if t.large == 0 {
		n.infoFlags = noSound | respectQuietTime | 1 // the icon for information
	}
	fill(n.infoTitle[:], title)
	fill(n.info[:], text)
	if r, _, _ := pNotifyIcon.Call(nimModify, uintptr(unsafe.Pointer(&n))); r == 0 {
		log.Print("the notice could not be shown")
	}
}

func (t *trayIcon) menu() {
	m, _, _ := pCreateMenu.Call()
	if m == 0 {
		return
	}
	defer pDestroyMenu.Call(m)
	const grayed, checked, separator = 1, 8, 0x800
	add := func(flags, id uintptr, text string) {
		pAppendMenu.Call(m, flags, id, uintptr(unsafe.Pointer(utf16(text))))
	}
	add(grayed, 0, t.Status())
	add(separator, 0, "")
	add(0, menuOpen, t.Text("tray.open", nil))
	add(0, menuFolder, t.Text("tray.folder", nil))
	add(separator, 0, "")
	auto := uintptr(0)
	if t.Shell.Autostart() {
		auto = checked
	}
	add(auto, menuAutostart, t.Text("tray.autostart", nil))
	add(0, menuQuit, t.Text("tray.quit", nil))
	pSetDefaultItem.Call(m, menuOpen, 0)

	var p point
	pGetCursor.Call(uintptr(unsafe.Pointer(&p)))
	pSetForeground.Call(t.window) // otherwise the menu stays open when clicking elsewhere
	const rightButton, returnCmd = 2, 0x100
	id, _, _ := pTrackMenu.Call(m, rightButton|returnCmd, uintptr(p.x), uintptr(p.y), 0, t.window, 0)
	pPostMessage.Call(t.window, 0, 0, 0)

	var err error
	switch id {
	case menuOpen:
		err = t.Shell.ShowWindow()
	case menuFolder:
		err = t.Shell.Open(t.Folder())
	case menuAutostart:
		err = t.Shell.SetAutostart(auto == 0)
	case menuQuit:
		pPostMessage.Call(t.window, wmClose, 0, 0)
	}
	if err != nil {
		t.ShowError(err)
	}
}

// Run shows the icon until the user quits, or until an error arrives on failed.
func (tray Tray) Run(failed <-chan error) error {
	runtime.LockOSThread() // a window belongs to the thread that created it
	t := &trayIcon{Tray: tray}
	created, _, _ := pRegisterMessage.Call(uintptr(unsafe.Pointer(utf16("TaskbarCreated"))))
	proc := syscall.NewCallback(func(hwnd, msg, w, l uintptr) uintptr {
		switch msg {
		case wmTray:
			switch l & 0xffff {
			case wmLButtonUp:
				if err := t.Shell.ShowWindow(); err != nil {
					t.ShowError(err)
				}
			case wmRButtonUp:
				t.menu()
			case balloonClicked:
				if err := t.ShowNews(); err != nil {
					t.ShowError(err)
				}
			}
			return 0
		case wmTimer:
			t.refresh()
			t.stayAwake()
			t.notify()
			return 0
		case wmDestroy:
			closeWindow()
			pNotifyIcon.Call(nimDelete, uintptr(unsafe.Pointer(&t.data)))
			pPostQuit.Call(0)
			return 0
		case created: // Explorer restarted and forgot every icon
			if created != 0 {
				t.shown = false
				t.refresh()
				return 0
			}
		}
		r, _, _ := pDefWindowProc.Call(hwnd, msg, w, l)
		return r
	})
	inst, _, _ := pGetModule.Call(0)
	class := utf16("FoldkiteTray")
	wc := wndClass{proc: proc, instance: inst, className: class}
	wc.size = uint32(unsafe.Sizeof(wc))
	if r, _, err := pRegisterClass.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return err
	}
	// Never shown. A message-only window would miss TaskbarCreated.
	hwnd, _, err := pCreateWindow.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(class)),
		0, 0, 0, 0, 0, 0, 0, inst, 0)
	if hwnd == 0 {
		return err
	}
	t.window = hwnd
	const cxSmIcon, cySmIcon = 49, 50
	cx, _, _ := pGetMetrics.Call(cxSmIcon)
	cy, _, _ := pGetMetrics.Call(cySmIcon)
	icon, _, _ := pLoadImage.Call(inst, iconResource, imageIcon, cx, cy, 0)
	const cxIcon, cyIcon = 11, 12
	cx, _, _ = pGetMetrics.Call(cxIcon)
	cy, _, _ = pGetMetrics.Call(cyIcon)
	t.large, _, _ = pLoadImage.Call(inst, iconResource, imageIcon, cx, cy, 0)
	if icon == 0 { // built without the .syso resource: use the stock application icon
		const idiApplication, shared = 32512, 0x8000
		icon, _, _ = pLoadImage.Call(0, idiApplication, imageIcon, 0, 0, shared)
	}
	t.data = notifyIconData{hwnd: hwnd, id: 1, flags: nifMessage | nifIcon | nifTip, callback: wmTray, icon: icon}
	t.data.size = uint32(unsafe.Sizeof(t.data))
	t.refresh()
	pSetTimer.Call(hwnd, 1, refreshInterval, 0)

	failure := make(chan error, 1)
	go func() {
		failure <- <-failed
		pPostMessage.Call(hwnd, wmClose, 0, 0)
	}()
	var m message
	for {
		r, _, err := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) == -1 {
			return err
		}
		if r == 0 {
			break
		}
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
	select {
	case err := <-failure:
		return err
	default:
		return nil
	}
}
