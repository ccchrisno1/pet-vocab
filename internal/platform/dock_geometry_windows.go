//go:build windows

package platform

// 桌宠边缘定位的几何计算与尺寸换算。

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
