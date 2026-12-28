// SPDX-License-Identifier: GPL-3.0-only

package desktop

import (
	"syscall"

	"golang.org/x/sys/windows"
)

// The Win32 functions this package uses. They are called directly, which is
// small and needs no C compiler. The DLLs are loaded from the system folder only,
// so a file with the same name next to the program is never picked up.
var (
	advapi32 = windows.NewLazySystemDLL("advapi32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")

	pRegDelete = advapi32.NewProc("RegDeleteKeyValueW")
	pRegGet    = advapi32.NewProc("RegGetValueW")
	pRegSet    = advapi32.NewProc("RegSetKeyValueW")

	pDwmSet = dwmapi.NewProc("DwmSetWindowAttribute")

	pSolidBrush   = gdi32.NewProc("CreateSolidBrush")
	pDeleteObject = gdi32.NewProc("DeleteObject")
	pGetDIBits    = gdi32.NewProc("GetDIBits")
	pGetObject    = gdi32.NewProc("GetObjectW")

	pGetModule    = kernel32.NewProc("GetModuleHandleW")
	pGlobalAlloc  = kernel32.NewProc("GlobalAlloc")
	pGlobalFree   = kernel32.NewProc("GlobalFree")
	pGlobalLock   = kernel32.NewProc("GlobalLock")
	pGlobalUnlock = kernel32.NewProc("GlobalUnlock")
	pSetExecution = kernel32.NewProc("SetThreadExecutionState")
	pMoveMemory   = kernel32.NewProc("RtlMoveMemory")

	pCoCreate = ole32.NewProc("CoCreateInstance")
	pCoInit   = ole32.NewProc("CoInitializeEx")
	pCoUninit = ole32.NewProc("CoUninitialize")
	pOleInit  = ole32.NewProc("OleInitialize")

	pCreateData    = shell32.NewProc("SHCreateDataObject")
	pDoDragDrop    = shell32.NewProc("SHDoDragDrop")
	pParseItem     = shell32.NewProc("SHCreateItemFromParsingName")
	pFileOperation = shell32.NewProc("SHFileOperationW")
	pShellExecute  = shell32.NewProc("ShellExecuteW")
	pNotifyIcon    = shell32.NewProc("Shell_NotifyIconW")

	pAllowForeground  = user32.NewProc("AllowSetForegroundWindow")
	pAppendMenu       = user32.NewProc("AppendMenuW")
	pCloseClipboard   = user32.NewProc("CloseClipboard")
	pCreateMenu       = user32.NewProc("CreatePopupMenu")
	pCreateWindow     = user32.NewProc("CreateWindowExW")
	pDefWindowProc    = user32.NewProc("DefWindowProcW")
	pDestroyMenu      = user32.NewProc("DestroyMenu")
	pDestroyWindow    = user32.NewProc("DestroyWindow")
	pDispatchMessage  = user32.NewProc("DispatchMessageW")
	pEmptyClipboard   = user32.NewProc("EmptyClipboard")
	pFillRect         = user32.NewProc("FillRect")
	pFindWindow       = user32.NewProc("FindWindowW")
	pGetClientRect    = user32.NewProc("GetClientRect")
	pGetCursor        = user32.NewProc("GetCursorPos")
	pGetDC            = user32.NewProc("GetDC")
	pGetSystemDpi     = user32.NewProc("GetDpiForSystem")
	pGetWindowDpi     = user32.NewProc("GetDpiForWindow")
	pGetKeyState      = user32.NewProc("GetAsyncKeyState")
	pGetForeground    = user32.NewProc("GetForegroundWindow")
	pGetMessage       = user32.NewProc("GetMessageW")
	pGetMetrics       = user32.NewProc("GetSystemMetrics")
	pInvalidate       = user32.NewProc("InvalidateRect")
	pIsIconic         = user32.NewProc("IsIconic")
	pLoadCursor       = user32.NewProc("LoadCursorW")
	pLoadImage        = user32.NewProc("LoadImageW")
	pMessageBox       = user32.NewProc("MessageBoxW")
	pOpenClipboard    = user32.NewProc("OpenClipboard")
	pPostMessage      = user32.NewProc("PostMessageW")
	pPostQuit         = user32.NewProc("PostQuitMessage")
	pRegisterClass    = user32.NewProc("RegisterClassExW")
	pRegisterFormat   = user32.NewProc("RegisterClipboardFormatW")
	pRegisterMessage  = user32.NewProc("RegisterWindowMessageW")
	pReleaseDC        = user32.NewProc("ReleaseDC")
	pSetClipboard     = user32.NewProc("SetClipboardData")
	pSetForeground    = user32.NewProc("SetForegroundWindow")
	pSetDefaultItem   = user32.NewProc("SetMenuDefaultItem")
	pSetTimer         = user32.NewProc("SetTimer")
	pSetWindowPos     = user32.NewProc("SetWindowPos")
	pShowWindow       = user32.NewProc("ShowWindow")
	pWorkArea         = user32.NewProc("SystemParametersInfoW")
	pTrackMenu        = user32.NewProc("TrackPopupMenu")
	pTranslateMessage = user32.NewProc("TranslateMessage")
	pUpdateWindow     = user32.NewProc("UpdateWindow")
)

// Window messages.
const (
	wmDestroy       = 0x0002
	wmMove          = 0x0003
	wmSize          = 0x0005
	wmSetFocus      = 0x0007
	wmClose         = 0x0010
	wmErase         = 0x0014
	wmSettingChange = 0x001A
	wmMinMax        = 0x0024
	wmTimer         = 0x0113
	wmLButtonUp     = 0x0202
	wmRButtonUp     = 0x0205
	wmDpiChanged    = 0x02E0
	wmTray          = 0x8001 // WM_APP + 1, sent by the tray icon
	wmFolder        = 0x8002 // the user has chosen a folder
	wmDrag          = 0x8003 // the user has started to drag files
)

const currentUser = 0x80000001 // HKEY_CURRENT_USER

// iconResource is the number of the icon in rsrc_windows_*.syso.
const iconResource = 1

const imageIcon = 1 // LoadImage: the image is an icon

type wndClass struct {
	size, style                        uint32
	proc                               uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menuName, className                *uint16
	iconSm                             uintptr
}

type point struct{ x, y int32 }

type message struct {
	hwnd           uintptr
	msg            uint32
	wParam, lParam uintptr
	time           uint32
	pt             point
}

type rect struct{ left, top, right, bottom int32 }

// utf16 is for constant or already checked text, which holds no NUL.
func utf16(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		p, _ = syscall.UTF16PtrFromString("?")
	}
	return p
}
