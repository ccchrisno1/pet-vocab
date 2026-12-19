//go:build windows

package platform

import (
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
)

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

	labels := []struct {
		id   uintptr
		text string
	}{
		{PetMenuStartReview, "开始复习"},
		{PetMenuSettings, "设置"},
		{PetMenuExit, "退出"},
	}
	for _, item := range labels {
		label, err := syscall.UTF16PtrFromString(item.text)
		if err != nil {
			return 0
		}
		procAppendMenuW.Call(menu, mfString, item.id, uintptr(unsafe.Pointer(label)))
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
