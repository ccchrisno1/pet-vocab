//go:build !windows

package platform

// Rect 是窗口客户区坐标下的矩形（各平台通用结构，非 Windows 上仅占位）。
type Rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

// SetClickThrough 在非 Windows 平台为空实现（占位）。
// 点击穿透依赖各平台原生 API，macOS/Linux 需要另行实现。
func SetClickThrough(enabled bool) {}

// SetClickThroughByTitle 同上，非 Windows 空实现。
func SetClickThroughByTitle(title string, enabled bool) {}

// EnableHitTest 非 Windows 空实现（区域命中测试目前仅 Windows 支持）。
func EnableHitTest(hwnd uintptr, onClick func(), onDrag func()) {}

// DisableHitTest 非 Windows 空实现。
func DisableHitTest() {}

// UpdatePetRect 非 Windows 空实现。
func UpdatePetRect(r Rect) {}

// MainWindowHandle 非 Windows 空实现。
func MainWindowHandle() uintptr { return 0 }

// GetDPIScale 非 Windows 返回 1.0（不做缩放）。
func GetDPIScale(hwnd uintptr) float64 { return 1 }
