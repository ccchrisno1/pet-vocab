//go:build !windows

// Package platform 在非 Windows 平台提供空实现；窗口交互功能目前仅 Windows 支持。
package platform

type Rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

func EnableHitTest(hwnd uintptr, onClick func()) {}
func InstallPetWindowHook(hwnd uintptr)          {}
func DisableHitTest()                            {}
func UpdatePetRect(r Rect)                       {}

func MainWindowHandle() uintptr                     { return 0 }
func GetDPIScale(hwnd uintptr) float64              { return 1 }
func GetWindowBounds(hwnd uintptr) Rect             { return Rect{} }
func MoveWindowToPosition(hwnd uintptr, x, y int32) {}
func ActivateWindowByTitle(title string) bool       { return false }
func ActivateWindow(hwnd uintptr)                   {}
func ShowPetContextMenu(hwnd uintptr) int           { return 0 }
func WaitForProcessExit(pid int)                    { select {} }
func DockPetToRightEdge(hwnd uintptr) bool          { return false }
func ShowPetForQuiz(hwnd uintptr) bool              { return false }
func HidePetAfterQuiz(hwnd uintptr) bool            { return false }
func SetDoNotDisturb(hwnd uintptr, enabled bool)    {}
