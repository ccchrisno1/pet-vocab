package platform

// RegisterHotKey 使用的修饰键位。
const (
	HotkeyModAlt   uint32 = 0x0001
	HotkeyModCtrl  uint32 = 0x0002
	HotkeyModShift uint32 = 0x0004
	HotkeyModWin   uint32 = 0x0008
)

// HotkeyBinding 是一条等待注册的全局快捷键。
type HotkeyBinding struct {
	ID         int
	Modifiers  uint32
	VirtualKey uint32
	Activate   bool // 触发时是否立即把桌宠窗口切到前台
}
