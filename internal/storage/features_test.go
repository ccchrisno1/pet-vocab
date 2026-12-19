package storage

import (
	"path/filepath"
	"testing"

	"pet-vocab/internal/scheduler"
)

func TestSeedDefaultLibraries(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	defer st.Close()

	// 模拟老版本已有的用户单词：升级后应归入“我的词库”，不能丢。
	if err := st.UpsertWord(WordEntry{Word: "legacy", Accepted: []string{"遗留的"}, Pos: "adj."}); err != nil {
		t.Fatalf("写入旧单词失败: %v", err)
	}
	if err := st.SeedDefaultLibraries(); err != nil {
		t.Fatalf("初始化默认词库失败: %v", err)
	}

	libs, err := st.ListLibraries()
	if err != nil {
		t.Fatalf("列出词库失败: %v", err)
	}
	defaultCount := 0
	hasMine := false
	defaultNames := map[string]int{}
	for _, lib := range libs {
		if lib.IsDefault {
			defaultCount++
			if lib.WordCount != 10 {
				t.Errorf("默认词库 %q 单词数 = %d, want 10", lib.Name, lib.WordCount)
			}
			defaultNames[lib.Name] = lib.WordCount
			items, err := st.ListWordsByLibrary(lib.ID)
			if err != nil || len(items) != 10 {
				t.Errorf("默认词库 %q 列表长度 = %d, err=%v", lib.Name, len(items), err)
			}
		}
		if lib.Name == "我的词库" {
			hasMine = true
			if lib.WordCount != 1 {
				t.Errorf("我的词库单词数 = %d, want 1", lib.WordCount)
			}
			items, _ := st.ListWordsByLibrary(lib.ID)
			if len(items) != 1 || items[0].Word != "legacy" {
				t.Errorf("我的词库内容不符合预期: %+v", items)
			}
		}
	}
	if defaultCount != 2 {
		t.Fatalf("默认词库数量 = %d, want 2; libs=%+v", defaultCount, libs)
	}
	if defaultNames["日常高频词"] != 10 || defaultNames["学术进阶词"] != 10 {
		t.Fatalf("默认词库名称/数量不符合预期: %+v", defaultNames)
	}
	if !hasMine {
		t.Fatal("老用户单词应归入“我的词库”")
	}

	// 幂等：再次调用不会重复塞入单词。
	if err := st.SeedDefaultLibraries(); err != nil {
		t.Fatalf("再次初始化失败: %v", err)
	}
	libs2, _ := st.ListLibraries()
	if len(libs2) != len(libs) {
		t.Fatalf("重复初始化后词库数量变化: %d -> %d", len(libs), len(libs2))
	}
	for _, lib := range libs2 {
		if lib.WordCount != 10 && lib.Name != "我的词库" {
			t.Fatalf("重复初始化后词库 %q 单词数变化: %d", lib.Name, lib.WordCount)
		}
	}

	// 默认词库不允许删除。
	for _, lib := range libs2 {
		if lib.IsDefault {
			if err := st.DeleteLibrary(lib.ID); err == nil {
				t.Fatal("默认词库不应允许删除")
			}
			break
		}
	}
}

func TestReviewPlanStorageAndDefault(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	defer st.Close()

	cfg := scheduler.Config{Enabled: true, IntervalMin: 45, ActiveStart: 9, ActiveEnd: 22, DailyMax: 12}
	if err := st.EnsureDefaultReviewPlan(cfg); err != nil {
		t.Fatalf("初始化默认计划失败: %v", err)
	}
	plans, err := st.ListReviewPlans()
	if err != nil || len(plans) != 1 {
		t.Fatalf("默认计划列表不符合预期: %+v err=%v", plans, err)
	}
	if plans[0].Name != DefaultReviewPlanName || !plans[0].IsDefault || !plans[0].IsActive || plans[0].Config != cfg {
		t.Fatalf("默认计划不符合预期: %+v", plans[0])
	}

	customCfg := cfg
	customCfg.IntervalMin = 10
	id, err := st.CreateReviewPlan("自定义测试计划", customCfg, false)
	if err != nil {
		t.Fatalf("创建计划失败: %v", err)
	}
	if err := st.SetActiveReviewPlan(id); err != nil {
		t.Fatalf("激活计划失败: %v", err)
	}
	plans, _ = st.ListReviewPlans()
	for _, p := range plans {
		if p.ID == id && !p.IsActive {
			t.Fatal("自定义计划应为激活状态")
		}
		if p.ID != id && p.IsActive {
			t.Fatal("同时只能有一个激活计划")
		}
	}

	customCfg.DailyMax = 5
	if err := st.UpdateReviewPlan(id, customCfg); err != nil {
		t.Fatalf("更新计划失败: %v", err)
	}
	got, _ := st.GetReviewPlan(id)
	if got == nil || got.Config != customCfg {
		t.Fatalf("更新后的计划 = %+v", got)
	}

	if err := st.DeleteReviewPlan(plans[0].ID); err == nil {
		t.Fatal("默认计划不应允许删除")
	}
	if err := st.DeleteReviewPlan(id); err != nil {
		t.Fatalf("删除自定义计划失败: %v", err)
	}
	if got, _ := st.GetReviewPlan(id); got != nil {
		t.Fatal("自定义计划删除后不应再存在")
	}
}
