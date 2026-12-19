//go:build windows

package platform

import "syscall"

var (
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	procOpenProcess         = kernel32.NewProc("OpenProcess")
	procWaitForSingleObject = kernel32.NewProc("WaitForSingleObject")
	procCloseHandle         = kernel32.NewProc("CloseHandle")
)

const (
	synchronize  = 0x00100000
	waitInfinite = 0xFFFFFFFF
)

// WaitForProcessExit 阻塞直到 pid 对应的进程退出。
func WaitForProcessExit(pid int) {
	if pid <= 0 {
		return
	}
	h, _, _ := procOpenProcess.Call(synchronize, 0, uintptr(uint32(pid)))
	if h == 0 {
		return
	}
	procWaitForSingleObject.Call(h, waitInfinite)
	procCloseHandle.Call(h)
}
