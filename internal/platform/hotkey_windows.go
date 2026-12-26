//go:build windows

package platform

import (
	"errors"
	"fmt"
	"sync"
	"syscall"
	"time"
)

const (
	wmHotkey             = 0x0312
	wmHotkeyUpdate       = 0x8002
	modNoRepeat          = 0x4000
	hotkeyRegisterFailed = syscall.Errno(1409)
)

var (
	procRegisterHotKey   = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey = user32.NewProc("UnregisterHotKey")

	hotkeyMu            sync.Mutex
	pendingHotkeys      []HotkeyBinding
	pendingHotkeyDone   chan map[int]string
	appliedHotkeyHwnd   uintptr
	appliedHotkeyIDs    []int
	appliedActivations  map[int]bool
	globalHotkeyHandler func(int)
)

// SetGlobalHotkeyHandler 注册全局快捷键触发时的回调（由窗口过程所在 UI 线程派发到 goroutine）。
func SetGlobalHotkeyHandler(handler func(int)) {
	hotkeyMu.Lock()
	globalHotkeyHandler = handler
	hotkeyMu.Unlock()
}

// ReplaceGlobalHotkeys 用新的快捷键列表替换当前注册。
// RegisterHotKey 必须在窗口所在线程调用，因此这里通过窗口消息让窗口过程在 UI 线程执行注册；
// 返回值是注册失败的快捷键 ID 到错误说明的映射。
func ReplaceGlobalHotkeys(hwnd uintptr, bindings []HotkeyBinding) map[int]string {
	if hwnd == 0 {
		return map[int]string{}
	}
	ensurePetSubclass(hwnd)

	done := make(chan map[int]string, 1)
	hotkeyMu.Lock()
	pendingHotkeys = append([]HotkeyBinding(nil), bindings...)
	pendingHotkeyDone = done
	hotkeyMu.Unlock()

	procSendMessageW.Call(hwnd, wmHotkeyUpdate, 0, 0)
	select {
	case failures := <-done:
		return failures
	case <-time.After(3 * time.Second):
		hotkeyMu.Lock()
		if pendingHotkeyDone == done {
			pendingHotkeys = nil
			pendingHotkeyDone = nil
		}
		hotkeyMu.Unlock()
		failures := make(map[int]string, len(bindings))
		for _, binding := range bindings {
			failures[binding.ID] = "桌宠窗口没有响应快捷键注册"
		}
		return failures
	}
}

func handleHotkeyWindowMessage(hwnd uintptr, msg uint32, wparam uintptr) (uintptr, bool) {
	switch msg {
	case wmHotkey:
		if dispatchGlobalHotkey(hwnd, int(wparam)) {
			return 0, true
		}
	case wmHotkeyUpdate:
		return applyGlobalHotkeysOnUIThread(hwnd), true
	}
	return 0, false
}

// applyGlobalHotkeysOnUIThread 只能在窗口过程（UI 线程）里调用。
func applyGlobalHotkeysOnUIThread(hwnd uintptr) uintptr {
	hotkeyMu.Lock()
	bindings := pendingHotkeys
	done := pendingHotkeyDone
	pendingHotkeys = nil
	pendingHotkeyDone = nil
	oldIDs := appliedHotkeyIDs
	oldHwnd := appliedHotkeyHwnd
	hotkeyMu.Unlock()

	if oldHwnd == 0 {
		oldHwnd = hwnd
	}
	for _, id := range oldIDs {
		procUnregisterHotKey.Call(oldHwnd, uintptr(id))
	}

	failures := make(map[int]string)
	applied := make([]int, 0, len(bindings))
	activations := make(map[int]bool)
	seenIDs := make(map[int]bool, len(bindings))
	for _, binding := range bindings {
		if binding.ID <= 0 || binding.VirtualKey == 0 {
			continue
		}
		if seenIDs[binding.ID] {
			failures[binding.ID] = "快捷键 ID 重复"
			continue
		}
		seenIDs[binding.ID] = true
		r, _, err := procRegisterHotKey.Call(
			hwnd, uintptr(binding.ID), uintptr(binding.Modifiers|modNoRepeat), uintptr(binding.VirtualKey))
		if r == 0 {
			failures[binding.ID] = hotkeyErrorMessage(err)
			continue
		}
		applied = append(applied, binding.ID)
		activations[binding.ID] = binding.Activate
	}

	hotkeyMu.Lock()
	appliedHotkeyHwnd = hwnd
	appliedHotkeyIDs = applied
	appliedActivations = activations
	hotkeyMu.Unlock()
	if done != nil {
		done <- failures
	}
	return 1
}

func hotkeyErrorMessage(err error) string {
	if errors.Is(err, hotkeyRegisterFailed) {
		return "快捷键已被其他程序占用"
	}
	if errno, ok := err.(syscall.Errno); ok && errno != 0 {
		return fmt.Sprintf("注册快捷键失败（错误码 %d）", uintptr(errno))
	}
	return "注册快捷键失败"
}

func dispatchGlobalHotkey(hwnd uintptr, id int) bool {
	hotkeyMu.Lock()
	handler := globalHotkeyHandler
	activate := appliedActivations[id]
	hotkeyMu.Unlock()
	if handler == nil {
		return false
	}
	// 热键消息到达的瞬间，本进程仍持有 Windows 的前台切换权限；
	// 先在这里激活窗口，再投递到 goroutine，避免读取剪贴板后权限失效。
	if activate && hwnd != 0 {
		procShowWindow.Call(hwnd, swShow)
		forceForegroundWindow(hwnd)
	}
	go handler(id)
	return true
}
