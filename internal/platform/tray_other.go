//go:build !windows

package platform

// Windows 托盘与任务栏控制在其他平台上为空实现。

func HideWindowFromTaskbar(hwnd uintptr) {}

func AddTrayIcon(hwnd uintptr) error { return nil }

func RemoveTrayIcon() {}

func SetPetMenuHandler(handler func(int)) {}

func SetDoNotDisturbMenuState(active, gameDetected bool) {}
