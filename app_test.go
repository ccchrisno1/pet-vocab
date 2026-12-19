package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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

func mustCreateTestLibrary(t *testing.T, a *App) int64 {
	t.Helper()
	id, err := a.store.CreateLibrary("测试词库", false, 0)
	if err != nil {
		t.Fatalf("创建测试词库失败: %v", err)
	}
	return id
}

func TestQuizLoop(t *testing.T) {
	a, _ := newTestApp(t)
	libID := mustCreateTestLibrary(t, a)

	// 空词库：没有到期的词，不弹出测验。
	if a.triggerQuiz() {
		t.Fatal("空词库不应触发抽查")
	}

	if err := a.AddWord(libID, "apple", "苹果, 苹果公司", "n.", "例句 hello apple"); err != nil {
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
	// Wails 前端通过 result.correct / result.matched 读取结果，这里确认序列化后的字段名。
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("序列化判分结果失败: %v", err)
	}
	var resultJSON map[string]interface{}
	if err := json.Unmarshal(raw, &resultJSON); err != nil {
		t.Fatalf("解析判分结果失败: %v", err)
	}
	if resultJSON["correct"] != true || resultJSON["matched"] != "苹果" {
		t.Fatalf("判分结果 JSON 字段不符合前端预期: %s", raw)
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
	libID := mustCreateTestLibrary(t, a)
	if err := a.AddWord(libID, "apple", "苹果", "", ""); err != nil {
		t.Fatalf("添加单词失败: %v", err)
	}
	if !a.triggerQuiz() {
		t.Fatal("应能触发抽查")
	}
	if err := a.DeleteWord(libID, "apple"); err != nil {
		t.Fatalf("删除单词失败: %v", err)
	}
	if a.pending != nil {
		t.Fatal("删除正在抽查的单词后应清空 pending")
	}
	items, err := a.ListWords(libID)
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

func TestSettingsProcessSharesConfigWithPet(t *testing.T) {
	pet, st := newTestApp(t)
	settings := &App{store: &storeWrap{st}, settingsOnly: true, cfg: scheduler.DefaultConfig()}

	cfg := scheduler.Config{Enabled: true, IntervalMin: 7, ActiveStart: 1, ActiveEnd: 23, DailyMax: 3}
	if err := settings.SetConfig(cfg); err != nil {
		t.Fatalf("设置窗口保存配置失败: %v", err)
	}
	if pet.cfg == cfg {
		t.Fatal("设置窗口保存后，桌宠进程在轮询前不应自己变配置")
	}
	pet.syncConfigFromStore()
	if pet.cfg != cfg {
		t.Fatalf("桌宠进程同步后配置 = %+v, want %+v", pet.cfg, cfg)
	}

	// 手动抽查请求通过 settings 表传递
	if err := settings.RequestQuiz(); err != nil {
		t.Fatalf("发送手动抽查请求失败: %v", err)
	}
	seq, err := pet.store.GetSetting(manualTriggerKey)
	if err != nil || seq == "" {
		t.Fatalf("手动抽查请求未写入: seq=%q err=%v", seq, err)
	}
}

func TestSettingsChildEnv(t *testing.T) {
	t.Setenv("devserver", "localhost:34115")
	t.Setenv("PETVOCAB_MODE", "pet")
	t.Setenv("PETVOCAB_PARENT_PID", "1")

	env := settingsChildEnv()
	foundMode, foundPID := false, false
	for _, kv := range env {
		parts := strings.SplitN(kv, "=", 2)
		key := strings.ToUpper(parts[0])
		if key == "DEVSERVER" {
			t.Fatalf("子进程环境不应包含 devserver: %q", kv)
		}
		if key == "PETVOCAB_MODE" && len(parts) == 2 && parts[1] == "settings" {
			foundMode = true
		}
		if key == "PETVOCAB_PARENT_PID" && len(parts) == 2 && parts[1] == strconv.Itoa(os.Getpid()) {
			foundPID = true
		}
	}
	if !foundMode || !foundPID {
		t.Fatalf("子进程环境缺少模式或父进程 PID: mode=%v pid=%v", foundMode, foundPID)
	}
}

func TestReviewPlanLifecycle(t *testing.T) {
	a, _ := newTestApp(t)
	if err := a.store.EnsureDefaultReviewPlan(a.cfg); err != nil {
		t.Fatalf("初始化默认复习计划失败: %v", err)
	}
	plans, err := a.ListReviewPlans()
	if err != nil {
		t.Fatalf("列出复习计划失败: %v", err)
	}
	if len(plans) != 1 || plans[0].Name != storage.DefaultReviewPlanName || !plans[0].IsDefault || !plans[0].IsActive {
		t.Fatalf("默认复习计划不符合预期: %+v", plans)
	}
	defaultID := plans[0].ID
	defaultCfg := plans[0].Config

	customCfg := scheduler.Config{Enabled: true, IntervalMin: 15, ActiveStart: 8, ActiveEnd: 23, DailyMax: 8}
	customID, err := a.CreateReviewPlan("考前冲刺计划", customCfg)
	if err != nil {
		t.Fatalf("创建自定义计划失败: %v", err)
	}
	if err := a.ActivateReviewPlan(customID); err != nil {
		t.Fatalf("切换复习计划失败: %v", err)
	}
	if got := a.GetConfig(); got != customCfg {
		t.Fatalf("切换后配置 = %+v, want %+v", got, customCfg)
	}
	plans, _ = a.ListReviewPlans()
	for _, p := range plans {
		if p.ID == customID && !p.IsActive {
			t.Fatal("自定义计划切换后应处于使用中")
		}
		if p.ID == defaultID && p.IsActive {
			t.Fatal("默认计划在切换后不应仍为使用中")
		}
	}

	updatedCfg := customCfg
	updatedCfg.IntervalMin = 20
	if err := a.UpdateReviewPlan(customID, updatedCfg); err != nil {
		t.Fatalf("更新自定义计划失败: %v", err)
	}
	if got := a.GetConfig(); got != updatedCfg {
		t.Fatalf("更新使用中计划后配置 = %+v, want %+v", got, updatedCfg)
	}

	if err := a.DeleteReviewPlan(defaultID); err == nil {
		t.Fatal("默认复习计划不应允许删除")
	}
	if err := a.DeleteReviewPlan(customID); err != nil {
		t.Fatalf("删除自定义计划失败: %v", err)
	}
	// 删除当前使用中的自定义计划后，应自动切回默认计划。
	if got := a.GetConfig(); got != defaultCfg {
		t.Fatalf("删除当前计划后配置 = %+v, want 默认计划 %+v", got, defaultCfg)
	}
}

func TestLibraryLifecycle(t *testing.T) {
	a, _ := newTestApp(t)
	lib1 := mustCreateTestLibrary(t, a)
	if err := a.AddWord(lib1, "apple", "苹果, 苹果公司", "", ""); err != nil {
		t.Fatalf("添加 apple 失败: %v", err)
	}
	if err := a.AddWord(lib1, "banana", "香蕉", "", ""); err != nil {
		t.Fatalf("添加 banana 失败: %v", err)
	}
	libs, err := a.ListLibraries()
	if err != nil {
		t.Fatalf("列出词库失败: %v", err)
	}
	if len(libs) != 1 || libs[0].WordCount != 2 {
		t.Fatalf("词库列表不符合预期: %+v", libs)
	}

	lib2, err := a.AddLibrary("第二词库")
	if err != nil {
		t.Fatalf("新建词库失败: %v", err)
	}
	if err := a.AddWord(lib2, "apple", "苹果", "", ""); err != nil {
		t.Fatalf("向第二词库添加 apple 失败: %v", err)
	}

	// 从第一个词库删除 apple：它还在第二个词库，记忆卡不能被删。
	if err := a.DeleteWord(lib1, "apple"); err != nil {
		t.Fatalf("从第一个词库删除 apple 失败: %v", err)
	}
	items1, _ := a.ListWords(lib1)
	if len(items1) != 1 || items1[0].Word != "banana" {
		t.Fatalf("第一个词库删除后内容不符合预期: %+v", items1)
	}
	items2, _ := a.ListWords(lib2)
	if len(items2) != 1 || items2[0].Word != "apple" {
		t.Fatalf("第二个词库内容不符合预期: %+v", items2)
	}
	if card, _ := a.store.GetCard("apple"); card == nil {
		t.Fatal("apple 仍属于另一个词库时，记忆卡不应被删除")
	}

	// 删除第二个词库后，apple 不再属于任何词库，记忆卡应被清理。
	if err := a.DeleteLibrary(lib2); err != nil {
		t.Fatalf("删除第二词库失败: %v", err)
	}
	if card, _ := a.store.GetCard("apple"); card != nil {
		t.Fatal("apple 不再属于任何词库时，记忆卡应被删除")
	}
}

func TestStartReviewFallsBackToUpcomingCard(t *testing.T) {
	a, _ := newTestApp(t)
	libID := mustCreateTestLibrary(t, a)
	if err := a.AddWord(libID, "apple", "苹果", "", ""); err != nil {
		t.Fatalf("添加单词失败: %v", err)
	}
	if !a.triggerQuiz() {
		t.Fatal("新词应能被定时抽查")
	}
	if res := a.SubmitAnswer("苹果"); !res.Correct {
		t.Fatalf("答案应判对: %+v", res)
	}
	// 答对后今天不再到期。
	if a.triggerQuiz() {
		t.Fatal("答对后不应立即到期")
	}
	// 但“开始复习”应允许提前复习最近将要到期的词。
	if !a.StartReview() {
		t.Fatal("开始复习应能提前抽取未到期的单词")
	}
	if a.pending == nil || a.pending.Word != "apple" {
		t.Fatalf("提前复习应选中 apple, pending=%+v", a.pending)
	}
}

func TestStartReviewEmptyVocabulary(t *testing.T) {
	a, _ := newTestApp(t)
	if a.StartReview() {
		t.Fatal("空词库不应弹出测验")
	}
	if a.pending != nil {
		t.Fatal("空词库不应留下 pending")
	}
}
