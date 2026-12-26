//go:build windows

package platform

// 桌宠窗口使用的自定义消息。
//
// 托盘回调、全局快捷键同步、窗口激活和右键菜单都通过桌宠窗口过程接收消息。
// 这些值必须互不相同：此前托盘回调消息与快捷键同步消息都使用了 0x8002，
// 导致托盘点击（尤其是右键）被快捷键处理逻辑提前吞掉。
const (
	wmPetContextMenu = 0x8001 // 打开桌宠原生右键菜单
	wmHotkeyUpdate   = 0x8002 // 在 UI 线程重新注册全局快捷键
	wmActivateWindow = 0x8003 // 把桌宠窗口切到前台
	wmTrayCallback   = 0x8004 // Shell_NotifyIcon 的鼠标回调
)
