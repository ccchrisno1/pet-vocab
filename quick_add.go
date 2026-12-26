package main

import (
	"strings"
	"unicode"

	"wordling/internal/logging"
	"wordling/internal/platform"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// QuickAddPayload 是桌宠窗口打开快速添加卡片时收到的数据。
type QuickAddPayload struct {
	Word string `json:"word"`
}

func (a *App) quickAddFromClipboard() {
	if a.settingsOnly || a.store == nil {
		return
	}
	if a.currentCard() != nil {
		a.emitPetNotice("先完成当前复习再添加单词")
		return
	}
	if a.ctx == nil {
		return
	}
	text, err := runtime.ClipboardGetText(a.ctx)
	if err != nil {
		logging.Warnf("读取剪贴板失败: %v", err)
		a.emitPetNotice("读取剪贴板失败，请先复制一个单词")
		return
	}
	a.startQuickAdd(text)
}

// startQuickAdd 打开桌宠窗口里的快速添加卡片。返回 false 表示没有可用的单词。
func (a *App) startQuickAdd(raw string) bool {
	if a.settingsOnly || a.store == nil {
		return false
	}
	word := normalizeClipboardWord(raw)
	if word == "" {
		a.emitPetNotice("剪贴板里没有可添加的单词")
		return false
	}
	a.mu.Lock()
	if a.session != nil {
		a.mu.Unlock()
		a.emitPetNotice("先完成当前复习再添加单词")
		return false
	}
	a.quickAddOpen = true
	a.mu.Unlock()

	if hwnd := platform.MainWindowHandle(); hwnd != 0 {
		platform.ShowPetForQuiz(hwnd)
		platform.ActivateWindow(hwnd)
	}
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "quickadd:show", QuickAddPayload{Word: word})
	}
	logging.Infof("打开快速添加卡片: %s", word)
	return true
}

// QuickAddDismissed 快速添加卡片关闭后调用：清除进行中状态并收起桌宠。
func (a *App) QuickAddDismissed() {
	a.mu.Lock()
	a.quickAddOpen = false
	a.mu.Unlock()
	if a.currentCard() != nil {
		return
	}
	if hwnd := platform.MainWindowHandle(); hwnd != 0 {
		platform.HidePetAfterQuiz(hwnd)
	}
}

func (a *App) isQuickAddOpen() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.quickAddOpen
}

func (a *App) emitPetNotice(text string) {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "pet:notice", text)
	}
}

// normalizeClipboardWord 清理剪贴板里常见的空白、引号和句末标点。
// 网页里双击或拖选单词时经常把旁边的标点一起复制进来，这里只清理首尾，不改单词内部。
func normalizeClipboardWord(raw string) string {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "\ufeff")
	s = strings.Join(strings.Fields(s), " ")
	s = strings.Trim(s, "\"'“”‘’`.,;:!?，。；：！？()[]{}<>（）【】《》")
	s = strings.TrimSpace(s)
	if s == "" || strings.IndexFunc(s, unicode.IsLetter) < 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) > 80 {
		s = strings.TrimSpace(string(runes[:80]))
	}
	return s
}
