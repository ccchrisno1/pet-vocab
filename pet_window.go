package main

import (
	"pet-vocab/internal/platform"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// SetClickThrough 切换桌宠窗口的交互模式：
// true 为闲置态（宠物本体可交互，透明区穿透），false 为整窗可交互（弹测验卡时）。
func (a *App) SetClickThrough(enabled bool) {
	if enabled {
		if hwnd := platform.MainWindowHandle(); hwnd != 0 {
			platform.EnableHitTest(hwnd, a.onPetTapped)
		}
	} else {
		platform.DisableHitTest()
	}
}

// UpdatePetRect 前端实时上报宠物在窗口客户区的位置矩形（CSS 像素）。
// Go 侧会按系统 DPI 换算成物理像素再交给命中测试，确保高 DPI 下热区不错位。
func (a *App) UpdatePetRect(x, y, w, h int32) {
	// 前端拿到的是 DIP（逻辑像素），命中测试用物理像素，需乘 DPI 缩放。
	scale := platform.GetDPIScale(platform.MainWindowHandle())
	if scale <= 0 {
		scale = 1
	}
	px := func(v int32) int32 { return int32(float64(v) * scale) }
	platform.UpdatePetRect(platform.Rect{
		Left:   px(x),
		Top:    px(y),
		Right:  px(x + w),
		Bottom: px(y + h),
	})
}

// onPetTapped 命中测试判定“在宠物身上松开左键”时回调（摸头）。
// 推事件给前端，由前端播放开心动画/冒心心/说话。
func (a *App) onPetTapped() {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "pet:tapped")
	}
}
