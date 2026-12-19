package main

import (
	"path/filepath"
	"testing"

	"pet-vocab/internal/scheduler"
	"pet-vocab/internal/storage"
)

func newTestApp(t *testing.T) (*App, *storage.Store) {
	t.Helper()
	st, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	a := &App{
		store: &storeWrap{st},
		cfg:   scheduler.DefaultConfig(),
	}
	return a, st
}

func TestQuizLoop(t *testing.T) {
	a, _ := newTestApp(t)

	// 空词库：没有到期的词，不弹出测验。
	if a.triggerQuiz() {
		t.Fatal("空词库不应触发抽查")
	}

	if err := a.AddWord("apple", "苹果, 苹果公司", "n.", "例句 hello apple"); err != nil {
		t.Fatalf("添加单词失败: %v", err)
	}
	// 新词立即到期，应能弹出。
	if !a.triggerQuiz() {
		t.Fatal("添加新词后应能触发抽查")
	}
	// 上一张卡未完成时不应重复弹出。
	if a.triggerQuiz() {
		t.Fatal("已有未完成测验卡时不应再次触发")
	}

	res := a.SubmitAnswer("苹果")
	if !res.Correct {
		t.Fatalf("答案应判对: %+v", res)
	}
	if a.pending != nil {
		t.Fatal("提交答案后 pending 应清空")
	}
	// 答对后按 SM-2 排到 1 天后，不应立即再考。
	if a.triggerQuiz() {
		t.Fatal("答对后单词应排到之后复习，不应立即到期")
	}
}

func TestDeletePendingWord(t *testing.T) {
	a, _ := newTestApp(t)
	if err := a.AddWord("apple", "苹果", "", ""); err != nil {
		t.Fatalf("添加单词失败: %v", err)
	}
	if !a.triggerQuiz() {
		t.Fatal("应能触发抽查")
	}
	if err := a.DeleteWord("apple"); err != nil {
		t.Fatalf("删除单词失败: %v", err)
	}
	if a.pending != nil {
		t.Fatal("删除正在抽查的单词后应清空 pending")
	}
	items, err := a.ListWords()
	if err != nil || len(items) != 0 {
		t.Fatalf("删除后词库应为空: items=%+v err=%v", items, err)
	}
}

func TestConfigValidationAndPersistence(t *testing.T) {
	a, _ := newTestApp(t)

	if err := a.SetConfig(scheduler.Config{Enabled: true, IntervalMin: 0, ActiveStart: 0, ActiveEnd: 24}); err == nil {
		t.Fatal("间隔为 0 应校验失败")
	}
	if err := a.SetConfig(scheduler.Config{Enabled: true, IntervalMin: 1, ActiveStart: 9, ActiveEnd: 9}); err == nil {
		t.Fatal("活跃起止相同应校验失败")
	}

	cfg := scheduler.Config{
		Enabled: true, IntervalMin: 1, ActiveStart: 0, ActiveEnd: 24, DailyMax: 50,
	}
	if err := a.SetConfig(cfg); err != nil {
		t.Fatalf("保存配置失败: %v", err)
	}

	// 模拟应用重启：重新读取同一个数据库里的配置。
	b := &App{store: a.store}
	got := b.loadConfig()
	if got != cfg {
		t.Fatalf("重载配置 = %+v, want %+v", got, cfg)
	}
}
