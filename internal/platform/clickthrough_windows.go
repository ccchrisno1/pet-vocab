//go:build windows

package platform

import (
	"syscall"
	"unsafe"
)

var (
	user32          = syscall.NewLazyDLL("user32.dll")
	procFindWindowW = user32.NewProc("FindWindowW")
	// 64 位用 Get/SetWindowLongPtrW；32 位系统实际是 Get/SetWindowLongW，
	// 但桌面端基本都是 64 位，这里按 64 位处理。
	procGetWindowLongPtrW = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW = user32.NewProc("SetWindowLongPtrW")
)

const (
	wsExTransparent = 0x00000020 // WS_EX_TRANSPARENT：鼠标事件穿透到下层窗口
	wsExLayered     = 0x00080000 // WS_EX_LAYERED：分层窗口（透明窗口通常需要）
)

// gwlExStylePtr 返回 GWL_EXSTYLE 索引（-20）的 uintptr 形态。
// 注意：不能直接写 uintptr(-20)，因为「负的无类型常量转 uintptr」会在编译期报
// “constant -20 overflows uintptr”。先用 int32 变量承载，再转 uintptr 即可绕过。
func gwlExStylePtr() uintptr {
	n := int32(-20) // 变量，非编译期常量
	return uintptr(n)
}

// findWindowByTitle 按窗口标题查找 HWND（Wails 窗口标题即 wails.json / options.Title）。
func findWindowByTitle(title string) uintptr {
	t, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return 0
	}
	h, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(t)))
	return h
}

// SetClickThrough 设置「当前进程主窗口」是否鼠标穿透。
// enabled=true  → 整个窗口的鼠标事件全部穿透到下层（宠物变纯装饰，点不到）
// enabled=false → 恢复正常，窗口可接收点击（弹测验卡/设置面板时必须关掉）
func SetClickThrough(enabled bool) {
	SetClickThroughByTitle("PetVocab", enabled)
}

// SetClickThroughByTitle 按标题找窗口再设置穿透，便于标题不一致时手动指定。
func SetClickThroughByTitle(title string, enabled bool) {
	hwnd := findWindowByTitle(title)
	if hwnd == 0 {
		return
	}
	idx := gwlExStylePtr()
	exStyle, _, _ := procGetWindowLongPtrW.Call(hwnd, idx)
	if enabled {
		// 叠加 LAYERED + TRANSPARENT
		procSetWindowLongPtrW.Call(hwnd, idx, exStyle|(wsExLayered|wsExTransparent))
	} else {
		// 去掉 TRANSPARENT（保留 LAYERED，透明渲染还需要它）
		procSetWindowLongPtrW.Call(hwnd, idx, exStyle&^uintptr(wsExTransparent))
	}
}
