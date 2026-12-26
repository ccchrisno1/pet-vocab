package main

import (
	"testing"
	"time"
)

func TestNormalizeClipboardWord(t *testing.T) {
	cases := map[string]string{
		"  dispiriting \r\n": "dispiriting",
		"“dispiriting,”":     "dispiriting",
		"(dispiriting).":     "dispiriting",
		"  take   off  ":     "take off",
		"\ufeffApple":        "Apple",
		"...":                "",
		"12345":              "",
		"   ":                "",
		"don't":              "don't",
		"well-known":         "well-known",
	}
	for input, want := range cases {
		if got := normalizeClipboardWord(input); got != want {
			t.Fatalf("normalizeClipboardWord(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestQuickAddBlocksReviewUntilDismissed(t *testing.T) {
	a, _ := newTestApp(t)
	addTestWord(t, a, "dispiriting", "沮丧的")
	setCardDue(t, a.store, "dispiriting", time.Now().Add(-time.Second))

	if !a.startQuickAdd("“dispiriting,”") {
		t.Fatal("剪贴板中的单词应能打开快速添加卡片")
	}
	if !a.isQuickAddOpen() {
		t.Fatal("快速添加状态应为打开")
	}
	if a.triggerQuiz() {
		t.Fatal("快速添加期间不应弹出到点复习")
	}
	if a.StartReview() {
		t.Fatal("快速添加期间不应开始手动复习")
	}

	a.QuickAddDismissed()
	if a.isQuickAddOpen() {
		t.Fatal("快速添加关闭后状态应清除")
	}
	if !a.triggerQuiz() {
		t.Fatal("快速添加关闭后到期单词应恢复复习")
	}
}

func TestLookupAndSaveDispiriting(t *testing.T) {
	a, _ := newTestApp(t)
	entry, err := a.LookupWord("dispiriting")
	if err != nil {
		t.Fatalf("查询 dispiriting 失败: %v", err)
	}
	if entry.Word != "dispiriting" {
		t.Fatalf("应查到 dispiriting: %+v", entry)
	}
	if len(entry.Accepted) == 0 {
		t.Fatalf("dispiriting 应解析出中文释义: %+v", entry)
	}
	if err := a.SaveWordForm(WordForm{
		Word:        entry.Word,
		Phonetic:    entry.Phonetic,
		Translation: entry.Translation,
		Definition:  entry.Definition,
		Forms:       entry.Forms,
		Tags:        entry.Tags,
	}); err != nil {
		t.Fatalf("保存 dispiriting 失败: %v", err)
	}
	got, err := a.store.GetWord("dispiriting")
	if err != nil || got == nil {
		t.Fatalf("保存后应能读取 dispiriting: got=%v err=%v", got, err)
	}
	if len(got.Accepted) == 0 {
		t.Fatalf("保存后的 dispiriting 应有可接受释义: %+v", got)
	}
}
