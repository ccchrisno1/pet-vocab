//go:build windows

package platform

import (
	"sync"
	"syscall"
	"unsafe"
)

var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	procFindWindowW         = user32.NewProc("FindWindowW")
	procGetWindowLongPtrW   = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW   = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW     = user32.NewProc("CallWindowProcW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procGetWindowRect       = user32.NewProc("GetWindowRect")
	procGetDpiForWindow     = user32.NewProc("GetDpiForWindow")
	procLoadCursorW         = user32.NewProc("LoadCursorW")
	procSetCursor           = user32.NewProc("SetCursor")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procClientToScreen      = user32.NewProc("ClientToScreen")
	procGetAsyncKeyState    = user32.NewProc("GetAsyncKeyState")
	procSetWindowPos        = user32.NewProc("SetWindowPos")
	procMonitorFromWindow   = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW     = user32.NewProc("GetMonitorInfoW")
	procShowWindow          = user32.NewProc("ShowWindow")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
)

const (
	dpiBase = 96.0

	wsExTransparent = 0x00000020
	wsExLayered     = 0x00080000
	gwlWndProc      = -4
	gwlExStyle      = -20

	wmNCHitTest     = 0x0084
	wmSetCursor     = 0x0020
	wmNCLButtonDown = 0x00A1

	htCaption = 2
	idcHand   = 32649
	vkLButton = 0x01

	swpNoSize     = 0x0001
	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010
	hwndTopmost   = ^uintptr(0)

	monitorDefaultToNearest = 0x00000002
	swRestore               = 9
)

// Rect 矩形（坐标含义看上下文：客户区 or 屏幕）。
type Rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type point struct {
	X int32
	Y int32
}

// uintPtrFromInt32 把可能为负的 int32 转成 uintptr。
func uintPtrFromInt32(v int32) uintptr { return uintptr(v) }

// MainWindowHandle 返回主窗口句柄并缓存。窗口句柄在进程生命周期内不变。
func MainWindowHandle() uintptr {
	hwndMu.Lock()
	h := cachedHwnd
	hwndMu.Unlock()
	if h != 0 {
		return h
	}
	h = findWindowByTitle("PetVocab")
	if h != 0 {
		hwndMu.Lock()
		cachedHwnd = h
		hwndMu.Unlock()
	}
	return h
}

var (
	hwndMu     sync.Mutex
	cachedHwnd uintptr
)

func findWindowByTitle(title string) uintptr {
	t, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		logWarnf("findWindowByTitle: UTF16PtrFromString 失败: %v", err)
		return 0
	}
	h, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(t)))
	return uintptr(h)
}

// GetDPIScale 返回窗口所在显示器的 DPI 缩放系数，例如 1.5。
func GetDPIScale(hwnd uintptr) float64 {
	if hwnd == 0 {
		return 1
	}
	dpi, _, _ := procGetDpiForWindow.Call(hwnd)
	if dpi == 0 {
		return 1
	}
	return float64(dpi) / dpiBase
}

// monitorInfo 对应 Win32 的 MONITORINFO 结构。
type monitorInfo struct {
	cbSize    uint32
	rcMonitor Rect
	rcWork    Rect
	dwFlags   uint32
}

// GetWindowBounds 返回窗口在屏幕上的物理像素矩形。
func GetWindowBounds(hwnd uintptr) Rect {
	if hwnd == 0 {
		return Rect{}
	}
	var wr Rect
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
	return wr
}

// MoveWindowToPosition 移动窗口但不改变尺寸、层级或焦点。
func MoveWindowToPosition(hwnd uintptr, x, y int32) {
	if hwnd == 0 {
		return
	}
	procSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
}

// moveWindowTo 移动窗口并保持置顶、不抢焦点。
func moveWindowTo(hwnd uintptr, x, y int32) {
	procSetWindowPos.Call(hwnd, hwndTopmost, uintptr(x), uintptr(y), 0, 0, swpNoSize|swpNoActivate)
}

// monitorWorkArea 返回窗口所在显示器去掉任务栏后的可用工作区（物理像素）。
func monitorWorkArea(hwnd uintptr) (Rect, bool) {
	if hwnd == 0 {
		return Rect{}, false
	}
	mon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
	if mon == 0 {
		return Rect{}, false
	}
	mi := monitorInfo{cbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	ok, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi)))
	if ok == 0 {
		return Rect{}, false
	}
	return mi.rcWork, true
}

// ActivateWindowByTitle 恢复并激活指定标题的窗口。
func ActivateWindowByTitle(title string) bool {
	hwnd := findWindowByTitle(title)
	if hwnd == 0 {
		return false
	}
	procShowWindow.Call(hwnd, swRestore)
	procSetForegroundWindow.Call(hwnd)
	return true
}
