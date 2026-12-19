//go:build windows

package platform

import "unsafe"

// ==================== 桌宠屏幕边缘吸附 ====================
//
// 状态机：
//   - snapEdge == edgeNone：桌宠自由停留在桌面某处，完整显示；
//   - snapEdge != edgeNone && snapHidden：吸附在对应屏幕边缘，只露出一小条身体；
//   - snapEdge != edgeNone && !snapHidden：因鼠标悬停或正在测验而完全显示。
//
// 拖动结束后若桌宠靠近某条工作区边缘，会自动吸附并缩回；
// 鼠标移到露出的身体上时完全显示，鼠标离开显示区域一小段时间后重新缩回。

const (
	edgeNone = iota
	edgeLeft
	edgeRight
	edgeTop
	edgeBottom
)

const (
	dockSliverDip   = 28 // 吸附在边缘时露出的宠物尺寸（逻辑像素）
	dockMarginDip   = 16 // 完全显示时窗口离工作区边缘的间距（逻辑像素）
	snapDistanceDip = 40 // 拖动松手后距边缘多少逻辑像素内自动吸附
	hoverHideTicks  = 18 // 鼠标离开约 18*16ms ≈ 0.3s 后重新缩回
)

var (
	snapEdge       int
	snapHidden     bool
	holdVisible    bool // 弹测验卡期间保持完全显示，不因鼠标离开而缩回
	hoverHoldRect  Rect
	hoverHoldValid bool
	hoverOutTicks  int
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

// effectivePetRect 返回宠物在窗口客户区内的物理像素矩形；前端还没上报时按 320 DIP 比例估算。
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

// DockPetToRightEdge 是启动时的默认停靠：把桌宠放到右下角并缩到右边缘，露出约 28 DIP。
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
	scale := GetDPIScale(hwnd)
	if scale <= 0 {
		scale = 1
	}
	margin := int32(float64(dockMarginDip) * scale)

	// 先把窗口放到工作区右下角的“完整显示”位置，再由 retractSnapEdge 缩回右边缘。
	x := work.Right - winW - margin
	y := work.Bottom - winH - margin
	if x < work.Left {
		x = work.Left
	}
	if y < work.Top {
		y = work.Top
	}
	MoveWindowToPosition(hwnd, x, y)

	hitMu.Lock()
	snapEdge = edgeRight
	snapHidden = false
	holdVisible = false
	hoverHoldValid = false
	hoverOutTicks = 0
	hitMu.Unlock()
	return retractSnapEdge(hwnd)
}

// snapAfterDrag 在用户松开拖动时调用：离哪条工作区边缘最近且足够近，就吸附到哪条边并缩回。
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
	hoverHoldValid = false
	hoverOutTicks = 0
	hitMu.Unlock()
	logInfof("拖动结束：靠近%s边缘（距离 %.0f DIP），自动吸附", edgeName(bestEdge), float64(bestDist)/scale)
	return retractSnapEdge(hwnd)
}

// retractSnapEdge 把当前吸附的桌宠缩回到对应屏幕边缘，只露出一小条。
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
	winW := wr.Right - wr.Left
	winH := wr.Bottom - wr.Top
	if winW <= 0 || winH <= 0 {
		return false
	}
	pr, scale := effectivePetRect(hwnd, winW)
	petW := pr.Right - pr.Left
	petH := pr.Bottom - pr.Top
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
		return false
	}

	MoveWindowToPosition(hwnd, x, y)
	hitMu.Lock()
	snapHidden = true
	hoverHoldValid = false
	hoverOutTicks = 0
	hitMu.Unlock()
	logInfof("桌宠已缩回%s边缘: x=%d y=%d，露出约 %.0f DIP", edgeName(edge), x, y, float64(sliver)/scale)
	return true
}

// computeHoverHoldRect 计算“鼠标仍视为悬停在桌宠上”的区域：
// 它是完整显示的宠物矩形与边缘露出条的包围盒（再留一点容差），
// 这样鼠标从边缘滑到宠物身上的过程中不会被判定为离开而闪烁缩回。
func computeHoverHoldRect(hwnd uintptr, edge int, work Rect, scale float64) (Rect, bool) {
	prs, ok := petRectScreen(hwnd)
	if !ok {
		return Rect{}, false
	}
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

// revealSnapEdge 把缩在屏幕边缘的桌宠完整显示出来（靠近边缘内侧）。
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
	winW := wr.Right - wr.Left
	winH := wr.Bottom - wr.Top
	if winW <= 0 || winH <= 0 {
		return false
	}
	scale := GetDPIScale(hwnd)
	if scale <= 0 {
		scale = 1
	}
	margin := int32(float64(dockMarginDip) * scale)

	var x, y int32
	switch edge {
	case edgeRight:
		x = work.Right - winW - margin
		y = clamp32(wr.Top, work.Top, work.Bottom-winH)
	case edgeLeft:
		x = work.Left + margin
		y = clamp32(wr.Top, work.Top, work.Bottom-winH)
	case edgeTop:
		y = work.Top + margin
		x = clamp32(wr.Left, work.Left, work.Right-winW)
	case edgeBottom:
		y = work.Bottom - winH - margin
		x = clamp32(wr.Left, work.Left, work.Right-winW)
	default:
		return false
	}

	moveWindowTo(hwnd, x, y)
	hr, hrOK := computeHoverHoldRect(hwnd, edge, work, scale)
	hitMu.Lock()
	snapHidden = false
	hoverHoldRect = hr
	hoverHoldValid = hrOK
	hoverOutTicks = 0
	hitMu.Unlock()
	logInfof("桌宠从%s边缘探出: x=%d y=%d", edgeName(edge), x, y)
	return true
}

// clearSnapForDrag 在开始拖动的瞬间清除吸附状态。
func clearSnapForDrag() {
	hitMu.Lock()
	snapEdge = edgeNone
	snapHidden = false
	holdVisible = false
	hoverHoldValid = false
	hoverHoldRect = Rect{}
	hoverOutTicks = 0
	hitMu.Unlock()
}

// updateSnapHover 在每次交互轮询（约 16ms）里调用：
//   - 缩在边缘时，鼠标移到露出的身体上 → 完整显示；
//   - 完整显示且不是测验保持时，鼠标离开悬停区域约 0.3 秒 → 重新缩回。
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

// ShowPetForQuiz 在测验开始时调用：如果桌宠吸附在边缘（无论是否已经缩回），
// 都完整显示并保持到 HidePetToRightEdge（测验结束）为止。
func ShowPetForQuiz(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	hitMu.Lock()
	edge := snapEdge
	hidden := snapHidden
	if edge != edgeNone {
		holdVisible = true
		hoverOutTicks = 0
	}
	hitMu.Unlock()
	if edge == edgeNone {
		return false // 自由停留的桌宠本来就在桌面上完整显示
	}
	if hidden {
		return revealSnapEdge(hwnd)
	}
	return true
}

// HidePetToRightEdge 在测验结束/关闭后调用：解除测验保持；
// 如果桌宠吸附在边缘且鼠标不在其悬停区域，就立即缩回（否则交给 updateSnapHover 在鼠标离开后收起）。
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
