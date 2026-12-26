//go:build windows

package platform

import (
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

var (
	user32                       = syscall.NewLazyDLL("user32.dll")
	procFindWindowW              = user32.NewProc("FindWindowW")
	procGetWindowLongPtrW        = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW        = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW          = user32.NewProc("CallWindowProcW")
	procDefWindowProcW           = user32.NewProc("DefWindowProcW")
	procGetWindowRect            = user32.NewProc("GetWindowRect")
	procGetDpiForWindow          = user32.NewProc("GetDpiForWindow")
	procLoadCursorW              = user32.NewProc("LoadCursorW")
	procSetCursor                = user32.NewProc("SetCursor")
	procGetCursorPos             = user32.NewProc("GetCursorPos")
	procClientToScreen           = user32.NewProc("ClientToScreen")
	procGetAsyncKeyState         = user32.NewProc("GetAsyncKeyState")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	procAttachThreadInput        = user32.NewProc("AttachThreadInput")
	procBringWindowToTop         = user32.NewProc("BringWindowToTop")
	procGetCurrentThreadID       = kernel32.NewProc("GetCurrentThreadId")
	procSetWindowPos             = user32.NewProc("SetWindowPos")
	procMonitorFromWindow        = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW          = user32.NewProc("GetMonitorInfoW")
	procShowWindow               = user32.NewProc("ShowWindow")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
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
	wmClose         = 0x0010

	htCaption = 2
	idcHand   = 32649
	vkLButton = 0x01

	swpNoSize     = 0x0001
	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010
	hwndTopmost   = ^uintptr(0)

	monitorDefaultToNearest = 0x00000002
	swRestore               = 9
	swShow                  = 5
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
	h = findWindowByTitle("wordling")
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
	forceForegroundWindow(hwnd)
	return true
}

// CloseWindowByTitle 向指定标题的顶层窗口投递 WM_CLOSE，让它按正常流程退出。
func CloseWindowByTitle(title string) bool {
	hwnd := findWindowByTitle(title)
	if hwnd == 0 {
		return false
	}
	ok, _, _ := procPostMessageW.Call(hwnd, wmClose, 0, 0)
	return ok != 0
}

// ActivateWindow 显示并激活指定窗口，让刚弹出的输入框能直接接收键盘输入。
// 通过窗口消息在桌宠所在的 UI 线程上调用 SetForegroundWindow，并临时附加
// 前台窗口的输入线程，避免 Windows 的前台锁定把焦点留在浏览器里。
func ActivateWindow(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	ensurePetSubclass(hwnd)
	procSendMessageW.Call(hwnd, wmActivateWindow, 0, 0)
}

func handleActivationWindowMessage(hwnd uintptr, msg uint32) (uintptr, bool) {
	if msg != wmActivateWindow {
		return 0, false
	}
	if hwnd == 0 {
		return 0, true
	}
	procShowWindow.Call(hwnd, swShow)
	forceForegroundWindow(hwnd)
	return 1, true
}

// forceForegroundWindow 在 Windows 前台锁定下尽量把窗口切到前台。
// AttachThreadInput 要让当前线程和前景窗口线程共享输入状态；调用结束后立即解除。
func forceForegroundWindow(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	foreground, _, _ := procGetForegroundWindow.Call()
	if foreground == hwnd {
		procSetForegroundWindow.Call(hwnd)
		return
	}
	var foregroundThread uintptr
	if foreground != 0 {
		foregroundThread, _, _ = procGetWindowThreadProcessID.Call(foreground, 0)
	}
	currentThread, _, _ := procGetCurrentThreadID.Call()
	attached := false
	if foregroundThread != 0 && foregroundThread != currentThread {
		ok, _, _ := procAttachThreadInput.Call(currentThread, foregroundThread, 1)
		attached = ok != 0
	}
	procBringWindowToTop.Call(hwnd)
	procSetForegroundWindow.Call(hwnd)
	if attached {
		procAttachThreadInput.Call(currentThread, foregroundThread, 0)
	}
}
