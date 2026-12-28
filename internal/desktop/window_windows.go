// SPDX-License-Identifier: GPL-3.0-only

package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/jchv/go-webview2/pkg/edge"
	"github.com/jchv/go-webview2/webviewloader"

	"foldkite/internal/theme"
)

// The window runs as a second process of the same exe. Closing it gives back all
// the memory a web view needs, and nothing that goes wrong in it can stop the
// process that receives photos.

const (
	windowClass = "FoldkiteWindow"

	// Logical pixels; scaled by the display's DPI.
	windowWidth, windowHeight = 1040, 720
	minWidth, minHeight       = 760, 540

	// These match --base in style.css, so the title bar and the page look like one surface.
	baseLight, baseDark = 0xF6F3F2, 0x23201F // 0xBBGGRR
)

func findWindow() uintptr {
	h, _, _ := pFindWindow.Call(uintptr(unsafe.Pointer(utf16(windowClass))), 0)
	return h
}

func bringToFront(h uintptr) {
	const restore = 9
	if r, _, _ := pIsIconic.Call(h); r != 0 {
		pShowWindow.Call(h, restore)
	}
	pSetForeground.Call(h)
}

func closeWindow() {
	if h := findWindow(); h != 0 {
		pPostMessage.Call(h, wmClose, 0, 0)
	}
}

// darkMode reports whether the window is dark. choice is one of the constants in theme.
func darkMode(choice string) bool {
	if choice != theme.Auto {
		return choice == theme.Dark
	}
	const typeDword = 0x10
	light, n := uint32(1), uint32(4)
	r, _, _ := pRegGet.Call(currentUser,
		uintptr(unsafe.Pointer(utf16(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`))),
		uintptr(unsafe.Pointer(utf16("AppsUseLightTheme"))), typeDword, 0,
		uintptr(unsafe.Pointer(&light)), uintptr(unsafe.Pointer(&n)))
	return r == 0 && light == 0
}

// applyTheme colours the title bar. Windows 10 ignores the colour and keeps its own.
func applyTheme(hwnd uintptr, choice string) uintptr {
	dark, color := uint32(0), uint32(baseLight)
	if darkMode(choice) {
		dark, color = 1, baseDark
	}
	const useDark, captionColor = 20, 35
	pDwmSet.Call(hwnd, useDark, uintptr(unsafe.Pointer(&dark)), 4)
	pDwmSet.Call(hwnd, captionColor, uintptr(unsafe.Pointer(&color)), 4)
	return uintptr(color)
}

// loadWebView loads Microsoft's small WebView2 loader from disk. Otherwise the
// library unpacks it in memory, which can hang and looks suspicious to virus scanners.
func loadWebView(dir string) error {
	path := filepath.Join(dir, "WebView2Loader.dll")
	if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, webviewloader.WebView2Loader) {
		if err := os.WriteFile(path, webviewloader.WebView2Loader, 0o600); err != nil {
			return err
		}
	}
	_, err := syscall.LoadLibrary(path) // later lookups by name find this copy
	return err
}

// exitNoWebView tells the parent process to fall back to Edge.
const exitNoWebView = 3

const (
	webViewTimeout = 30 * time.Second // an installed but broken WebView2 may never answer
	normalDPI      = 96
)

// browserWindow is the window with the web view in it. All its methods run on
// the thread that created it.
type browserWindow struct {
	hwnd   uintptr
	chrome *edge.Chromium
	theme  string      // chosen by the user
	color  uintptr     // of the background, until the page is ready
	folder chan string // chosen by the user, on its way to the page
	drag   []string    // paths of the files the user is dragging out
}

// RunWindow shows the page until the user closes the window, then exits.
func RunWindow(url, dataDir string) {
	runtime.LockOSThread()
	pOleInit.Call(0) // for dragging
	if err := loadWebView(dataDir); err != nil {
		log.Printf("WebView2 loader: %v", err)
		os.Exit(exitNoWebView)
	}
	if v, err := webviewloader.GetInstalledVersion(); err != nil || v == "" {
		log.Printf("WebView2 is not available: %v", err)
		os.Exit(exitNoWebView)
	}
	w := &browserWindow{chrome: edge.NewChromium(), color: baseLight, theme: theme.Open(dataDir).Choice(), folder: make(chan string, 1)}
	w.chrome.DataPath = filepath.Join(dataDir, "window")
	w.chrome.MessageCallback = w.serve
	if err := w.create(); err != nil {
		log.Fatalf("window: %v", err)
	}
	w.load(url)
	runMessageLoop()
	os.Exit(0)
}

// serve does what the page asks for.
func (w *browserWindow) serve(message string) {
	if list, ok := strings.CutPrefix(message, "drag\n"); ok {
		w.drag = strings.Split(list, "\n")
		pPostMessage.Call(w.hwnd, wmDrag, 0, 0) // the web view stands still until this function returns
		return
	}
	if choice, ok := strings.CutPrefix(message, "theme\n"); ok {
		if theme.Valid(choice) {
			w.theme = choice
			w.paint()
		}
		return
	}
	current, ok := strings.CutPrefix(message, "choose\n")
	if !ok {
		openForPage(message)
		return
	}
	go func() { // the web view stands still until this function returns
		path, err := chooseFolder(w.hwnd, current)
		if err != nil {
			log.Printf("choose folder: %v", err)
		}
		if path != "" {
			w.folder <- path
			pPostMessage.Call(w.hwnd, wmFolder, 0, 0)
		}
	}()
}

// paint gives the title bar and the background the colours of the theme.
func (w *browserWindow) paint() {
	w.color = applyTheme(w.hwnd, w.theme)
	pInvalidate.Call(w.hwnd, 0, 1)
}

// passFolder tells the page which folder the user has chosen.
func (w *browserWindow) passFolder() {
	path, err := json.Marshal(<-w.folder)
	if err != nil {
		log.Print(err)
		return
	}
	w.chrome.Eval(`dispatchEvent(new CustomEvent("folder", { detail: ` + string(path) + ` }))`)
}

// dragOut lets the user drop the files on another program, and tells the page when
// that is over.
func (w *browserWindow) dragOut() {
	paths := w.drag
	w.drag = nil
	if err := dragFiles(w.hwnd, paths); err != nil {
		log.Print(err)
	}
	w.chrome.Eval(`dispatchEvent(new Event("dragdone"))`)
}

// openForPage does what the page asks for. Windows keeps windows opened by a
// background process behind the active one, so folders and photos are opened from
// here, not from the receiving process.
func openForPage(message string) {
	action, target, _ := strings.Cut(message, "\n")
	AllowForeground()
	var err error
	switch {
	case action == "open" && mayOpen(target):
		err = new(Shell).Open(target)
	case action == "reveal" && mayReveal(target):
		err = new(Shell).Reveal(target)
	default:
		err = fmt.Errorf("the page may not %s %q", action, target)
	}
	if err != nil {
		log.Print(err)
	}
}

// create opens the window in the middle of the screen.
func (w *browserWindow) create() error {
	instance, _, _ := pGetModule.Call(0)
	const defaultSize, arrow = 0x40, 32512
	icon, _, _ := pLoadImage.Call(instance, iconResource, imageIcon, 0, 0, defaultSize)
	small, _, _ := pLoadImage.Call(instance, iconResource, imageIcon, 16, 16, 0)
	cursor, _, _ := pLoadCursor.Call(0, arrow)
	class := utf16(windowClass)
	wc := wndClass{proc: syscall.NewCallback(w.handle), instance: instance, className: class, icon: icon, iconSm: small, cursor: cursor}
	wc.size = uint32(unsafe.Sizeof(wc))
	if r, _, err := pRegisterClass.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return err
	}

	dpi, _, _ := pGetSystemDpi.Call()
	if dpi == 0 {
		dpi = normalDPI
	}
	var area rect
	const getWorkArea = 0x30
	pWorkArea.Call(getWorkArea, 0, uintptr(unsafe.Pointer(&area)), 0)
	width := min(int32(windowWidth*dpi/normalDPI), area.right-area.left)
	height := min(int32(windowHeight*dpi/normalDPI), area.bottom-area.top)
	x, y := area.left+(area.right-area.left-width)/2, area.top+(area.bottom-area.top-height)/2
	const overlappedWindow, clipChildren, show = 0xCF0000, 0x02000000, 5
	hwnd, _, err := pCreateWindow.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(utf16(appName))),
		overlappedWindow|clipChildren, uintptr(x), uintptr(y), uintptr(width), uintptr(height), 0, 0, instance, 0)
	if hwnd == 0 {
		return err
	}
	w.hwnd = hwnd
	w.color = applyTheme(hwnd, w.theme)
	pShowWindow.Call(hwnd, show)
	pUpdateWindow.Call(hwnd)
	pSetForeground.Call(hwnd)
	return nil
}

// load starts the web view and opens the page in it.
func (w *browserWindow) load(url string) {
	watchdog := time.AfterFunc(webViewTimeout, func() {
		log.Print("WebView2 did not start in time")
		os.Exit(exitNoWebView)
	})
	if !w.chrome.Embed(w.hwnd) {
		os.Exit(exitNoWebView)
	}
	if set, err := w.chrome.GetSettings(); err == nil {
		_ = set.PutAreDefaultContextMenusEnabled(false)
		_ = set.PutAreDevToolsEnabled(false)
		_ = set.PutIsStatusBarEnabled(false)
		_ = set.PutIsZoomControlEnabled(false)
	}
	_ = w.chrome.Hide() // a blank white page would flash in dark mode
	w.chrome.NavigationCompletedCallback = func(*edge.ICoreWebView2, *edge.ICoreWebView2NavigationCompletedEventArgs) {
		watchdog.Stop()
		_ = w.chrome.Show()
		w.chrome.Focus()
	}
	w.chrome.Resize()
	w.chrome.Navigate(url)
}

// handle is the window procedure.
func (w *browserWindow) handle(hwnd, msg, wParam uintptr, lParam unsafe.Pointer) uintptr {
	switch msg {
	case wmSize:
		w.chrome.Resize()
	case wmMove:
		_ = w.chrome.NotifyParentWindowPositionChanged()
	case wmFolder:
		w.passFolder()
		return 0
	case wmDrag:
		w.dragOut()
		return 0
	case wmSetFocus:
		w.chrome.Focus()
		return 0
	case wmErase: // what shows until the page is ready
		var r rect
		pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
		b, _, _ := pSolidBrush.Call(w.color)
		pFillRect.Call(wParam, uintptr(unsafe.Pointer(&r)), b)
		pDeleteObject.Call(b)
		return 1
	case wmSettingChange:
		w.paint()
	case wmMinMax:
		dpi, _, _ := pGetWindowDpi.Call(hwnd)
		if dpi == 0 {
			dpi = normalDPI
		}
		info := (*[5]point)(lParam) // MINMAXINFO; the fourth point is the smallest size
		info[3] = point{int32(minWidth * dpi / normalDPI), int32(minHeight * dpi / normalDPI)}
		return 0
	case wmDpiChanged: // moved to a display with another scale
		r := (*rect)(lParam)
		const noZOrder, noActivate = 4, 0x10
		pSetWindowPos.Call(hwnd, 0, uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left),
			uintptr(r.bottom-r.top), noZOrder|noActivate)
		return 0
	case wmDestroy:
		os.Exit(0)
	}
	r, _, _ := pDefWindowProc.Call(hwnd, msg, wParam, uintptr(lParam))
	return r
}

func runMessageLoop() {
	var m message
	for {
		if r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
			return
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}
