//go:build !windows

package platform

// 全局快捷键目前仅支持 Windows；其他平台为空实现。
func SetGlobalHotkeyHandler(handler func(int)) {}

func ReplaceGlobalHotkeys(hwnd uintptr, bindings []HotkeyBinding) map[int]string {
	return map[int]string{}
}
