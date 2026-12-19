package storage

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	id, err := st.CreateReviewPlan("自定义测试计划", customCfg, false, nil)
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
	if err := st.UpdateReviewPlan(id, customCfg, nil); err != nil {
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

func int64SlicesEqual(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestReviewPlanLibrariesAndProgress(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	defer st.Close()

	libA, err := st.CreateLibrary("词库A", false, 0)
	if err != nil {
		t.Fatalf("创建词库A失败: %v", err)
	}
	libB, err := st.CreateLibrary("词库B", false, 0)
	if err != nil {
		t.Fatalf("创建词库B失败: %v", err)
	}
	cfg := scheduler.Config{Enabled: true, IntervalMin: 45, ActiveStart: 9, ActiveEnd: 22, DailyMax: 12}

	// 升级兼容：默认计划创建时绑定当时已有的全部词库。
	if err := st.EnsureDefaultReviewPlan(cfg); err != nil {
		t.Fatalf("初始化默认计划失败: %v", err)
	}
	plans, _ := st.ListReviewPlans()
	if len(plans) != 1 || !int64SlicesEqual(plans[0].LibraryIDs, []int64{libA, libB}) {
		t.Fatalf("默认计划应绑定全部词库: %+v", plans)
	}

	addWord := func(libID int64, word string) {
		t.Helper()
		if err := st.UpsertWord(WordEntry{Word: word, Accepted: []string{word + "的释义"}}); err != nil {
			t.Fatalf("写入单词 %s 失败: %v", word, err)
		}
		if err := st.AddWordToLibrary(libID, word); err != nil {
			t.Fatalf("把 %s 加入词库失败: %v", word, err)
		}
	}
	addWord(libA, "apple")
	addWord(libA, "banana")
	addWord(libB, "banana") // banana 同时属于 A、B，进度里只能算一次
	addWord(libB, "cherry")

	customID, err := st.CreateReviewPlan("只复习A和B", cfg, false, []int64{libA, libB})
	if err != nil {
		t.Fatalf("创建绑定多个词库的计划失败: %v", err)
	}
	got, _ := st.GetReviewPlan(customID)
	if got == nil || !int64SlicesEqual(got.LibraryIDs, []int64{libA, libB}) {
		t.Fatalf("新计划绑定词库不符合预期: %+v", got)
	}

	prog, err := st.GetReviewPlanProgress(customID)
	if err != nil {
		t.Fatalf("读取进度失败: %v", err)
	}
	if prog.TotalWords != 3 || prog.DueWords != 3 || prog.ReviewedWords != 0 || prog.MasteredWords != 0 {
		t.Fatalf("初始进度不符合预期: %+v", prog)
	}

	// apple 复习过一次；banana 已连续答对 5 次；两者的下次复习都还没到。
	apple, _ := st.GetCard("apple")
	apple.Repetitions = 1
	apple.DueAt = time.Now().Add(time.Hour)
	if err := st.SaveCard(apple); err != nil {
		t.Fatalf("保存 apple 卡片失败: %v", err)
	}
	banana, _ := st.GetCard("banana")
	banana.Repetitions = 5
	banana.DueAt = time.Now().Add(time.Hour)
	if err := st.SaveCard(banana); err != nil {
		t.Fatalf("保存 banana 卡片失败: %v", err)
	}

	prog, _ = st.GetReviewPlanProgress(customID)
	if prog.TotalWords != 3 || prog.DueWords != 1 || prog.ReviewedWords != 2 || prog.MasteredWords != 1 {
		t.Fatalf("复习后的进度不符合预期: %+v", prog)
	}

	// 同一个词属于多个已绑定词库不会重复计数；只留 libB 后是 banana、cherry。
	if err := st.UpdateReviewPlan(customID, cfg, []int64{libB}); err != nil {
		t.Fatalf("更新绑定词库失败: %v", err)
	}
	got, _ = st.GetReviewPlan(customID)
	if got == nil || !int64SlicesEqual(got.LibraryIDs, []int64{libB}) {
		t.Fatalf("更新后的绑定词库不符合预期: %+v", got)
	}
	prog, _ = st.GetReviewPlanProgress(customID)
	if prog.TotalWords != 2 || prog.DueWords != 1 || prog.ReviewedWords != 1 || prog.MasteredWords != 1 {
		t.Fatalf("更新绑定词库后的进度不符合预期: %+v", prog)
	}

	// 删除词库时，计划的绑定也应被清理。
	if err := st.DeleteLibrary(libB); err != nil {
		t.Fatalf("删除词库B失败: %v", err)
	}
	got, _ = st.GetReviewPlan(customID)
	if got == nil || len(got.LibraryIDs) != 0 {
		t.Fatalf("删除词库后计划不应再绑定该词库: %+v", got)
	}
	prog, _ = st.GetReviewPlanProgress(customID)
	if prog.TotalWords != 0 || prog.DueWords != 0 || prog.ReviewedWords != 0 || prog.MasteredWords != 0 {
		t.Fatalf("无绑定词库时进度应全为 0: %+v", prog)
	}
}

func TestUpdateWordInLibrary(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	defer st.Close()

	libA, err := st.CreateLibrary("词库A", false, 0)
	if err != nil {
		t.Fatalf("创建词库A失败: %v", err)
	}
	libB, err := st.CreateLibrary("词库B", false, 0)
	if err != nil {
		t.Fatalf("创建词库B失败: %v", err)
	}
	if err := st.UpsertWord(WordEntry{Word: "apple", Accepted: []string{"苹果"}, Pos: "n.", Detail: "旧例句"}); err != nil {
		t.Fatalf("写入 apple 失败: %v", err)
	}
	if err := st.AddWordToLibrary(libA, "apple"); err != nil {
		t.Fatalf("加入词库A失败: %v", err)
	}
	if err := st.AddWordToLibrary(libB, "apple"); err != nil {
		t.Fatalf("加入词库B失败: %v", err)
	}
	if err := st.UpsertWord(WordEntry{Word: "banana", Accepted: []string{"香蕉"}}); err != nil {
		t.Fatalf("写入 banana 失败: %v", err)
	}
	if err := st.AddWordToLibrary(libA, "banana"); err != nil {
		t.Fatalf("加入 banana 失败: %v", err)
	}

	// 先做一次复习，确认重命名后记忆进度不丢。
	card, _ := st.GetCard("apple")
	card.Repetitions = 3
	card.DueAt = time.Now().Add(time.Hour)
	if err := st.SaveCard(card); err != nil {
		t.Fatalf("保存 apple 卡片失败: %v", err)
	}

	// 重命名为已存在的单词应失败，原数据保持不变。
	if err := st.UpdateWordInLibrary(libA, "apple", WordEntry{Word: "banana", Accepted: []string{"苹果"}}); err == nil {
		t.Fatal("重命名为已存在的单词应被拒绝")
	}
	if got, _ := st.GetWord("apple"); got == nil || got.Pos != "n." {
		t.Fatalf("失败的重命名不应改动原单词: %+v", got)
	}

	// 只修改释义、词性、详情（单词拼写不变）。
	if err := st.UpdateWordInLibrary(libA, "apple", WordEntry{
		Word: "apple", Accepted: []string{"苹果", "苹果公司"}, Pos: "n./v.", Detail: "新例句",
	}); err != nil {
		t.Fatalf("编辑同名单词失败: %v", err)
	}
	got, _ := st.GetWord("apple")
	if got == nil || got.Pos != "n./v." || got.Detail != "新例句" || strings.Join(got.Accepted, "|") != "苹果|苹果公司" {
		t.Fatalf("编辑后的单词内容不符合预期: %+v", got)
	}

	// 重命名：三个表一起改名，两个词库都能看到新拼写，记忆卡进度保留。
	if err := st.UpdateWordInLibrary(libA, "apple", WordEntry{
		Word: "apples", Accepted: []string{"苹果们", "苹果公司"}, Pos: "n.", Detail: "复数",
	}); err != nil {
		t.Fatalf("重命名单词失败: %v", err)
	}
	if old, _ := st.GetWord("apple"); old != nil {
		t.Fatalf("重命名后旧单词不应存在: %+v", old)
	}
	renamed, _ := st.GetWord("apples")
	if renamed == nil || renamed.Pos != "n." || renamed.Detail != "复数" || strings.Join(renamed.Accepted, "|") != "苹果们|苹果公司" {
		t.Fatalf("重命名后的单词内容不符合预期: %+v", renamed)
	}
	newCard, _ := st.GetCard("apples")
	if newCard == nil || newCard.Repetitions != 3 {
		t.Fatalf("重命名后记忆进度应保留: %+v", newCard)
	}
	if oldCard, _ := st.GetCard("apple"); oldCard != nil {
		t.Fatalf("重命名后旧记忆卡不应存在: %+v", oldCard)
	}
	itemsB, _ := st.ListWordsByLibrary(libB)
	if len(itemsB) != 1 || itemsB[0].Word != "apples" {
		t.Fatalf("其他包含该词的词库也应看到新拼写: %+v", itemsB)
	}

	// 不在当前词库中的单词不能编辑。
	if err := st.UpdateWordInLibrary(libA, "missing", WordEntry{Word: "missing", Accepted: []string{"不存在"}}); err == nil {
		t.Fatal("不在当前词库中的单词应拒绝编辑")
	}
}
