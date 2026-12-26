//go:build windows

package platform

import (
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestGlobalHotkeyRegistration(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	className, err := syscall.UTF16PtrFromString("STATIC")
	if err != nil {
		t.Fatal(err)
	}
	createWindow := user32.NewProc("CreateWindowExW")
	destroyWindow := user32.NewProc("DestroyWindow")
	hwnd, _, createErr := createWindow.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		0,
		0,
		0, 0, 0, 0,
		^uintptr(2), // HWND_MESSAGE：隐藏的消息窗口
		0, 0, 0,
	)
	if hwnd == 0 {
		t.Fatalf("创建测试窗口失败: %v", createErr)
	}
	defer destroyWindow.Call(hwnd)

	const testHotkeyID = 0x5799
	triggered := make(chan int, 1)
	SetGlobalHotkeyHandler(func(id int) {
		select {
		case triggered <- id:
		default:
		}
	})
	defer SetGlobalHotkeyHandler(nil)

	failures := ReplaceGlobalHotkeys(hwnd, []HotkeyBinding{{
		ID:         testHotkeyID,
		Modifiers:  HotkeyModCtrl | HotkeyModAlt | HotkeyModShift,
		VirtualKey: 0x78, // F9
	}})
	if len(failures) > 0 {
		t.Fatalf("注册测试快捷键失败: %v", failures)
	}
	defer ReplaceGlobalHotkeys(hwnd, nil)

	// 直接向窗口过程发送 WM_HOTKEY，验证快捷键消息会被派发到回调。
	// 实际键盘触发由系统在 RegisterHotKey 注册成功后投递同一消息。
	procSendMessageW.Call(hwnd, wmHotkey, uintptr(testHotkeyID), 0)
	select {
	case id := <-triggered:
		if id != testHotkeyID {
			t.Fatalf("触发的快捷键 ID = %d, want %d", id, testHotkeyID)
		}
	case <-time.After(time.Second):
		t.Fatal("WM_HOTKEY 未派发到快捷键回调")
	}
}
