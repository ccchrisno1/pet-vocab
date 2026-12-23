package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"pet-vocab/internal/storage"
)

func newTestApp(t *testing.T) (*App, *storage.Store) {
	t.Helper()
	st, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return &App{store: st}, st
}

func addTestWord(t *testing.T, a *App, word, accepted string) {
	t.Helper()
	if err := a.AddWord(word, accepted, "", ""); err != nil {
		t.Fatalf("添加单词 %s 失败: %v", word, err)
	}
}

func listAllWords(t *testing.T, a *App) []storage.WordItem {
	t.Helper()
	page, err := a.ListWordsPage("", "all", 1, 500)
	if err != nil {
		t.Fatalf("读取单词列表失败: %v", err)
	}
	return page.Items
}

func setCardDue(t *testing.T, st *storage.Store, word string, due time.Time) {
	t.Helper()
	card, err := st.GetCard(word)
	if err != nil || card == nil {
		t.Fatalf("读取 %s 记忆卡失败: card=%v err=%v", word, card, err)
	}
	card.DueAt = due
	if err := st.SaveCard(card); err != nil {
		t.Fatalf("保存 %s 记忆卡失败: %v", word, err)
	}
}

func setCardProgress(t *testing.T, st *storage.Store, word string, mastery, stage int, due time.Time) {
	t.Helper()
	card, err := st.GetCard(word)
	if err != nil || card == nil {
		t.Fatalf("读取 %s 记忆卡失败: card=%v err=%v", word, card, err)
	}
	card.Mastery = mastery
	card.Stage = stage
	card.DueAt = due
	if err := st.SaveCard(card); err != nil {
		t.Fatalf("保存 %s 记忆卡失败: %v", word, err)
	}
}

func TestQuizLoop(t *testing.T) {
	a, _ := newTestApp(t)

	if a.triggerQuiz() {
		t.Fatal("空词库不应触发复习")
	}
	addTestWord(t, a, "apple", "苹果, 苹果公司")
	// 新词首次复习安排在 20 分钟后，不应立即到期。
	if a.triggerQuiz() {
		t.Fatal("新词还没到 20 分钟，不应立即触发")
	}
	setCardDue(t, a.store, "apple", time.Now().Add(-time.Second))
	if !a.triggerQuiz() {
		t.Fatal("到期的单词应能触发复习")
	}
	if card := a.currentCard(); card == nil || card.Word != "apple" {
		t.Fatalf("当前待答卡不符合预期: %+v", card)
	}
	if a.triggerQuiz() {
		t.Fatal("已有进行中的复习组时不应再次触发")
	}

	res := a.SubmitAnswer("苹果")
	if !res.Correct {
		t.Fatalf("答案应判对: %+v", res)
	}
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

	card, _ := a.store.GetCard("apple")
	if card.Mastery != 20 || card.Stage != 1 {
		t.Fatalf("答对后的掌握程度/阶段不符合预期: %+v", card)
	}
	if wait := time.Until(card.DueAt); wait < 59*time.Minute || wait > 61*time.Minute {
		t.Fatalf("第一次答对后应约 1 小时后复习: due=%v", card.DueAt)
	}
	if a.NextQuizWord() {
		t.Fatal("只有一个单词的组，调用 NextQuizWord 应结束复习")
	}
	if a.currentCard() != nil {
		t.Fatal("本组结束后不应还有待答卡")
	}
	if a.triggerQuiz() {
		t.Fatal("答对后该词尚未到期，不应再次触发")
	}
}

func TestWrongAnswerResetsStageAndLowersMastery(t *testing.T) {
	a, _ := newTestApp(t)
	addTestWord(t, a, "apple", "苹果")
	setCardProgress(t, a.store, "apple", 60, 3, time.Now().Add(-time.Second))
	if !a.triggerQuiz() {
		t.Fatal("到期单词应触发复习")
	}
	if res := a.SubmitAnswer("完全不会"); res.Correct {
		t.Fatal("错误答案不应判对")
	}
	card, _ := a.store.GetCard("apple")
	if card.Mastery != 40 || card.Stage != 0 || card.Lapses != 1 {
		t.Fatalf("答错后应降低掌握程度并回到第一阶段: %+v", card)
	}
	if wait := time.Until(card.DueAt); wait < 19*time.Minute || wait > 21*time.Minute {
		t.Fatalf("答错后应在 20 分钟后重考: due=%v", card.DueAt)
	}
	a.NextQuizWord()
}

func TestReviewGroupUsesApproximateDueTimes(t *testing.T) {
	a, _ := newTestApp(t)
	for _, w := range []string{"a", "b", "c", "d"} {
		addTestWord(t, a, w, w+"的释义")
	}
	now := time.Now()
	setCardDue(t, a.store, "a", now.Add(-2*time.Minute))
	setCardDue(t, a.store, "b", now.Add(-1*time.Minute))
	setCardDue(t, a.store, "c", now.Add(5*time.Minute))
	setCardDue(t, a.store, "d", now.Add(30*time.Minute))

	if !a.triggerQuiz() {
		t.Fatal("应触发起始复习组")
	}
	if a.session == nil {
		t.Fatal("应创建复习组")
	}
	got := make([]string, 0, len(a.session.cards))
	for _, card := range a.session.cards {
		got = append(got, card.Word)
	}
	if strings.Join(got, ",") != "a,b,c" {
		t.Fatalf("大致匹配的下次复习时间应归为一组，得到 %v", got)
	}
}

func TestGroupSessionAdvancesAndCompletes(t *testing.T) {
	a, _ := newTestApp(t)
	addTestWord(t, a, "apple", "苹果")
	addTestWord(t, a, "banana", "香蕉")
	due := time.Now().Add(-time.Second)
	setCardDue(t, a.store, "apple", due)
	setCardDue(t, a.store, "banana", due)
	if !a.triggerQuiz() {
		t.Fatal("应触发起始复习组")
	}
	if a.session == nil || len(a.session.cards) != 2 {
		t.Fatalf("应把两个到期单词编成一组: %+v", a.session)
	}
	if !a.SubmitAnswer("苹果").Correct {
		t.Fatal("apple 应判对")
	}
	if !a.NextQuizWord() {
		t.Fatal("组内还有第二个单词，应继续下一个")
	}
	if card := a.currentCard(); card == nil || card.Word != "banana" {
		t.Fatalf("下一个应为 banana，得到 %+v", card)
	}
	if !a.SubmitAnswer("香蕉").Correct {
		t.Fatal("banana 应判对")
	}
	if a.NextQuizWord() {
		t.Fatal("组内最后一个单词答完后应结束本组")
	}
	if a.session != nil {
		t.Fatal("本组结束后应清空 session")
	}
}

func TestSkipCurrentMovesToNextWord(t *testing.T) {
	a, _ := newTestApp(t)
	addTestWord(t, a, "apple", "苹果")
	addTestWord(t, a, "banana", "香蕉")
	due := time.Now().Add(-time.Second)
	setCardDue(t, a.store, "apple", due)
	setCardDue(t, a.store, "banana", due)
	if !a.triggerQuiz() {
		t.Fatal("应触发复习组")
	}
	if !a.SkipCurrent() {
		t.Fatal("跳过后应继续组内下一个单词")
	}
	if card := a.currentCard(); card == nil || card.Word != "banana" {
		t.Fatalf("跳过后应切到 banana，得到 %+v", card)
	}
	skipped, _ := a.store.GetCard("apple")
	if skipped.Mastery != 0 || skipped.Stage != 0 {
		t.Fatalf("跳过不应改变掌握程度或阶段: %+v", skipped)
	}
	if wait := time.Until(skipped.DueAt); wait < 9*time.Minute || wait > 11*time.Minute {
		t.Fatalf("跳过的单词应推迟约 10 分钟: due=%v", skipped.DueAt)
	}
	if a.SkipCurrent() {
		t.Fatal("跳过后应结束这一组")
	}
	if a.session != nil {
		t.Fatal("全部跳过后应清空 session")
	}
}

func TestDeleteCurrentWordCancelsGroup(t *testing.T) {
	a, _ := newTestApp(t)
	addTestWord(t, a, "apple", "苹果")
	setCardDue(t, a.store, "apple", time.Now().Add(-time.Second))
	if !a.triggerQuiz() {
		t.Fatal("应触发复习组")
	}
	if err := a.DeleteWord("apple"); err != nil {
		t.Fatalf("删除单词失败: %v", err)
	}
	if a.currentCard() != nil || a.session != nil {
		t.Fatal("删除复习组中的单词后应取消当前复习组")
	}
	if items := listAllWords(t, a); len(items) != 0 {
		t.Fatalf("删除后单词列表应为空: %+v", items)
	}
}

func TestUpdateWord(t *testing.T) {
	a, _ := newTestApp(t)
	if err := a.AddWord("apple", "苹果", "n.", "旧详情"); err != nil {
		t.Fatalf("添加单词失败: %v", err)
	}
	setCardProgress(t, a.store, "apple", 60, 3, time.Now().Add(-time.Second))
	if !a.triggerQuiz() {
		t.Fatal("到期单词应触发复习")
	}

	// 重命名正在复习的单词：更新拼写、释义和详情，并取消当前复习组。
	if err := a.UpdateWord("apple", "apples", "苹果们, 苹果公司", "n.", "新详情"); err != nil {
		t.Fatalf("编辑单词失败: %v", err)
	}
	if a.currentCard() != nil || a.session != nil {
		t.Fatal("被重命名的单词所在复习组应被取消")
	}
	items := listAllWords(t, a)
	if len(items) != 1 || items[0].Word != "apples" || items[0].Pos != "n." || items[0].Detail != "新详情" {
		t.Fatalf("编辑后的单词内容不符合预期: items=%+v", items)
	}
	if strings.Join(items[0].Accepted, "|") != "苹果们|苹果公司" {
		t.Fatalf("编辑后的释义不符合预期: %+v", items[0].Accepted)
	}
	if items[0].Mastery != 60 || items[0].Stage != 3 {
		t.Fatalf("编辑单词后掌握程度/阶段应保留: %+v", items[0])
	}

	// 只修改释义（拼写不变）不应打断正在进行的复习，判分使用新释义。
	if !a.triggerQuiz() {
		t.Fatal("重命名后的新词应仍可触发复习")
	}
	if err := a.UpdateWord("apples", "apples", "苹果, 苹果公司, 苹果树", "n.", "再次修改"); err != nil {
		t.Fatalf("修改同名单词失败: %v", err)
	}
	if a.currentCard() == nil || a.currentCard().Word != "apples" {
		t.Fatalf("只改释义不应取消当前复习卡: %+v", a.currentCard())
	}
	if res := a.SubmitAnswer("苹果树"); !res.Correct {
		t.Fatalf("应使用更新后的释义判分: %+v", res)
	}
	a.NextQuizWord()

	if err := a.AddWord("banana", "香蕉", "", ""); err != nil {
		t.Fatalf("添加 banana 失败: %v", err)
	}
	if err := a.UpdateWord("apples", "banana", "苹果", "", ""); err == nil {
		t.Fatal("重命名为已存在的单词应失败")
	}
}

func TestGlobalWordCRUD(t *testing.T) {
	a, _ := newTestApp(t)
	addTestWord(t, a, "apple", "苹果")
	addTestWord(t, a, "banana", "香蕉")
	if items := listAllWords(t, a); len(items) != 2 {
		t.Fatalf("全局单词列表应有 2 个单词: %+v", items)
	}
	setCardProgress(t, a.store, "apple", 60, 3, time.Now().Add(time.Hour))
	if err := a.DeleteWord("apple"); err != nil {
		t.Fatalf("删除单词失败: %v", err)
	}
	if got, _ := a.store.GetWord("apple"); got != nil {
		t.Fatal("删除后词典中不应还有该单词")
	}
	if got, _ := a.store.GetCard("apple"); got != nil {
		t.Fatal("删除后不应还有该单词的记忆卡")
	}
	if items := listAllWords(t, a); len(items) != 1 || items[0].Word != "banana" {
		t.Fatalf("删除后的单词列表不符合预期: %+v", items)
	}
}

func TestStartReviewFallsBackToUpcomingGroup(t *testing.T) {
	a, _ := newTestApp(t)
	addTestWord(t, a, "apple", "苹果")
	addTestWord(t, a, "banana", "香蕉")
	if a.triggerQuiz() {
		t.Fatal("新词还没到 20 分钟，不应立即触发")
	}
	if !a.StartReview() {
		t.Fatal("开始复习应能提前复习最近将要到期的一组")
	}
	if a.session == nil || len(a.session.cards) != 2 {
		t.Fatalf("两个新词应属于同一组: %+v", a.session)
	}
	if a.session.cards[0].Word != "apple" {
		t.Fatalf("最早到期的 apple 应排在第一位: %+v", a.session.cards)
	}
}

func TestStartReviewEmptyVocabulary(t *testing.T) {
	a, _ := newTestApp(t)
	if a.StartReview() {
		t.Fatal("空词库不应弹出复习")
	}
	if a.session != nil {
		t.Fatal("空词库不应创建复习组")
	}
}

func TestReviewOverviewAndWordMastery(t *testing.T) {
	a, _ := newTestApp(t)
	addTestWord(t, a, "apple", "苹果")
	addTestWord(t, a, "banana", "香蕉")
	due := time.Now().Add(-time.Second).Truncate(time.Second)
	setCardProgress(t, a.store, "apple", 100, 8, due)
	setCardProgress(t, a.store, "banana", 40, 2, time.Now().Add(time.Hour))

	items := listAllWords(t, a)
	mastery := map[string]int{}
	for _, item := range items {
		mastery[item.Word] = item.Mastery
	}
	if mastery["apple"] != 100 || mastery["banana"] != 40 {
		t.Fatalf("单词列表应返回掌握程度: %+v", mastery)
	}

	overview, err := a.GetReviewOverview()
	if err != nil {
		t.Fatal(err)
	}
	if len(overview.Stages) != 9 || overview.Stages[0].Interval != "20 分钟" || overview.Stages[1].Interval != "1 小时" {
		t.Fatalf("复习阶段不符合预期: %+v", overview.Stages)
	}
	if overview.TotalWords != 2 || overview.DueWords != 1 || overview.MasteredWords != 1 || overview.AverageMastery != 70 {
		t.Fatalf("复习总览统计不符合预期: %+v", overview)
	}
	if overview.NextReviewAt != due.Unix() || overview.PetName != "Haru" {
		t.Fatalf("下次复习时间或桌宠名字不符合预期: %+v", overview)
	}
	if overview.GroupWindowMinutes != 10 || overview.GroupLimit != 10 {
		t.Fatalf("分组参数不符合预期: window=%d limit=%d", overview.GroupWindowMinutes, overview.GroupLimit)
	}
}

func TestWordListPaginationAndMasteryFilters(t *testing.T) {
	a, _ := newTestApp(t)
	for i := 0; i < 55; i++ {
		word := fmt.Sprintf("word%03d", i)
		if err := a.store.UpsertWord(storage.WordEntry{Word: word, Accepted: []string{"释义"}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, w := range []string{"zero", "low", "mid", "high", "full"} {
		if err := a.store.UpsertWord(storage.WordEntry{Word: w, Accepted: []string{"释义"}}); err != nil {
			t.Fatal(err)
		}
	}
	setCardProgress(t, a.store, "zero", 0, 0, time.Now().Add(time.Minute))
	setCardProgress(t, a.store, "low", 20, 1, time.Now().Add(time.Minute))
	setCardProgress(t, a.store, "mid", 60, 3, time.Now().Add(time.Minute))
	setCardProgress(t, a.store, "high", 90, 5, time.Now().Add(time.Minute))
	setCardProgress(t, a.store, "full", 100, 8, time.Now().Add(time.Minute))

	page, err := a.ListWordsPage("", "all", 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if page.PageSize != 50 || page.Total != 60 || page.TotalPages != 2 || page.Page != 1 || len(page.Items) != 50 {
		t.Fatalf("默认分页不符合预期: page=%d size=%d total=%d pages=%d items=%d",
			page.Page, page.PageSize, page.Total, page.TotalPages, len(page.Items))
	}
	page2, err := a.ListWordsPage("", "all", 2, 50)
	if err != nil || page2.Page != 2 || len(page2.Items) != 10 {
		t.Fatalf("第二页不符合预期: page=%d items=%d err=%v", page2.Page, len(page2.Items), err)
	}
	clamped, err := a.ListWordsPage("", "all", 99, 50)
	if err != nil || clamped.Page != 2 || len(clamped.Items) != 10 {
		t.Fatalf("超出范围的页码应回到最后一页: page=%d items=%d err=%v", clamped.Page, len(clamped.Items), err)
	}
	big, err := a.ListWordsPage("", "all", 1, 100)
	if err != nil || big.PageSize != 100 || big.TotalPages != 1 || len(big.Items) != 60 {
		t.Fatalf("100 条/页不符合预期: %+v err=%v", big, err)
	}
	huge, err := a.ListWordsPage("", "all", 1, 500)
	if err != nil || huge.PageSize != 500 || len(huge.Items) != 60 {
		t.Fatalf("500 条/页不符合预期: size=%d items=%d err=%v", huge.PageSize, len(huge.Items), err)
	}
	fallback, err := a.ListWordsPage("", "all", 1, 77)
	if err != nil || fallback.PageSize != 50 {
		t.Fatalf("非法每页数量应回退为 50: size=%d err=%v", fallback.PageSize, err)
	}

	filters := []struct{ key, word string }{
		{"low", "low"}, {"mid", "mid"}, {"high", "high"}, {"full", "full"},
	}
	for _, tc := range filters {
		got, err := a.ListWordsPage("", tc.key, 1, 50)
		if err != nil || got.Total != 1 || len(got.Items) != 1 || got.Items[0].Word != tc.word {
			t.Fatalf("掌握程度筛选 %s 不符合预期: total=%d items=%+v err=%v", tc.key, got.Total, got.Items, err)
		}
	}
	zeroPage, err := a.ListWordsPage("", "zero", 1, 500)
	if err != nil || zeroPage.Total != 56 { // zero 词 + 55 个未复习单词
		t.Fatalf("未开始筛选数量 = %d, want 56 (err=%v)", zeroPage.Total, err)
	}
	search, err := a.ListWordsPage("word05", "all", 1, 50)
	if err != nil || search.Total != 5 {
		t.Fatalf("搜索匹配数量 = %d, want 5 (err=%v)", search.Total, err)
	}
}

func TestResetWordsForRelearning(t *testing.T) {
	a, _ := newTestApp(t)
	addTestWord(t, a, "apple", "苹果")
	addTestWord(t, a, "banana", "香蕉")
	setCardProgress(t, a.store, "apple", 80, 4, time.Now().Add(time.Hour))
	setCardProgress(t, a.store, "banana", 20, 1, time.Now().Add(time.Hour))

	n, err := a.ResetWordsForRelearning([]string{"apple", "missing", "apple"})
	if err != nil || n != 1 {
		t.Fatalf("重置数量 = %d, err=%v", n, err)
	}
	apple, _ := a.store.GetCard("apple")
	if apple.Mastery != 0 || apple.Stage != 0 || apple.Lapses != 0 {
		t.Fatalf("重新学习后掌握程度和阶段应清零: %+v", apple)
	}
	if wait := time.Until(apple.DueAt); wait < 19*time.Minute || wait > 21*time.Minute {
		t.Fatalf("重新学习后应在约 20 分钟后首次复习: due=%v", apple.DueAt)
	}
	banana, _ := a.store.GetCard("banana")
	if banana.Mastery != 20 || banana.Stage != 1 {
		t.Fatalf("未选中的单词不应改变: %+v", banana)
	}

	// 正在复习的单词被重置时，应取消当前复习组，避免旧复习卡继续沿用。
	setCardDue(t, a.store, "apple", time.Now().Add(-time.Second))
	if !a.triggerQuiz() || a.currentCard() == nil {
		t.Fatal("重置后的到期单词应能再次触发复习")
	}
	if _, err := a.ResetWordsForRelearning([]string{"apple"}); err != nil {
		t.Fatal(err)
	}
	if a.currentCard() != nil || a.session != nil {
		t.Fatal("重置正在复习的单词后应取消当前复习组")
	}
}

func TestSettingsCannotStartReviewButCanRequestIt(t *testing.T) {
	_, st := newTestApp(t)
	settings := &App{store: st, settingsOnly: true}
	if settings.StartReview() {
		t.Fatal("设置进程不应启动复习")
	}
	if err := settings.RequestQuiz(); err != nil {
		t.Fatalf("发送手动复习请求失败: %v", err)
	}
	if seq, err := st.GetSetting(manualTriggerKey); err != nil || seq == "" {
		t.Fatalf("手动复习请求未写入: seq=%q err=%v", seq, err)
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
