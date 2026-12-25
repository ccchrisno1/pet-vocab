//go:build windows

package platform

import (
	"sync"
	"syscall"
	"unsafe"
)

var (
	procCreatePopupMenu = user32.NewProc("CreatePopupMenu")
	procAppendMenuW     = user32.NewProc("AppendMenuW")
	procTrackPopupMenu  = user32.NewProc("TrackPopupMenu")
	procDestroyMenu     = user32.NewProc("DestroyMenu")
	procPostMessageW    = user32.NewProc("PostMessageW")
	procSendMessageW    = user32.NewProc("SendMessageW")
)

const (
	mfString         = 0x00000000
	tpmRightButton   = 0x0002
	tpmReturnCmd     = 0x0100
	wmNull           = 0x0000
	wmPetContextMenu = 0x8001
	mfGrayed         = 0x00000001
	mfChecked        = 0x00000008
	mfSeparator      = 0x00000800
)

var (
	menuStateMu            sync.Mutex
	menuDoNotDisturbActive bool
	menuGameDetected       bool
)

// SetDoNotDisturbMenuState 更新原生菜单里的勿扰模式和自动勿扰提示。
func SetDoNotDisturbMenuState(active, gameDetected bool) {
	menuStateMu.Lock()
	menuDoNotDisturbActive = active
	menuGameDetected = gameDetected
	menuStateMu.Unlock()
}

// ShowPetContextMenu 在鼠标位置弹出桌宠原生右键菜单，返回选中的命令 id，取消返回 0。
// TrackPopupMenu 必须在窗口所属 UI 线程上运行，因此通过 SendMessage 让窗口过程执行并等待结果。
func ShowPetContextMenu(hwnd uintptr) int {
	if hwnd == 0 {
		return 0
	}
	cmd, _, _ := procSendMessageW.Call(hwnd, wmPetContextMenu, 0, 0)
	return int(cmd)
}

// showPetContextMenuOnUIThread 只能在窗口过程（UI 线程）里调用。
func showPetContextMenuOnUIThread(hwnd uintptr) int {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return 0
	}
	defer procDestroyMenu.Call(menu)

	menuStateMu.Lock()
	doNotDisturbActive, gameDetected := menuDoNotDisturbActive, menuGameDetected
	menuStateMu.Unlock()

	doNotDisturbLabel := "勿扰模式"
	doNotDisturbFlags := uintptr(mfString)
	if doNotDisturbActive {
		doNotDisturbFlags |= mfChecked
	}
	if gameDetected {
		doNotDisturbLabel = "勿扰模式（检测到游戏）"
		doNotDisturbFlags |= mfGrayed
	}
	type menuItem struct {
		id    uintptr
		text  string
		flags uintptr
	}
	startFlags := uintptr(mfString)
	if doNotDisturbActive {
		startFlags |= mfGrayed
	}
	labels := []menuItem{
		{PetMenuStartReview, "开始复习", startFlags},
		{PetMenuToggleDoNotDisturb, doNotDisturbLabel, doNotDisturbFlags},
		{0, "", mfSeparator},
		{PetMenuSettings, "设置", mfString},
		{PetMenuExit, "退出", mfString},
	}
	for _, item := range labels {
		if item.flags&mfSeparator != 0 {
			procAppendMenuW.Call(menu, mfSeparator, 0, 0)
			continue
		}
		label, err := syscall.UTF16PtrFromString(item.text)
		if err != nil {
			return 0
		}
		procAppendMenuW.Call(menu, item.flags, item.id, uintptr(unsafe.Pointer(label)))
	}

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(
		menu,
		uintptr(tpmRightButton|tpmReturnCmd),
		uintptr(pt.X), uintptr(pt.Y),
		0, hwnd, 0)
	// TrackPopupMenu 之后投递一个无害消息，避免菜单残留。
	procPostMessageW.Call(hwnd, wmNull, 0, 0)
	return int(cmd)
}
