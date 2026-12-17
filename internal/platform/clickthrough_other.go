//go:build !windows

package platform

// SetClickThrough 在非 Windows 平台为空实现（占位）。
// 点击穿透依赖各平台原生 API，macOS/Linux 需要另行实现。
func SetClickThrough(enabled bool) {}

// SetClickThroughByTitle 同上，非 Windows 空实现。
func SetClickThroughByTitle(title string, enabled bool) {}
