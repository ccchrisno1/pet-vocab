//go:build windows

package platform

import (
	"fmt"
	"sync"
	"syscall"
	"unsafe"
)

const (
	wsExAppWindow  = 0x00040000
	wsExToolWindow = 0x00000080

	trayIconID          = 1
	wmTrayCallback      = wmPetContextMenu + 1
	wmTrayRButtonUp     = 0x0205
	wmTrayLButtonDblClk = 0x0203

	nimAdd     = 0x00000000
	nimDelete  = 0x00000002
	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
)

var (
	shell32                    = syscall.NewLazyDLL("shell32.dll")
	procShellNotifyIconW       = shell32.NewProc("Shell_NotifyIconW")
	procLoadIconW              = user32.NewProc("LoadIconW")
	procGetModuleHandleW       = kernel32.NewProc("GetModuleHandleW")
	procRegisterWindowMessageW = user32.NewProc("RegisterWindowMessageW")
	taskbarCreatedMessage      uint32
	petMenuHandler             func(int)
	trayMu                     sync.Mutex
	trayHwnd                   uintptr
	trayIconHandle             uintptr
	trayAdded                  bool
)

// notifyIconDataW 对应 NOTIFYICONDATAW（Vista 及以上版本，64 位下 976 字节）。
type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

// HideWindowFromTaskbar 让桌宠窗口只出现在通知区域，不出现在底部任务栏（也不会出现在 Alt+Tab）。
func HideWindowFromTaskbar(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	ex, _, _ := procGetWindowLongPtrW.Call(hwnd, uintPtrFromInt32(gwlExStyle))
	ex &^= uintptr(wsExAppWindow)
	ex |= uintptr(wsExToolWindow)
	procSetWindowLongPtrW.Call(hwnd, uintPtrFromInt32(gwlExStyle), ex)
}

func loadTrayIcon() uintptr {
	// Wails 默认把 build/windows/icon.ico 编进 exe 的资源 ID 3。
	instance, _, _ := procGetModuleHandleW.Call(0)
	icon, _, _ := procLoadIconW.Call(instance, 3)
	if icon == 0 {
		// 读取不到应用图标时退回系统默认图标（IDI_APPLICATION）。
		icon, _, _ = procLoadIconW.Call(0, 32512)
	}
	return icon
}

func fillTrayIconData(nid *notifyIconDataW, hwnd uintptr, icon uintptr) {
	nid.cbSize = uint32(unsafe.Sizeof(*nid))
	nid.hWnd = hwnd
	nid.uID = trayIconID
	nid.uFlags = nifMessage | nifIcon | nifTip
	nid.uCallbackMessage = wmTrayCallback
	nid.hIcon = icon
	if tip, err := syscall.UTF16FromString("wordling - 桌宠单词抽查"); err == nil {
		copy(nid.szTip[:], tip)
	}
}

// AddTrayIcon 在通知区域添加桌宠图标，并把点击事件交给桌宠窗口过程处理。
func AddTrayIcon(hwnd uintptr) error {
	if hwnd == 0 {
		return fmt.Errorf("无效的窗口句柄")
	}
	trayMu.Lock()
	defer trayMu.Unlock()
	if trayAdded {
		return nil
	}

	if trayIconHandle == 0 {
		trayIconHandle = loadTrayIcon()
	}
	trayHwnd = hwnd
	var nid notifyIconDataW
	fillTrayIconData(&nid, hwnd, trayIconHandle)
	ok, _, _ := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	if ok == 0 {
		return fmt.Errorf("Shell_NotifyIconW 添加托盘图标失败")
	}
	trayAdded = true

	if taskbarCreatedMessage == 0 {
		name, _ := syscall.UTF16PtrFromString("TaskbarCreated")
		r, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(name)))
		taskbarCreatedMessage = uint32(r)
	}
	return nil
}

// RemoveTrayIcon 退出桌宠进程前移除托盘图标。
func RemoveTrayIcon() {
	trayMu.Lock()
	defer trayMu.Unlock()
	if !trayAdded {
		return
	}
	var nid notifyIconDataW
	fillTrayIconData(&nid, trayHwnd, trayIconHandle)
	procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	trayAdded = false
}

// SetPetMenuHandler 注册桌宠菜单命令的处理函数（用于处理托盘菜单点击）。
func SetPetMenuHandler(handler func(int)) {
	trayMu.Lock()
	petMenuHandler = handler
	trayMu.Unlock()
}

func dispatchPetMenuCommand(cmd int) {
	if cmd == 0 {
		return
	}
	trayMu.Lock()
	handler := petMenuHandler
	trayMu.Unlock()
	if handler != nil {
		// 窗口过程运行在 UI 线程上；放到 goroutine 里执行，避免 Wails runtime 调用重入主线程。
		go handler(cmd)
	}
}

// handleTrayWindowMessage 在桌宠窗口过程里处理托盘图标消息。
// 返回 handled=true 时调用方应直接返回 ret。
func handleTrayWindowMessage(hwnd uintptr, msg uint32, lparam uintptr) (ret uintptr, handled bool) {
	trayMu.Lock()
	createdMsg := taskbarCreatedMessage
	trayMu.Unlock()
	if createdMsg != 0 && msg == createdMsg {
		// Explorer 重启后托盘图标会丢失，需要重新注册。
		trayMu.Lock()
		trayAdded = false
		trayMu.Unlock()
		if err := AddTrayIcon(hwnd); err != nil {
			logWarnf("重新添加托盘图标失败: %v", err)
		}
		return 0, true
	}
	if msg != wmTrayCallback {
		return 0, false
	}

	switch uint32(lparam & 0xFFFF) {
	case wmTrayRButtonUp:
		dispatchPetMenuCommand(showPetContextMenuOnUIThread(hwnd))
	case wmTrayLButtonDblClk:
		dispatchPetMenuCommand(PetMenuSettings)
	}
	return 0, true
}
