//go:build windows

package platform

import (
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32          = syscall.NewLazyDLL("user32.dll")
	procFindWindowW = user32.NewProc("FindWindowW")
	// 64 位用 Get/SetWindowLongPtrW；32 位系统实际是 Get/SetWindowLongW，
	// 但桌面端基本都是 64 位，这里按 64 位处理。
	procGetWindowLongPtrW = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW = user32.NewProc("SetWindowLongPtrW")
	procGetWindowRect     = user32.NewProc("GetWindowRect")
	procSetWindowPos      = user32.NewProc("SetWindowPos")
	procGetDpiForWindow   = user32.NewProc("GetDpiForWindow")
	procGetCursorPos      = user32.NewProc("GetCursorPos")
	procGetAsyncKeyState  = user32.NewProc("GetAsyncKeyState")
	procClientToScreen    = user32.NewProc("ClientToScreen")
)

const dpiBase = 96.0 // Windows 标准 DPI 基准

const (
	wsExTransparent = 0x00000020 // WS_EX_TRANSPARENT：鼠标事件穿透到下层窗口
	wsExLayered     = 0x00080000 // WS_EX_LAYERED：分层窗口（透明窗口通常需要）

	vkLButton = 0x01 // 鼠标左键虚拟键码

	swpNoSize     = 0x0001
	swpNoMove     = 0x0002
	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010 // 移动时不抢焦点
	swpShowWindow = 0x0040
)

// Rect 是窗口客户区坐标下的矩形（前端上报宠物包围盒用）。
type Rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

// point 是屏幕/客户区坐标点。
type point struct {
	X int32
	Y int32
}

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

// MainWindowHandle 返回主窗口 HWND（供外部开启命中测试用）。
func MainWindowHandle() uintptr {
	return findWindowByTitle("PetVocab")
}

// GetDPIScale 返回窗口的 DPI 缩放系数（96=1.0, 144=1.5, 192=2.0 ...）。
func GetDPIScale(hwnd uintptr) float64 {
	if hwnd == 0 {
		return 1
	}
	dpi, _, _ := procGetDpiForWindow.Call(hwnd)
	if dpi == 0 {
		return 1
	}
	return float64(dpi) / dpiBase
}

// ==================== 整窗穿透（干净透明，不动渲染） ====================
// 说明：Wails 无边框透明窗口用的是「无重定向位图 + DirectComposition」合成，
// 不是普通分层窗口。历史上我们试过“子类化 WNDPROC + WM_NCHITTEST + SWP_FRAMECHANGED”
// 做像素级命中测试，结果会破坏 DirectComposition 合成表面 → 客户区变纯黑。
// 因此这里改为：窗口始终保持 LAYERED|TRANSPARENT（已验证干净透明），
// 宠物点击/拖动改由「全局光标轮询」识别（见下方），完全不碰窗口渲染。

// SetClickThrough 设置「当前进程主窗口」是否整窗鼠标穿透。
// enabled=true  → 整窗穿透（闲置态，透明区不挡鼠标）
// enabled=false → 恢复正常，窗口可接收点击（弹测验卡/设置面板时必须关掉）
func SetClickThrough(enabled bool) {
	SetClickThroughByTitle("PetVocab", enabled)
}

// SetClickThroughByTitle 按标题找窗口再设置穿透。
func SetClickThroughByTitle(title string, enabled bool) {
	hwnd := findWindowByTitle(title)
	if hwnd == 0 {
		return
	}
	idx := gwlExStylePtr()
	exStyle, _, _ := procGetWindowLongPtrW.Call(hwnd, idx)
	if enabled {
		procSetWindowLongPtrW.Call(hwnd, idx, exStyle|(wsExLayered|wsExTransparent))
	} else {
		procSetWindowLongPtrW.Call(hwnd, idx, exStyle&^uintptr(wsExTransparent))
	}
}

// ==================== 宠物点击/拖动：全局光标轮询 ====================
// 不子类化、不命中测试、不改窗口样式，因此不会破坏透明渲染。
// 每 ~15ms 读一次全局光标位置 + 左键状态，判断鼠标是否落在宠物矩形内，
// 据此识别「点一下（摸头）」和「按住拖动」，拖动用 SetWindowPos 移动窗口。

var (
	hitMu        sync.Mutex
	hitMode      bool // 是否处于“闲置可交互宠物”模式（弹卡/设置时为 false）
	petRect      Rect
	petRectValid bool
	clickCb      func()

	pollMu      sync.Mutex
	pollRunning bool
	pollStop    chan struct{}
)

// EnableHitTest 开启“宠物可点可拖”模式（闲置态）。
// 实现上：确保整窗穿透开启（干净透明），并启动全局光标轮询来识别点击/拖动。
// onClick 是摸头回调；onDrag 预留（当前拖动由轮询里的 SetWindowPos 完成）。
func EnableHitTest(hwnd uintptr, onClick func(), onDrag func()) {
	hitMu.Lock()
	clickCb = onClick
	hitMu.Unlock()

	// 闲置态需要整窗穿透：透明区不挡鼠标，渲染也干净
	SetClickThroughByTitle("PetVocab", true)

	hitMu.Lock()
	hitMode = true
	hitMu.Unlock()

	startPoll(hwnd)
}

// DisableHitTest 关闭“宠物可点可拖”模式（弹卡/设置时调用）。
func DisableHitTest() {
	hitMu.Lock()
	hitMode = false
	petRectValid = false
	hitMu.Unlock()
	stopPoll()
}

// UpdatePetRect 前端实时上报宠物在窗口客户区的位置矩形（物理像素，已乘 DPI）。
func UpdatePetRect(r Rect) {
	hitMu.Lock()
	petRect = r
	petRectValid = true
	hitMu.Unlock()
}

func startPoll(hwnd uintptr) {
	pollMu.Lock()
	if pollRunning {
		pollMu.Unlock()
		return
	}
	pollRunning = true
	pollStop = make(chan struct{})
	stopCh := pollStop
	pollMu.Unlock()

	go pollLoop(hwnd, stopCh)
}

func stopPoll() {
	pollMu.Lock()
	ch := pollStop
	pollRunning = false
	pollMu.Unlock()
	if ch != nil {
		close(ch)
	}
}

func pollLoop(hwnd uintptr, stop <-chan struct{}) {
	ticker := time.NewTicker(15 * time.Millisecond)
	defer ticker.Stop()

	var (
		pressInside bool
		moved       bool
		dragging    bool
		downScreenX int32
		downScreenY int32
		downWinX    int32
		downWinY    int32
	)

	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			hitMu.Lock()
			active := hitMode
			valid := petRectValid
			pr := petRect
			hitMu.Unlock()

			if !active || hwnd == 0 {
				pressInside, moved, dragging = false, false, false
				continue
			}

			// 全局光标位置
			var cp point
			procGetCursorPos.Call(uintptr(unsafe.Pointer(&cp)))

			// 左键是否按下（GetAsyncKeyState 高位=当前按下）
			ks, _, _ := procGetAsyncKeyState.Call(vkLButton)
			down := (ks & 0x8000) != 0

			// 客户区(0,0) 的屏幕坐标 → 宠物屏幕矩形
			var origin point
			procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&origin)))
			inside := false
			if valid {
				const pad int32 = 6
				inside = cp.X >= origin.X+pr.Left-pad && cp.X <= origin.X+pr.Right+pad &&
					cp.Y >= origin.Y+pr.Top-pad && cp.Y <= origin.Y+pr.Bottom+pad
			}

			if down {
				if !pressInside && inside {
					// 按下沿：落在宠物上
					pressInside = true
					moved = false
					dragging = false
					downScreenX, downScreenY = cp.X, cp.Y
					var wr Rect
					procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
					downWinX, downWinY = wr.Left, wr.Top
				} else if pressInside {
					dx := cp.X - downScreenX
					dy := cp.Y - downScreenY
					if !moved && (abs32(dx) > 3 || abs32(dy) > 3) {
						moved = true
						dragging = true
					}
					if dragging {
						procSetWindowPos.Call(hwnd, 0,
							uintptr(downWinX+dx), uintptr(downWinY+dy),
							0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
					}
				}
			} else if pressInside {
				// 松开沿
				if !moved {
					hitMu.Lock()
					cb := clickCb
					hitMu.Unlock()
					if cb != nil {
						cb()
					}
				}
				pressInside = false
				moved = false
				dragging = false
			}
		}
	}
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}
