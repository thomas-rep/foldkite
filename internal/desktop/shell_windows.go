// SPDX-License-Identifier: GPL-3.0-only

package desktop

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"foldkite/internal/i18n"
)

// Open opens a folder, file or address with its default program.
func (*Shell) Open(target string) error {
	p, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	const showNormal = 1
	if r, _, _ := pShellExecute.Call(0, 0, uintptr(unsafe.Pointer(p)), 0, 0, showNormal); r <= 32 {
		return &i18n.Error{Key: "error.open", Args: i18n.Args{"path": target}, Err: fmt.Errorf("error %d", r)}
	}
	return nil
}

// Reveal shows a file selected in Explorer.
func (*Shell) Reveal(path string) error {
	c := exec.Command("explorer.exe")
	// Explorer parses its own command line and needs exactly this quoting.
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}

// Recycle moves a file or folder to the Recycle Bin.
func (*Shell) Recycle(path string) error {
	from, err := syscall.UTF16FromString(path)
	if err != nil {
		return err
	}
	from = append(from, 0) // a list of paths, ended by an empty one
	const (
		opDelete                           = 3
		silent, noConfirm, allowUndo       = 0x4, 0x10, 0x40
		noErrorWindow, warnIfNotRecyclable = 0x400, 0x4000
	)
	op := struct { // SHFILEOPSTRUCTW as laid out on 64-bit Windows
		window   uintptr
		function uint32
		from, to *uint16
		flags    uint16
		aborted  int32
		mappings uintptr
		title    *uint16
	}{function: opDelete, from: &from[0], flags: silent | noConfirm | allowUndo | noErrorWindow | warnIfNotRecyclable}
	if r, _, _ := pFileOperation.Call(uintptr(unsafe.Pointer(&op))); r != 0 || op.aborted != 0 {
		return fmt.Errorf("moving %s to the Recycle Bin: error %d", path, r)
	}
	return nil
}

// ShowWindow shows the window, or an Edge window if the web view is unavailable.
func (s *Shell) ShowWindow() error {
	if h := findWindow(); h != 0 {
		bringToFront(h)
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	AllowForeground()
	c := exec.Command(exe, "-window", s.url)
	if err := c.Start(); err != nil {
		return s.openEdge()
	}
	go func() {
		if err := c.Wait(); err != nil {
			log.Printf("window: %v; falling back to Edge", err)
			if err := s.openEdge(); err != nil {
				log.Printf("fallback: %v", err)
			}
		}
	}()
	return nil
}

// openEdge is the fallback on PCs without WebView2: an Edge window without tabs
// or an address bar, or else the default browser.
func (s *Shell) openEdge() error {
	for _, variable := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
		dir := os.Getenv(variable)
		if dir == "" {
			continue
		}
		edge := filepath.Join(dir, "Microsoft", "Edge", "Application", "msedge.exe")
		if _, err := os.Stat(edge); err == nil && start(edge, "--app="+s.url) == nil {
			return nil
		}
	}
	return s.Open(s.url)
}

// start launches a program and releases its handle, since this process runs for days.
func start(name string, args ...string) error {
	c := exec.Command(name, args...)
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}

// AllowForeground lets the running copy show its window on top when the user
// started the program a second time.
func AllowForeground() { pAllowForeground.Call(0xFFFFFFFF) }

// ShowMessage shows an error in a box of its own.
func ShowMessage(text string) {
	const iconError, foreground = 0x10, 0x10000
	pMessageBox.Call(0, uintptr(unsafe.Pointer(utf16(text))), uintptr(unsafe.Pointer(utf16(appName))), iconError|foreground)
}

// Ask shows a question with the buttons Cancel, Try Again and Continue.
func Ask(text string) Answer {
	const buttons, iconWarning, foreground = 6, 0x30, 0x10000
	r, _, _ := pMessageBox.Call(0, uintptr(unsafe.Pointer(utf16(text))), uintptr(unsafe.Pointer(utf16(appName))),
		buttons|iconWarning|foreground)
	switch r {
	case 10:
		return TryAgain
	case 11:
		return Continue
	}
	return Cancel
}

// Languages returns the languages of Windows in the order the user prefers them.
func Languages() []string {
	list, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME)
	if err != nil {
		log.Printf("languages: %v", err)
	}
	return list
}
