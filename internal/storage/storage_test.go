package storage

import (
	"path/filepath"
	"testing"
	"time"
)

func TestSettingsPersistAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")

	st, err := Open(path)
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	if err := st.SetSetting("scheduler_config", `{"enabled":true}`); err != nil {
		t.Fatalf("写入设置失败: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("关闭数据库失败: %v", err)
	}

	st, err = Open(path)
	if err != nil {
		t.Fatalf("重新打开数据库失败: %v", err)
	}
	defer st.Close()

	got, err := st.GetSetting("scheduler_config")
	if err != nil {
		t.Fatalf("读取设置失败: %v", err)
	}
	if got != `{"enabled":true}` {
		t.Fatalf("设置值 = %q", got)
	}
	missing, err := st.GetSetting("not-exist")
	if err != nil || missing != "" {
		t.Fatalf("不存在的设置应返回空字符串，got=%q err=%v", missing, err)
	}
}

func TestWordLifecycle(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	defer st.Close()
	libID, err := st.CreateLibrary("测试词库", false, 0)
	if err != nil {
		t.Fatalf("创建词库失败: %v", err)
	}

	entry := WordEntry{
		Word:     "resilient",
		Accepted: []string{"有弹性的", "适应力强的"},
		Pos:      "adj.",
		Detail:   "能从困难中快速恢复",
	}
	if err := st.UpsertWord(entry); err != nil {
		t.Fatalf("添加单词失败: %v", err)
	}
	if err := st.AddWordToLibrary(libID, entry.Word); err != nil {
		t.Fatalf("加入词库失败: %v", err)
	}

	// 新词应有记忆卡：首次复习安排在 20 分钟后，掌握程度从 0 开始。
	card, err := st.GetCard("resilient")
	if err != nil || card == nil {
		t.Fatalf("新词应有记忆卡, card=%v err=%v", card, err)
	}
	wait := time.Until(card.DueAt)
	if wait < 19*time.Minute || wait > 21*time.Minute {
		t.Fatalf("新词应在大约 20 分钟后首次复习，due=%v", card.DueAt)
	}
	if card.Mastery != 0 || card.Stage != 0 {
		t.Fatalf("新词掌握程度和阶段应为 0: %+v", card)
	}

	items, err := st.ListWordsByLibrary(libID)
	if err != nil {
		t.Fatalf("列出单词失败: %v", err)
	}
	if len(items) != 1 || items[0].Word != "resilient" {
		t.Fatalf("词库列表不符合预期: %+v", items)
	}
	if len(items[0].Accepted) != 2 || items[0].DueAt == 0 {
		t.Fatalf("列表项缺少释义或到期时间: %+v", items[0])
	}

	// 更新已有的词不应重置记忆卡
	card.Mastery = 60
	card.Stage = 3
	if err := st.SaveCard(card); err != nil {
		t.Fatalf("保存记忆卡失败: %v", err)
	}
	entry.Accepted = []string{"有弹性的"}
	if err := st.UpsertWord(entry); err != nil {
		t.Fatalf("更新单词失败: %v", err)
	}
	card2, err := st.GetCard("resilient")
	if err != nil || card2 == nil || card2.Mastery != 60 || card2.Stage != 3 {
		t.Fatalf("更新单词不应重置记忆卡: card=%+v err=%v", card2, err)
	}

	// 从词库删除后，单词不再属于任何词库，释义和记忆卡一并删除。
	if err := st.DeleteWordFromLibrary(libID, "resilient"); err != nil {
		t.Fatalf("删除单词失败: %v", err)
	}
	items, err = st.ListWordsByLibrary(libID)
	if err != nil {
		t.Fatalf("删除后列出单词失败: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("删除后词库应为空: %+v", items)
	}
	card, err = st.GetCard("resilient")
	if err != nil || card != nil {
		t.Fatalf("删除后记忆卡应不存在: card=%v err=%v", card, err)
	}
}
