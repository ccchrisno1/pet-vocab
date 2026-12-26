//go:build windows

package platform

import "testing"

func TestCustomWindowMessagesAreUnique(t *testing.T) {
	messages := map[string]uint32{
		"wmPetContextMenu": wmPetContextMenu,
		"wmHotkeyUpdate":   wmHotkeyUpdate,
		"wmActivateWindow": wmActivateWindow,
		"wmTrayCallback":   wmTrayCallback,
	}
	seen := make(map[uint32]string, len(messages))
	for name, id := range messages {
		if previous, ok := seen[id]; ok {
			t.Fatalf("窗口消息 ID 冲突: %s 和 %s 都使用了 0x%X", name, previous, id)
		}
		seen[id] = name
	}
}

// 托盘右键回调必须能到达 handleTrayWindowMessage，不能被全局快捷键消息处理拦截。
func TestTrayCallbackIsNotHandledAsHotkeyMessage(t *testing.T) {
	if _, handled := handleHotkeyWindowMessage(0, wmTrayCallback, 0); handled {
		t.Fatal("托盘回调消息被误判为快捷键同步消息")
	}
	if _, handled := handleActivationWindowMessage(0, wmTrayCallback); handled {
		t.Fatal("托盘回调消息被误判为窗口激活消息")
	}
}
