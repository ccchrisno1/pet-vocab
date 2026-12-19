//go:build windows

package platform

import (
	"math"
	"time"
	"unsafe"
)

// ==================== 桌宠屏幕边缘吸附 ====================
//
// 状态机：
//   - snapEdge == edgeNone：桌宠自由停留在桌面某处，完整显示；
//   - snapEdge != edgeNone && snapHidden：吸附在对应屏幕边缘，只露出一小条身体；
//   - snapEdge != edgeNone && !snapHidden：因鼠标悬停或正在测验而完整显示。
//
// 拖动结束后若桌宠靠近某条工作区边缘，会自动吸附到最近的边；
// 鼠标移到露出的身体上时，宠物会用平滑动画从边缘滑出；鼠标离开后缓缓缩回。
// 所有位置计算都基于“宠物本体”的矩形，而不是 320x400 的透明窗口矩形，
// 所以宠物滑出后会紧贴屏幕边缘，不会被窗口的透明留白顶到桌面中间。

const (
	edgeNone = iota
	edgeLeft
	edgeRight
	edgeTop
	edgeBottom
)

const (
	dockSliverDip      = 28 // 缩在边缘时露出的宠物尺寸（逻辑像素）
	dockMarginDip      = 16 // 弹测验卡时窗口离工作区的间距，保证卡片完整可见
	dockHoverMarginDip = 10 // 悬停展开时“宠物本体”离屏幕边缘的间距
	snapDistanceDip    = 40 // 拖动松手后距边缘多少逻辑像素内自动吸附
	hoverHideTicks     = 18 // 鼠标离开约 18*16ms ≈ 0.3s 后重新缩回

	animFrameMs   = 16
	revealAnimMs  = 260
	retractAnimMs = 200
	snapAnimMs    = 220
)

var (
	snapEdge       int
	snapHidden     bool
	holdVisible    bool // 弹测验卡期间保持完整显示，不因鼠标离开而缩回
	hoverHoldRect  Rect
	hoverHoldValid bool
	hoverOutTicks  int
	animGen        uint64 // 窗口移动动画的代号；递增即可取消旧动画
)

func edgeName(edge int) string {
	switch edge {
	case edgeLeft:
		return "左"
	case edgeRight:
		return "右"
	case edgeTop:
		return "上"
	case edgeBottom:
		return "下"
	default:
		return "无"
	}
}

func clamp32(v, lo, hi int32) int32 {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func min32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

func max32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

func pointInRect(pt point, r Rect) bool {
	return pt.X >= r.Left && pt.X <= r.Right && pt.Y >= r.Top && pt.Y <= r.Bottom
}

// effectivePetRect 返回宠物本体在窗口客户区内的物理像素矩形；前端还没上报时按 320 DIP 比例估算。
func effectivePetRect(hwnd uintptr, winW int32) (Rect, float64) {
	scale := GetDPIScale(hwnd)
	if scale <= 0 {
		scale = 1
	}
	hitMu.Lock()
	pr := petRect
	valid := rectValid
	hitMu.Unlock()
	if !valid || pr.Right <= pr.Left || pr.Bottom <= pr.Top {
		ratio := float64(winW) / 320.0
		pr = Rect{
			Left:   int32(116 * ratio),
			Top:    int32(288 * ratio),
			Right:  int32(204 * ratio),
			Bottom: int32(376 * ratio),
		}
	}
	return pr, scale
}

func petRectAtWindow(pr Rect, winX, winY int32) Rect {
	return Rect{
		Left:   pr.Left + winX,
		Top:    pr.Top + winY,
		Right:  pr.Right + winX,
		Bottom: pr.Bottom + winY,
	}
}

// hiddenTarget 计算吸附在 edge 边缘、只露出 sliver 时窗口应该处于的位置。
func hiddenTarget(edge int, wr Rect, work Rect, pr Rect, scale float64) (int32, int32, bool) {
	winW := wr.Right - wr.Left
	winH := wr.Bottom - wr.Top
	if winW <= 0 || winH <= 0 {
		return 0, 0, false
	}
	petW := pr.Right - pr.Left
	petH := pr.Bottom - pr.Top
	if petW <= 0 || petH <= 0 {
		return 0, 0, false
	}
	sliver := int32(float64(dockSliverDip) * scale)
	if sliver > petW/2 {
		sliver = petW / 2
	}
	if sliver > petH/2 {
		sliver = petH / 2
	}
	if sliver < 1 {
		sliver = 1
	}

	var x, y int32
	switch edge {
	case edgeRight:
		x = work.Right + petW - sliver - pr.Right
		y = clamp32(wr.Top, work.Top, work.Bottom-winH)
	case edgeLeft:
		x = work.Left + sliver - pr.Right
		y = clamp32(wr.Top, work.Top, work.Bottom-winH)
	case edgeTop:
		y = work.Top + sliver - pr.Bottom
		x = clamp32(wr.Left, work.Left, work.Right-winW)
	case edgeBottom:
		y = work.Bottom - sliver - pr.Top
		x = clamp32(wr.Left, work.Left, work.Right-winW)
	default:
		return 0, 0, false
	}
	return x, y, true
}

// hoverShownTarget 计算“鼠标悬停展开”时窗口的位置：
// 以宠物本体的矩形为准，让完整显示的宠物靠近屏幕边缘（只留 10 DIP），
// 而不是按整扇 320x400 的透明窗口来留边距。
func hoverShownTarget(edge int, wr Rect, work Rect, pr Rect, scale float64) (int32, int32, bool) {
	winW := wr.Right - wr.Left
	winH := wr.Bottom - wr.Top
	if winW <= 0 || winH <= 0 {
		return 0, 0, false
	}
	margin := int32(float64(dockHoverMarginDip) * scale)
	var x, y int32
	switch edge {
	case edgeRight:
		x = work.Right - margin - pr.Right
		y = clamp32(wr.Top, work.Top, work.Bottom-winH)
	case edgeLeft:
		x = work.Left + margin - pr.Left
		y = clamp32(wr.Top, work.Top, work.Bottom-winH)
	case edgeTop:
		y = work.Top + margin - pr.Top
		x = clamp32(wr.Left, work.Left, work.Right-winW)
	case edgeBottom:
		y = work.Bottom - margin - pr.Bottom
		x = clamp32(wr.Left, work.Left, work.Right-winW)
	default:
		return 0, 0, false
	}
	return x, y, true
}

// quizShownTarget 计算弹测验卡时窗口的位置：整扇窗口位于工作区内（留 16 DIP），
// 这样测验卡不会因为窗口贴着屏幕边缘而被裁掉。
func quizShownTarget(edge int, wr Rect, work Rect, scale float64) (int32, int32, bool) {
	w := wr.Right - wr.Left
	h := wr.Bottom - wr.Top
	if w <= 0 || h <= 0 {
		return 0, 0, false
	}
	margin := int32(float64(dockMarginDip) * scale)
	var x, y int32
	switch edge {
	case edgeRight:
		x = work.Right - w - margin
		y = clamp32(wr.Top, work.Top, work.Bottom-h)
	case edgeLeft:
		x = work.Left + margin
		y = clamp32(wr.Top, work.Top, work.Bottom-h)
	case edgeTop:
		y = work.Top + margin
		x = clamp32(wr.Left, work.Left, work.Right-w)
	case edgeBottom:
		y = work.Bottom - h - margin
		x = clamp32(wr.Left, work.Left, work.Right-w)
	default:
		return 0, 0, false
	}
	return x, y, true
}

// computeHoverHoldRect 计算“鼠标仍视为悬停在桌宠上”的屏幕区域。
// 传入的是目标窗口位置和宠物矩形（动画过程中用它最终会到达的位置计算），
// 返回完整显示后的宠物矩形与边缘露出条的包围盒并留一点容差，
// 这样鼠标从边缘滑到宠物身上的过程不会被判定为离开而闪烁。
func computeHoverHoldRect(winX, winY int32, pr Rect, edge int, work Rect, scale float64) (Rect, bool) {
	prs := petRectAtWindow(pr, winX, winY)
	sliver := int32(float64(dockSliverDip) * scale)
	var trigger Rect
	switch edge {
	case edgeLeft:
		trigger = Rect{Left: work.Left, Top: prs.Top, Right: work.Left + sliver, Bottom: prs.Bottom}
	case edgeRight:
		trigger = Rect{Left: work.Right - sliver, Top: prs.Top, Right: work.Right, Bottom: prs.Bottom}
	case edgeTop:
		trigger = Rect{Left: prs.Left, Top: work.Top, Right: prs.Right, Bottom: work.Top + sliver}
	case edgeBottom:
		trigger = Rect{Left: prs.Left, Top: work.Bottom - sliver, Right: prs.Right, Bottom: work.Bottom}
	default:
		return Rect{}, false
	}
	union := Rect{
		Left:   min32(prs.Left, trigger.Left),
		Top:    min32(prs.Top, trigger.Top),
		Right:  max32(prs.Right, trigger.Right),
		Bottom: max32(prs.Bottom, trigger.Bottom),
	}
	pad := int32(8 * scale)
	union.Left -= pad
	union.Top -= pad
	union.Right += pad
	union.Bottom += pad
	return union, true
}

// startWindowAnimation 用 easeOutCubic 缓动把窗口移动到目标位置。
// 每次调用递增 animGen 取消之前的动画；新动画总是从窗口当前位置开始。
func startWindowAnimation(hwnd uintptr, targetX, targetY int32, durationMs int) {
	if hwnd == 0 {
		return
	}
	wr := GetWindowBounds(hwnd)
	startX, startY := wr.Left, wr.Top
	if startX == targetX && startY == targetY {
		// 即使位置相同也递增代号，取消可能还在运行的旧动画。
		hitMu.Lock()
		animGen++
		hitMu.Unlock()
		return
	}
	hitMu.Lock()
	animGen++
	gen := animGen
	hitMu.Unlock()

	frames := durationMs / animFrameMs
	if frames < 1 {
		frames = 1
	}
	go func() {
		ticker := time.NewTicker(animFrameMs * time.Millisecond)
		defer ticker.Stop()
		for i := 1; i <= frames; i++ {
			<-ticker.C
			hitMu.Lock()
			stale := animGen != gen
			hitMu.Unlock()
			if stale {
				return
			}
			t := float64(i) / float64(frames)
			eased := 1 - math.Pow(1-t, 3) // easeOutCubic：先快后慢，滑出更自然
			x := startX + int32(float64(targetX-startX)*eased)
			y := startY + int32(float64(targetY-startY)*eased)
			MoveWindowToPosition(hwnd, x, y)
		}
		hitMu.Lock()
		ok := animGen == gen
		hitMu.Unlock()
		if ok {
			MoveWindowToPosition(hwnd, targetX, targetY)
		}
	}()
}

// cancelWindowAnimation 取消正在进行的窗口移动动画（例如用户开始拖动时）。
func cancelWindowAnimation() {
	hitMu.Lock()
	animGen++
	hitMu.Unlock()
}

// DockPetToRightEdge 启动时的默认停靠：直接放到右下角并缩到右边缘，露出约 28 DIP。
func DockPetToRightEdge(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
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
	pr, scale := effectivePetRect(hwnd, winW)
	margin := int32(float64(dockMarginDip) * scale)

	// 用一个“右下角完整显示”的虚拟窗口矩形来计算隐藏位置，启动时不需要播放动画。
	virtual := Rect{Left: work.Right - winW - margin, Top: work.Bottom - winH - margin, Right: work.Right - margin, Bottom: work.Bottom - margin}
	x, y, ok := hiddenTarget(edgeRight, virtual, work, pr, scale)
	if !ok {
		return false
	}
	cancelWindowAnimation()
	MoveWindowToPosition(hwnd, x, y)
	hitMu.Lock()
	snapEdge = edgeRight
	snapHidden = true
	holdVisible = false
	hoverHoldValid = false
	hoverOutTicks = 0
	hitMu.Unlock()
	logInfof("桌宠已停靠右边缘: x=%d y=%d", x, y)
	return true
}

// snapAfterDrag 在用户松开拖动时调用：离哪条工作区边缘最近且足够近，就吸附到哪条边。
// 吸附后先平滑移到“悬停展开”的位置（宠物靠近边缘）；只有鼠标离开后才会缩回边缘。
func snapAfterDrag(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	work, ok := monitorWorkArea(hwnd)
	if !ok {
		return false
	}
	prs, ok := petRectScreen(hwnd)
	if !ok {
		return false
	}
	scale := GetDPIScale(hwnd)
	if scale <= 0 {
		scale = 1
	}
	threshold := int32(float64(snapDistanceDip) * scale)

	candidates := []struct {
		edge int
		dist int32
	}{
		{edgeLeft, prs.Left - work.Left},
		{edgeRight, work.Right - prs.Right},
		{edgeTop, prs.Top - work.Top},
		{edgeBottom, work.Bottom - prs.Bottom},
	}
	bestEdge := edgeNone
	bestDist := threshold + 1
	for _, c := range candidates {
		if c.dist <= threshold && c.dist < bestDist {
			bestDist = c.dist
			bestEdge = c.edge
		}
	}

	if bestEdge == edgeNone {
		hitMu.Lock()
		snapEdge = edgeNone
		snapHidden = false
		holdVisible = false
		hoverHoldValid = false
		hoverOutTicks = 0
		hitMu.Unlock()
		logInfof("拖动结束：未靠近屏幕边缘，桌宠保持自由显示")
		return false
	}

	hitMu.Lock()
	snapEdge = bestEdge
	snapHidden = false
	holdVisible = false
	hoverOutTicks = 0
	hitMu.Unlock()
	logInfof("拖动结束：靠近%s边缘（距离 %.0f DIP），吸附到边缘", edgeName(bestEdge), float64(bestDist)/scale)
	return snapToHoverShown(hwnd)
}

// snapToHoverShown 把当前吸附的宠物平滑移动到“悬停展开”的位置（宠物本体贴近边缘）。
func snapToHoverShown(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	hitMu.Lock()
	edge := snapEdge
	hitMu.Unlock()
	if edge == edgeNone {
		return false
	}
	work, ok := monitorWorkArea(hwnd)
	if !ok {
		return false
	}
	wr := GetWindowBounds(hwnd)
	pr, scale := effectivePetRect(hwnd, wr.Right-wr.Left)
	tx, ty, ok := hoverShownTarget(edge, wr, work, pr, scale)
	if !ok {
		return false
	}
	hr, hrOK := computeHoverHoldRect(tx, ty, pr, edge, work, scale)
	hitMu.Lock()
	snapHidden = false
	hoverHoldRect = hr
	hoverHoldValid = hrOK
	hoverOutTicks = 0
	hitMu.Unlock()
	startWindowAnimation(hwnd, tx, ty, snapAnimMs)
	logInfof("桌宠吸附到%s边缘的展开位置: x=%d y=%d", edgeName(edge), tx, ty)
	return true
}

// retractSnapEdge 把当前吸附的桌宠用动画缩回屏幕边缘，只露出一小条。
func retractSnapEdge(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	hitMu.Lock()
	edge := snapEdge
	hitMu.Unlock()
	if edge == edgeNone {
		return false
	}
	work, ok := monitorWorkArea(hwnd)
	if !ok {
		return false
	}
	wr := GetWindowBounds(hwnd)
	pr, scale := effectivePetRect(hwnd, wr.Right-wr.Left)
	tx, ty, ok := hiddenTarget(edge, wr, work, pr, scale)
	if !ok {
		return false
	}
	hitMu.Lock()
	snapHidden = true
	hoverHoldValid = false
	hoverOutTicks = 0
	hitMu.Unlock()
	startWindowAnimation(hwnd, tx, ty, retractAnimMs)
	logInfof("桌宠开始缩回%s边缘: x=%d y=%d", edgeName(edge), tx, ty)
	return true
}

// clearSnapForDrag 在开始拖动的瞬间取消动画并清除吸附状态。
func clearSnapForDrag() {
	cancelWindowAnimation()
	hitMu.Lock()
	snapEdge = edgeNone
	snapHidden = false
	holdVisible = false
	hoverHoldValid = false
	hoverHoldRect = Rect{}
	hoverOutTicks = 0
	hitMu.Unlock()
}

// revealSnapEdge 把缩在屏幕边缘的桌宠用动画完整滑出（宠物本体贴近边缘）。
func revealSnapEdge(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	hitMu.Lock()
	edge := snapEdge
	hidden := snapHidden
	hitMu.Unlock()
	if edge == edgeNone || !hidden {
		return false
	}
	work, ok := monitorWorkArea(hwnd)
	if !ok {
		return false
	}
	wr := GetWindowBounds(hwnd)
	pr, scale := effectivePetRect(hwnd, wr.Right-wr.Left)
	tx, ty, ok := hoverShownTarget(edge, wr, work, pr, scale)
	if !ok {
		return false
	}
	hr, hrOK := computeHoverHoldRect(tx, ty, pr, edge, work, scale)
	hitMu.Lock()
	snapHidden = false
	hoverHoldRect = hr
	hoverHoldValid = hrOK
	hoverOutTicks = 0
	hitMu.Unlock()
	startWindowAnimation(hwnd, tx, ty, revealAnimMs)
	logInfof("桌宠从%s边缘滑出: x=%d y=%d", edgeName(edge), tx, ty)
	return true
}

// updateSnapHover 在每次交互轮询（约 16ms）里调用：
//   - 缩在边缘时，鼠标移到露出的身体上 → 平滑滑出；
//   - 完整显示且不是测验保持时，鼠标离开悬停区域约 0.3 秒 → 缓缓缩回。
func updateSnapHover(hwnd uintptr, cp point, overPet bool, dragging bool) {
	if hwnd == 0 || dragging {
		return
	}
	hitMu.Lock()
	edge := snapEdge
	hidden := snapHidden
	hold := holdVisible
	valid := hoverHoldValid
	hr := hoverHoldRect
	hitMu.Unlock()
	if edge == edgeNone {
		return
	}
	if hidden {
		if overPet {
			revealSnapEdge(hwnd)
		}
		return
	}
	if hold {
		hitMu.Lock()
		hoverOutTicks = 0
		hitMu.Unlock()
		return
	}
	if valid && pointInRect(cp, hr) {
		hitMu.Lock()
		hoverOutTicks = 0
		hitMu.Unlock()
		return
	}
	hitMu.Lock()
	n := hoverOutTicks + 1
	hoverOutTicks = n
	hitMu.Unlock()
	if n >= hoverHideTicks {
		retractSnapEdge(hwnd)
	}
}

// ShowPetForQuiz 在测验开始时调用：如果桌宠吸附在边缘，就用动画移动到测验卡完整可见的位置，
// 并保持到 HidePetToRightEdge（测验结束）为止。
func ShowPetForQuiz(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	hitMu.Lock()
	edge := snapEdge
	hitMu.Unlock()
	if edge == edgeNone {
		return false // 自由停留的桌宠本来就在桌面上完整显示
	}
	work, ok := monitorWorkArea(hwnd)
	if !ok {
		return false
	}
	wr := GetWindowBounds(hwnd)
	pr, scale := effectivePetRect(hwnd, wr.Right-wr.Left)
	tx, ty, ok := quizShownTarget(edge, wr, work, scale)
	if !ok {
		return false
	}
	hr, hrOK := computeHoverHoldRect(tx, ty, pr, edge, work, scale)
	hitMu.Lock()
	holdVisible = true
	snapHidden = false
	hoverHoldRect = hr
	hoverHoldValid = hrOK
	hoverOutTicks = 0
	hitMu.Unlock()
	startWindowAnimation(hwnd, tx, ty, revealAnimMs)
	logInfof("桌宠滑到测验位置: x=%d y=%d", tx, ty)
	return true
}

// HidePetToRightEdge 在测验结束/关闭后调用：解除测验保持；
// 如果桌宠吸附在边缘且鼠标不在其悬停区域，就动画缩回（否则交给 updateSnapHover 在鼠标离开后收起）。
func HidePetToRightEdge(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	hitMu.Lock()
	holdVisible = false
	edge := snapEdge
	hidden := snapHidden
	valid := hoverHoldValid
	hr := hoverHoldRect
	hitMu.Unlock()
	if edge == edgeNone || hidden {
		return false
	}
	if valid {
		var cp point
		procGetCursorPos.Call(uintptr(unsafe.Pointer(&cp)))
		if pointInRect(cp, hr) {
			return false // 鼠标仍悬停在桌宠上或边缘附近，等轮询判定离开后再缩回
		}
	}
	return retractSnapEdge(hwnd)
}
