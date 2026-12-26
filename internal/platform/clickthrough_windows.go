//go:build windows

package platform

import (
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	tapMoveSlop    = 4  // 按下到松开位移小于该值算点击，否则算拖动
	interactPollMs = 16 // 交互轮询间隔（毫秒）
)

var (
	hitMu         sync.Mutex
	origProc      uintptr
	subclassed    bool
	hitTestActive bool // 闲置态命中测试开关；子类化始终保留以处理右键菜单消息
	petRect       Rect
	rectValid     bool
	clickCb       func()

	lastTransparent bool // 上一次穿透状态，避免重复 SetWindowLong
	interactStop    chan struct{}
	interactDone    chan struct{}
	interactRunning bool

	// 拖动/点击状态，只在轮询 goroutine 内读写。
	pressArmed  bool
	dragActive  bool
	pressStart  point
	dragLastCur point
)

// EnableHitTest 开启闲置态交互：宠物身上可点可拖，透明区域穿透到桌面。
func EnableHitTest(hwnd uintptr, onClick func()) {
	hitMu.Lock()
	clickCb = onClick
	hitMu.Unlock()

	if hwnd == 0 {
		hwnd = MainWindowHandle()
	}
	if hwnd == 0 {
		logWarnf("EnableHitTest: 找不到窗口")
		return
	}

	hitMu.Lock()
	hitTestActive = true
	hitMu.Unlock()

	ex, _, _ := procGetWindowLongPtrW.Call(hwnd, uintPtrFromInt32(gwlExStyle))
	ex |= uintptr(wsExLayered | wsExTransparent)
	procSetWindowLongPtrW.Call(hwnd, uintPtrFromInt32(gwlExStyle), ex)
	lastTransparent = true

	ensurePetSubclass(hwnd)

	startInteractWatcher(hwnd)
}

// ensurePetSubclass 给桌宠窗口安装一次子类化窗口过程。
// 托盘、右键菜单和全局快捷键都依赖它接收原生窗口消息。
func ensurePetSubclass(hwnd uintptr) {
	if hwnd == 0 {
		hwnd = MainWindowHandle()
	}
	if hwnd == 0 {
		logWarnf("安装桌宠窗口子类化失败: 找不到窗口")
		return
	}

	hitMu.Lock()
	defer hitMu.Unlock()
	if subclassed {
		return
	}
	cb := syscall.NewCallback(petWndProc)
	r, _, _ := procSetWindowLongPtrW.Call(hwnd, uintPtrFromInt32(gwlWndProc), cb)
	origProc = uintptr(r)
	subclassed = true
	logInfof("已子类化桌宠窗口过程，原 WNDPROC=0x%X", uintptr(r))
}

// InstallPetWindowHook 只安装窗口子类化，不启用宠物热区命中测试。
// 桌宠进程启动时提前调用，确保托盘消息和全局快捷键消息不会在子类化之前丢失。
func InstallPetWindowHook(hwnd uintptr) {
	ensurePetSubclass(hwnd)
}

// DisableHitTest 关闭闲置态交互，让整扇窗口可交互（弹测验卡时使用）。
func DisableHitTest() {
	stopInteractWatcher()

	hwnd := MainWindowHandle()
	hitMu.Lock()
	// 不恢复原 WNDPROC：保留子类化以便测验卡显示时也能弹出右键菜单。
	hitTestActive = false
	rectValid = false
	pressArmed = false
	dragActive = false
	hitMu.Unlock()

	if hwnd == 0 {
		return
	}
	ex, _, _ := procGetWindowLongPtrW.Call(hwnd, uintPtrFromInt32(gwlExStyle))
	ex &^= uintptr(wsExTransparent)
	procSetWindowLongPtrW.Call(hwnd, uintPtrFromInt32(gwlExStyle), ex)
	lastTransparent = false
}

// UpdatePetRect 接收前端上报的宠物矩形（客户区物理像素）。
func UpdatePetRect(r Rect) {
	hitMu.Lock()
	petRect = r
	rectValid = true
	hitMu.Unlock()
}

// petRectScreen 把宠物在客户区内的矩形换算成屏幕坐标。
func petRectScreen(hwnd uintptr) (Rect, bool) {
	hitMu.Lock()
	valid := rectValid
	pr := petRect
	hitMu.Unlock()
	if !valid {
		return Rect{}, false
	}
	var origin point
	procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&origin)))
	return Rect{
		Left:   pr.Left + origin.X,
		Top:    pr.Top + origin.Y,
		Right:  pr.Right + origin.X,
		Bottom: pr.Bottom + origin.Y,
	}, true
}

// inPetScreen 判断屏幕坐标是否落在宠物矩形内（含 6px 容差）。
func inPetScreen(sx, sy int32, pr Rect) bool {
	const pad int32 = 6
	return sx >= pr.Left-pad && sx <= pr.Right+pad && sy >= pr.Top-pad && sy <= pr.Bottom+pad
}

// setTransparent 切换整窗鼠标穿透；只在状态变化时调用 SetWindowLongPtr。
func setTransparent(hwnd uintptr, transparent bool) {
	if hwnd == 0 || transparent == lastTransparent {
		return
	}
	ex, _, _ := procGetWindowLongPtrW.Call(hwnd, uintPtrFromInt32(gwlExStyle))
	if transparent {
		ex |= uintptr(wsExLayered | wsExTransparent)
	} else {
		ex &^= uintptr(wsExTransparent)
	}
	procSetWindowLongPtrW.Call(hwnd, uintPtrFromInt32(gwlExStyle), ex)
	lastTransparent = transparent
}

// leftButtonDown 读取左键当前是否按下。
func leftButtonDown() bool {
	r, _, _ := procGetAsyncKeyState.Call(uintptr(vkLButton))
	return (r & 0x8000) != 0
}

// startInteractWatcher 启动轮询：透明区切换、拖动、点击摸头、边缘悬停。
func startInteractWatcher(hwnd uintptr) {
	hitMu.Lock()
	if interactRunning {
		hitMu.Unlock()
		return
	}
	interactRunning = true
	interactStop = make(chan struct{})
	stop := interactStop
	done := make(chan struct{})
	interactDone = done
	pressArmed = false
	dragActive = false
	hitMu.Unlock()

	go func() {
		defer close(done)
		ticker := time.NewTicker(interactPollMs * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				tickInteract(hwnd)
			}
		}
	}()
}

func tickInteract(hwnd uintptr) {
	var cp point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&cp)))
	prs, ok := petRectScreen(hwnd)
	over := ok && inPetScreen(cp.X, cp.Y, prs)
	down := leftButtonDown()
	snappedThisTick := false

	if down {
		if !pressArmed {
			if over {
				pressArmed = true
				dragActive = false
				pressStart = cp
				dragLastCur = cp
			}
		} else {
			if !dragActive {
				dx := cp.X - pressStart.X
				dy := cp.Y - pressStart.Y
				if abs32(dx) > tapMoveSlop || abs32(dy) > tapMoveSlop {
					dragActive = true
					clearSnapForDrag()
					setTransparent(hwnd, false)
					logf("拖动开始: 位移超阈值 %d,%d", dx, dy)
				}
			}
			if dragActive {
				wr := GetWindowBounds(hwnd)
				moveWindowTo(hwnd, wr.Left+cp.X-dragLastCur.X, wr.Top+cp.Y-dragLastCur.Y)
				dragLastCur = cp
			}
		}
	} else {
		if pressArmed {
			if dragActive {
				snapAfterDrag(hwnd)
				snappedThisTick = true
			} else {
				dx := cp.X - pressStart.X
				dy := cp.Y - pressStart.Y
				if abs32(dx) <= tapMoveSlop && abs32(dy) <= tapMoveSlop {
					hitMu.Lock()
					cb := clickCb
					hitMu.Unlock()
					if cb != nil {
						cb()
					}
				}
			}
		}
		pressArmed = false
		dragActive = false
	}

	if !snappedThisTick {
		updateSnapHover(hwnd, cp, over, dragActive)
	}
	if !dragActive {
		setTransparent(hwnd, !over)
	}
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func stopInteractWatcher() {
	hitMu.Lock()
	stop := interactStop
	done := interactDone
	interactRunning = false
	interactStop = nil
	interactDone = nil
	hitMu.Unlock()
	if stop != nil {
		close(stop)
	}
	if done != nil {
		<-done
	}
}

func petWndProc(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	if msg == wmPetContextMenu {
		return uintptr(showPetContextMenuOnUIThread(hwnd))
	}
	if ret, handled := handleActivationWindowMessage(hwnd, msg); handled {
		return ret
	}
	if ret, handled := handleHotkeyWindowMessage(hwnd, msg, wparam); handled {
		return ret
	}
	if ret, handled := handleTrayWindowMessage(hwnd, msg, lparam); handled {
		return ret
	}

	hitMu.Lock()
	active := hitTestActive
	op := origProc
	hitMu.Unlock()

	if active {
		switch msg {
		case wmNCHitTest:
			// 宠物区返回 HTCAPTION 以吞掉点击并显示小手；拖动由轮询负责。
			x := int32(int16(lparam & 0xFFFF))
			y := int32(int16((lparam >> 16) & 0xFFFF))
			prs, ok := petRectScreen(hwnd)
			if ok && inPetScreen(x, y, prs) {
				return htCaption
			}
			return uintPtrFromInt32(-1) // HTTRANSPARENT
		case wmSetCursor:
			if int32(lparam&0xFFFF) == htCaption {
				hc, _, _ := procLoadCursorW.Call(0, uintptr(idcHand))
				procSetCursor.Call(hc)
				return 1
			}
		case wmNCLButtonDown:
			if int32(wparam) == htCaption {
				return 0
			}
		}
	}

	if op != 0 {
		r, _, _ := procCallWindowProcW.Call(op, hwnd, uintptr(msg), wparam, lparam)
		return r
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wparam, lparam)
	return r
}
