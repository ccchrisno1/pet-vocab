//go:build windows

package platform

import (
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32                  = syscall.NewLazyDLL("user32.dll")
	procFindWindowW         = user32.NewProc("FindWindowW")
	procGetWindowLongPtrW   = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW   = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW     = user32.NewProc("CallWindowProcW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procGetWindowRect       = user32.NewProc("GetWindowRect")
	procGetDpiForWindow     = user32.NewProc("GetDpiForWindow")
	procLoadCursorW         = user32.NewProc("LoadCursorW")
	procSetCursor           = user32.NewProc("SetCursor")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procClientToScreen      = user32.NewProc("ClientToScreen")
	procGetAsyncKeyState    = user32.NewProc("GetAsyncKeyState")
	procSetWindowPos        = user32.NewProc("SetWindowPos")
	procMonitorFromWindow   = user32.NewProc("MonitorFromWindow")
	procGetMonitorInfoW     = user32.NewProc("GetMonitorInfoW")
	procShowWindow          = user32.NewProc("ShowWindow")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	procAppendMenuW         = user32.NewProc("AppendMenuW")
	procTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	procDestroyMenu         = user32.NewProc("DestroyMenu")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procSendMessageW        = user32.NewProc("SendMessageW")

	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	procOpenProcess         = kernel32.NewProc("OpenProcess")
	procWaitForSingleObject = kernel32.NewProc("WaitForSingleObject")
	procCloseHandle         = kernel32.NewProc("CloseHandle")
)

const dpiBase = 96.0

const (
	wsExTransparent = 0x00000020 // WS_EX_TRANSPARENT：整窗鼠标穿透（跨进程穿透的唯一可靠手段）
	wsExLayered     = 0x00080000 // WS_EX_LAYERED：分层窗口

	gwlWndProc = -4 // GWLP_WNDPROC
	gwlExStyle = -20

	wmNCHitTest = 0x0084
	wmSetCursor = 0x0020

	htCaption = 2 // 命中宠物 → 让系统按“标题栏”处理：吞掉点击(不进WebView)+显示小手

	idcHand = 32649 // IDC_HAND 小手光标

	vkLButton = 0x01 // 鼠标左键虚拟键码

	// SetWindowPos flags
	swpNoSize     = 0x0001
	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010
	hwndTopmost   = ^uintptr(0) // -1 → HWND_TOPMOST

	monitorDefaultToNearest = 0x00000002
	swRestore               = 9
	synchronize             = 0x00100000
	waitInfinite            = 0xFFFFFFFF

	// 原生右键菜单
	mfString         = 0x00000000
	tpmRightButton   = 0x0002
	tpmReturnCmd     = 0x0100
	wmNull           = 0x0000
	wmApp            = 0x8000
	wmPetContextMenu = wmApp + 1

	tapMoveSlop = 4 // 按下到松开位移小于该值才算“点击”（否则算拖动）

	interactPollMs = 16 // 交互轮询间隔（毫秒）：拖动要流畅，16ms≈60fps
)

// Rect 矩形（坐标含义看上下文：客户区 or 屏幕）。
type Rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type point struct {
	X int32
	Y int32
}

// uintPtrFromInt32 把（可能为负的）int32 安全转成 uintptr。
// 不能直接 uintptr(-20)：负的无类型常量转无符号会在编译期 overflows。
func uintPtrFromInt32(v int32) uintptr { return uintptr(v) }

func findWindowByTitle(title string) uintptr {
	t, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		logWarnf("findWindowByTitle: UTF16PtrFromString 失败: %v", err)
		return 0
	}
	h, _, _ := procFindWindowW.Call(0, uintptr(unsafe.Pointer(t)))
	logf("findWindowByTitle(%q) = 0x%X", title, uintptr(h))
	return h
}

var (
	hwndMu     sync.Mutex
	cachedHwnd uintptr
)

// MainWindowHandle 返回主窗口句柄。窗口句柄在进程生命周期内不变，
// 这里做一次缓存，避免前端每 150ms 上报宠物矩形时反复 FindWindow。
func MainWindowHandle() uintptr {
	hwndMu.Lock()
	h := cachedHwnd
	hwndMu.Unlock()
	if h != 0 {
		return h
	}
	h = findWindowByTitle("PetVocab")
	if h != 0 {
		hwndMu.Lock()
		cachedHwnd = h
		hwndMu.Unlock()
	}
	return h
}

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

// monitorInfo 对应 Win32 的 MONITORINFO 结构。
type monitorInfo struct {
	cbSize    uint32
	rcMonitor Rect
	rcWork    Rect
	dwFlags   uint32
}

// GetWindowBounds 返回窗口在屏幕上的物理像素矩形（用于保存/恢复窗口位置）。
func GetWindowBounds(hwnd uintptr) Rect {
	if hwnd == 0 {
		return Rect{}
	}
	var wr Rect
	procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
	return wr
}

// MoveWindowToPosition 把窗口移动到屏幕坐标（物理像素），不改变尺寸与层级。
func MoveWindowToPosition(hwnd uintptr, x, y int32) {
	if hwnd == 0 {
		return
	}
	procSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
}

// monitorWorkArea 返回窗口所在显示器去掉任务栏后的可用工作区（物理像素）。
func monitorWorkArea(hwnd uintptr) (Rect, bool) {
	if hwnd == 0 {
		return Rect{}, false
	}
	mon, _, _ := procMonitorFromWindow.Call(hwnd, monitorDefaultToNearest)
	if mon == 0 {
		return Rect{}, false
	}
	mi := monitorInfo{cbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	ok, _, _ := procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi)))
	if ok == 0 {
		return Rect{}, false
	}
	return mi.rcWork, true
}

// ActivateWindowByTitle 找到标题匹配的窗口并恢复/带到前台，用于重新激活已打开的设置窗口。
func ActivateWindowByTitle(title string) bool {
	hwnd := findWindowByTitle(title)
	if hwnd == 0 {
		return false
	}
	procShowWindow.Call(hwnd, swRestore)
	procSetForegroundWindow.Call(hwnd)
	return true
}

// ShowPetContextMenu 在屏幕坐标鼠标位置弹出桌宠原生右键菜单。
// 返回 1 表示选择了“设置”，2 表示选择了“退出”，0 表示取消。
//
// TrackPopupMenu 必须在拥有窗口的 UI 线程上运行，所以这里用 SendMessage
// 把真正的弹出动作交给窗口过程（petWndProc 里的 wmPetContextMenu 分支）执行，
// 并同步等待用户选择后返回命令 id。
func ShowPetContextMenu(hwnd uintptr) int {
	if hwnd == 0 {
		return 0
	}
	cmd, _, _ := procSendMessageW.Call(hwnd, wmPetContextMenu, 0, 0)
	return int(cmd)
}

// showPetContextMenuOnUIThread 只能在窗口所属线程（窗口过程里）调用。
func showPetContextMenuOnUIThread(hwnd uintptr) int {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return 0
	}
	defer procDestroyMenu.Call(menu)

	settingsLabel, err := syscall.UTF16PtrFromString("设置")
	if err != nil {
		return 0
	}
	exitLabel, err := syscall.UTF16PtrFromString("退出")
	if err != nil {
		return 0
	}
	procAppendMenuW.Call(menu, mfString, 1, uintptr(unsafe.Pointer(settingsLabel)))
	procAppendMenuW.Call(menu, mfString, 2, uintptr(unsafe.Pointer(exitLabel)))

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	// 弹出菜单前把宠物窗口设为前台，保证点击菜单外区域时菜单能正常关闭。
	procSetForegroundWindow.Call(hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(
		menu,
		uintptr(tpmRightButton|tpmReturnCmd),
		uintptr(pt.X), uintptr(pt.Y),
		0, hwnd, 0)
	// MSDN 建议：TrackPopupMenu 之后向 owner 投递一个无害消息，避免菜单残留。
	procPostMessageW.Call(hwnd, wmNull, 0, 0)
	return int(cmd)
}

// WaitForProcessExit 阻塞直到 pid 对应的进程退出（用于子窗口跟随主进程关闭）。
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

// ==================== 右侧自动停靠 ====================
//
// 默认把桌宠窗口移到工作区最右边之外，只露出宠物左侧一小条；
// 到抽查时间由 ShowPetForQuiz 把整扇窗移到右下角显示；
// 用户一旦手动拖动宠物，就退出自动停靠（dockBypass），此后位置完全由用户掌握。

const (
	dockSliverDip = 28 // 缩在右边缘时露出的宠物宽度（逻辑像素）
	dockMarginDip = 16 // 探出来时离工作区右下角的距离（逻辑像素）
)

// DockPetToRightEdge 把宠物窗口停靠到当前显示器工作区右边缘，只露出宠物一小条。
// 需要前端已上报宠物矩形；没有时按 320 DIP 窗口比例估算。
func DockPetToRightEdge(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}

	hitMu.Lock()
	if dockBypass {
		hitMu.Unlock()
		return false
	}
	pr := petRect
	valid := rectValid
	hitMu.Unlock()

	work, ok := monitorWorkArea(hwnd)
	if !ok {
		return false
	}
	wr := GetWindowBounds(hwnd)
	winW := wr.Right - wr.Left
	winH := wr.Bottom - wr.Top
	if winW <= 0 || winH <= 0 {
		return false
	}

	scale := GetDPIScale(hwnd)
	if scale <= 0 {
		scale = 1
	}
	if !valid || pr.Right <= pr.Left {
		// .pet__face（emoji 本体）在 320 DIP 宽窗口里大约位于 [129, 193]。
		ratio := float64(winW) / 320.0
		pr = Rect{Left: int32(129 * ratio), Right: int32(193 * ratio)}
	}
	petW := pr.Right - pr.Left
	sliver := int32(float64(dockSliverDip) * scale)
	if sliver > petW/2 {
		sliver = petW / 2
	}
	margin := int32(float64(dockMarginDip) * scale)

	// 宠物右边缘越过工作区右边界 petW-sliver 像素，屏幕内只剩左侧 sliver 宽的一条。
	x := work.Right + petW - sliver - pr.Right
	y := work.Bottom - winH - margin
	if y < work.Top {
		y = work.Top
	}
	MoveWindowToPosition(hwnd, x, y)

	hitMu.Lock()
	dockMode = true
	dockHidden = true
	hitMu.Unlock()
	logInfof("DockPetToRightEdge: 停靠右边缘 x=%d y=%d，露出宠物约 %.0f DIP", x, y, float64(sliver)/scale)
	return true
}

// ShowPetForQuiz 如果桌宠处于自动停靠的缩回状态，把窗口移到工作区右下角完整显示。
func ShowPetForQuiz(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	hitMu.Lock()
	shouldShow := dockMode && dockHidden && !dockBypass
	hitMu.Unlock()
	if !shouldShow {
		return false
	}
	work, ok := monitorWorkArea(hwnd)
	if !ok {
		return false
	}
	wr := GetWindowBounds(hwnd)
	w := wr.Right - wr.Left
	h := wr.Bottom - wr.Top
	scale := GetDPIScale(hwnd)
	if scale <= 0 {
		scale = 1
	}
	margin := int32(float64(dockMarginDip) * scale)
	x := work.Right - w - margin
	y := work.Bottom - h - margin
	moveWindowTo(hwnd, x, y)
	hitMu.Lock()
	dockHidden = false
	hitMu.Unlock()
	logInfof("ShowPetForQuiz: 桌宠探出 x=%d y=%d", x, y)
	return true
}

// HidePetToRightEdge 在测验结束后把桌宠重新缩回右边缘（仅未手动拖动过时）。
func HidePetToRightEdge(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	hitMu.Lock()
	shouldHide := dockMode && !dockHidden && !dockBypass
	hitMu.Unlock()
	if !shouldHide {
		return false
	}
	return DockPetToRightEdge(hwnd)
}

// ==================== 悬停切换穿透 + 轮询拖动 ====================
//
// 架构（吸取前几版教训）：
//   - 跨进程穿透到桌面，唯一可靠手段是 WS_EX_LAYERED | WS_EX_TRANSPARENT。
//   - 但 WS_EX_TRANSPARENT 一开，窗口收不到任何鼠标消息，WM_NCHITTEST 根本不触发
//     （日志实证：整段运行没有一条 WM_NCHITTEST），所以“靠 HTCAPTION+DefWindowProc
//     让系统拖窗口”在穿透窗口上永远不工作。
//   - => 拖动/点击判定全部放进已在运行的后台轮询里自己做：
//        按下左键+移动超过阈值 → SetWindowPos 移动窗口（拖动）
//        按下+松开几乎没动     → 触发摸头回调（点击）
//      轮询已经能准确判断“鼠标在不在宠物上”（日志实证 over 判定正确），拖动复用它。
//   - 子类化窗口过程只干两件事：WM_NCHITTEST 返回 HTCAPTION（吞掉点击不进 WebView +
//     触发小手光标），WM_NCLBUTTONDOWN 拦下并 return 0（抑制系统模态拖动，改由轮询拖）。
//
// ⚠️ 不碰 SetWindowPos(SWP_FRAMECHANGED)、不改渲染，避免触发 Wails DirectComposition 纯黑客户区。

var (
	hitMu         sync.Mutex
	origProc      uintptr
	subclassed    bool
	hitTestActive bool // 当前是否处于闲置态命中测试（关闭时仍保留子类化以处理右键菜单消息）
	petRect       Rect
	rectValid     bool
	clickCb       func()
	activeHwnd    uintptr

	lastTransparent bool // 上一次穿透状态，去重避免重复 SetWindowLong
	interactStop    chan struct{}
	interactDone    chan struct{} // 轮询 goroutine 的退出信号（DisableHitTest 等待它真正结束）
	interactRunning bool

	// 右侧自动停靠（桌宠藏在屏幕右边缘、到点探出来）
	dockMode   bool // 是否处于自动停靠模式
	dockHidden bool // 当前是否缩在右边缘
	dockBypass bool // 用户手动拖动过：不再自动停靠/缩回

	// 拖动/点击状态（仅在轮询 goroutine 内读写，无需加锁）
	pressArmed  bool
	dragActive  bool
	pressStart  point
	dragLastCur point
	logTickN    int
)

// EnableHitTest 开启“宠物可点可拖 + 透明区跨进程穿透 + 小手光标”模式（闲置态）。
func EnableHitTest(hwnd uintptr, onClick func(), _ /*onDrag 预留*/ func()) {
	logInfof("=== EnableHitTest 调用, 传入 hwnd=0x%X ===", hwnd)
	hitMu.Lock()
	clickCb = onClick
	hitMu.Unlock()

	if hwnd == 0 {
		hwnd = MainWindowHandle()
	}
	if hwnd == 0 {
		logWarnf("EnableHitTest: ❌ hwnd=0，找不到窗口，直接返回（穿透/点击都不会工作）")
		return
	}

	hitMu.Lock()
	activeHwnd = hwnd
	hitTestActive = true
	hitMu.Unlock()

	// 分层窗口是透明渲染前提，保证开着；初始进入“穿透”态（鼠标不在宠物上）。
	ex, _, _ := procGetWindowLongPtrW.Call(hwnd, uintPtrFromInt32(gwlExStyle))
	logf("EnableHitTest: 当前扩展样式 ex=0x%X", uintptr(ex))
	ex |= uintptr(wsExLayered)
	ex |= uintptr(wsExTransparent)
	procSetWindowLongPtrW.Call(hwnd, uintPtrFromInt32(gwlExStyle), ex)
	lastTransparent = true

	// 只子类化一次（只为小手光标 + 吞点击 + 抑制系统模态拖动）
	hitMu.Lock()
	already := subclassed
	hitMu.Unlock()
	if !already {
		cb := syscall.NewCallback(petWndProc)
		r, _, _ := procSetWindowLongPtrW.Call(hwnd, uintPtrFromInt32(gwlWndProc), cb)
		logInfof("EnableHitTest: 子类化窗口过程，原 WNDPROC=0x%X（新回调=0x%X）", uintptr(r), cb)
		hitMu.Lock()
		origProc = uintptr(r)
		subclassed = true
		hitMu.Unlock()
	} else {
		logf("EnableHitTest: 已子类化过，跳过")
	}

	startInteractWatcher(hwnd)
	logInfof("EnableHitTest: 完成，日志文件路径=%s", LogPath())
}

// DisableHitTest 关闭命中测试，恢复整窗可交互（弹测验卡/设置时调用）。
func DisableHitTest() {
	logInfof("=== DisableHitTest 调用 ===")
	stopInteractWatcher()

	hwnd := MainWindowHandle()
	hitMu.Lock()
	// 注意：不恢复原 WNDPROC。保留子类化是为了在测验卡显示时也能在 UI 线程弹右键菜单；
	// hitTestActive=false 时 petWndProc 会把所有消息原样转发给原窗口过程。
	hitTestActive = false
	rectValid = false
	activeHwnd = 0
	pressArmed = false
	dragActive = false
	hitMu.Unlock()

	if hwnd != 0 {
		// 弹卡/设置：整窗可交互（关穿透），输入框按钮才可点
		ex, _, _ := procGetWindowLongPtrW.Call(hwnd, uintPtrFromInt32(gwlExStyle))
		ex &^= uintptr(wsExTransparent)
		procSetWindowLongPtrW.Call(hwnd, uintPtrFromInt32(gwlExStyle), ex)
		lastTransparent = false
		logf("DisableHitTest: 关穿透，整窗可交互（保留窗口过程子类化）")
	}
}

// UpdatePetRect 前端实时上报宠物在窗口客户区的位置矩形（物理像素，已乘 DPI）。
func UpdatePetRect(r Rect) {
	hitMu.Lock()
	petRect = r
	rectValid = true
	hitMu.Unlock()
	logTracef("UpdatePetRect: 宠物矩形 L=%d T=%d R=%d B=%d (宽%d 高%d)", r.Left, r.Top, r.Right, r.Bottom, r.Right-r.Left, r.Bottom-r.Top)
}

// petRectScreen 把前端上报的“客户区坐标”宠物矩形，换算成“屏幕坐标”矩形。
func petRectScreen(hwnd uintptr) (Rect, bool) {
	hitMu.Lock()
	valid := rectValid
	pr := petRect
	hitMu.Unlock()
	if !valid {
		return Rect{}, false
	}
	origin := point{}
	procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&origin)))
	return Rect{
		Left:   pr.Left + origin.X,
		Top:    pr.Top + origin.Y,
		Right:  pr.Right + origin.X,
		Bottom: pr.Bottom + origin.Y,
	}, true
}

// inPetScreen 用屏幕坐标判断是否落在宠物矩形内（含 6px 容差）。
func inPetScreen(sx, sy int32, pr Rect) bool {
	const pad int32 = 6
	return sx >= pr.Left-pad && sx <= pr.Right+pad && sy >= pr.Top-pad && sy <= pr.Bottom+pad
}

// setTransparent 切换整窗鼠标穿透开关（只在状态变化时才真正调用 SetWindowLongPtr）。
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
	logf("setTransparent: 穿透 %v → ex=0x%X", transparent, uintptr(ex))
	lastTransparent = transparent
}

// leftButtonDown 读左键当前是否按下（高位 0x8000）。
func leftButtonDown() bool {
	r, _, _ := procGetAsyncKeyState.Call(uintptr(vkLButton))
	return (r & 0x8000) != 0
}

// moveWindowTo 用 SetWindowPos 移动窗口到指定屏幕坐标（不改尺寸、不抢焦点、保持置顶）。
func moveWindowTo(hwnd uintptr, x, y int32) {
	procSetWindowPos.Call(hwnd, hwndTopmost, uintptr(x), uintptr(y), 0, 0, swpNoSize|swpNoActivate)
}

// startInteractWatcher 启动交互轮询：
//   - 透明区切换：鼠标在宠物上→关穿透，离开→开穿透
//   - 拖动：按下左键+移动超过阈值→SetWindowPos 移动窗口
//   - 点击：按下+松开几乎没动→触发摸头回调
func startInteractWatcher(hwnd uintptr) {
	hitMu.Lock()
	if interactRunning {
		hitMu.Unlock()
		logf("startInteractWatcher: 已在运行，跳过")
		return
	}
	interactRunning = true
	interactStop = make(chan struct{})
	stop := interactStop
	done := make(chan struct{})
	interactDone = done
	pressArmed = false
	dragActive = false
	logTickN = 0
	hitMu.Unlock()
	logInfof("startInteractWatcher: 启动轮询 (间隔 %dms, hwnd=0x%X)", interactPollMs, hwnd)

	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Duration(interactPollMs) * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				logf("interactWatcher: 轮询已停止")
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

	// ---- 拖动 / 点击状态机 ----
	if down {
		if !pressArmed {
			// 刚按下（且在宠物上）→ 武装一次按下
			if over {
				pressArmed = true
				dragActive = false
				pressStart = cp
				dragLastCur = cp
			}
		} else {
			// 已武装：判断是否跨过拖动阈值
			if !dragActive {
				dx := cp.X - pressStart.X
				dy := cp.Y - pressStart.Y
				if abs32(dx) > tapMoveSlop || abs32(dy) > tapMoveSlop {
					dragActive = true
					// 用户开始自由拖动：退出自动停靠，之后不再自动缩回右边缘。
					hitMu.Lock()
					dockBypass = true
					dockMode = false
					dockHidden = false
					hitMu.Unlock()
					setTransparent(hwnd, false) // 拖动中确保不穿透
					logf("拖动开始: 位移超阈值 %d,%d", dx, dy)
				}
			}
			if dragActive {
				var wr Rect
				procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
				mx := cp.X - dragLastCur.X
				my := cp.Y - dragLastCur.Y
				moveWindowTo(hwnd, wr.Left+mx, wr.Top+my)
				dragLastCur = cp
			}
		}
	} else {
		// 松开
		if pressArmed {
			if dragActive {
				logf("拖动结束")
			} else {
				// 位移太小 → 点击（摸头）
				dx := cp.X - pressStart.X
				dy := cp.Y - pressStart.Y
				if abs32(dx) <= tapMoveSlop && abs32(dy) <= tapMoveSlop {
					hitMu.Lock()
					cb := clickCb
					hitMu.Unlock()
					if cb != nil {
						logf("判定为点击(摸头)，触发回调")
						cb()
					}
				}
			}
		}
		pressArmed = false
		dragActive = false
	}

	// ---- 透明区切换（拖动中不切，避免打断）----
	if !dragActive {
		setTransparent(hwnd, !over)
	}

	// 前 25 次 tick 详细打印，便于观察；之后只在状态变化时由 setTransparent 打印
	if logTickN < 25 {
		var wr Rect
		procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
		logTracef("tick#%d: 光标=%d,%d 窗口=L%d T%d R%d B%d 宠物屏幕=L%d T%d R%d B%d over=%v down=%v pressArmed=%v drag=%v 穿透=%v",
			logTickN, cp.X, cp.Y, wr.Left, wr.Top, wr.Right, wr.Bottom,
			prs.Left, prs.Top, prs.Right, prs.Bottom, over, down, pressArmed, dragActive, lastTransparent)
		logTickN++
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
	// 等轮询 goroutine 真正退出，避免它在 DisableHitTest 之后又把 WS_EX_TRANSPARENT 设回去。
	if done != nil {
		<-done
	}
}

func petWndProc(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	// 右键菜单必须在窗口所属的 UI 线程上弹出；Go 绑定方法通过 SendMessage 发来这个自定义消息。
	if msg == wmPetContextMenu {
		return uintptr(showPetContextMenuOnUIThread(hwnd))
	}

	hitMu.Lock()
	active := hitTestActive
	op := origProc
	hitMu.Unlock()

	if active {
		switch msg {
		case wmNCHitTest:
			// lparam = 屏幕坐标。宠物区返回 HTCAPTION：点击被当“非客户区”处理，
			// 不会进 WebView（避免和轮询点击重复），并顺势触发小手光标。
			// 注意：不靠它驱动拖动（穿透窗口上这条消息常常根本不来），拖动由轮询负责。
			x := int32(int16(lparam & 0xFFFF))
			y := int32(int16((lparam >> 16) & 0xFFFF))
			prs, ok := petRectScreen(hwnd)
			if ok && inPetScreen(x, y, prs) {
				return uintptr(htCaption)
			}
			return uintPtrFromInt32(-1) // HTTRANSPARENT

		case wmSetCursor:
			// lparam 低字 = 命中码；宠物区(HTCAPTION)显示小手
			ht := int32(lparam & 0xFFFF)
			if ht == htCaption {
				hc, _, _ := procLoadCursorW.Call(0, uintptr(idcHand))
				procSetCursor.Call(hc)
				return 1
			}

		case 0x00A1: // WM_NCLBUTTONDOWN
			// 命中宠物(HTCAPTION)时：拦下并 return 0，抑制系统进入“模态拖动循环”，
			// 改由轮询自己移动窗口（系统模态循环与穿透样式切换会打架，日志已证实拖不动）。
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

// ==================== 兼容旧调用 ====================

// SetClickThrough 兼容旧接口。
// enable=true  → 闲置：命中测试模式（宠物可点可拖+小手，透明区穿透）
// enable=false → 弹卡/设置：整窗可交互
func SetClickThrough(enabled bool) {
	logf("SetClickThrough(%v) 兼容接口调用", enabled)
	if enabled {
		EnableHitTest(MainWindowHandle(), nil, nil)
	} else {
		DisableHitTest()
	}
}

// SetClickThroughByTitle 兼容旧接口（按标题）。
func SetClickThroughByTitle(title string, enabled bool) {
	logf("SetClickThroughByTitle(%q, %v)", title, enabled)
	hwnd := findWindowByTitle(title)
	if enabled {
		EnableHitTest(hwnd, nil, nil)
	} else {
		DisableHitTest()
	}
}
