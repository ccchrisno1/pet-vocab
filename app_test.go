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
	dataDir := t.TempDir()
	st, err := storage.Open(filepath.Join(dataDir, "test.db"))
	if err != nil {
		t.Fatalf("打开数据库失败: %v", err)
	}
	a := &App{store: st, dataDir: dataDir}
	t.Cleanup(func() {
		a.closeDictionary()
		_ = st.Close()
	})
	return a, st
}

func addTestWord(t *testing.T, a *App, word, accepted string) {
	t.Helper()
	if err := a.store.UpsertWord(storage.WordEntry{Word: word, Accepted: splitCSV(accepted)}); err != nil {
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
		t.Fatal("空单词列表不应触发复习")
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
	if a.session == nil || a.session.overdue {
		t.Fatal("刚到期、仍在调度宽限期内的普通组不应标记为过期")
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

func TestWrongAnswerFallsBackOneStageAndLowersMastery(t *testing.T) {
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
	if card.Mastery != 40 || card.Stage != 2 || card.Lapses != 1 {
		t.Fatalf("答错后应降低掌握程度并退回上一阶段: %+v", card)
	}
	if wait := time.Until(card.DueAt); wait < 23*time.Hour || wait > 25*time.Hour {
		t.Fatalf("退回第 3 阶段后应约 1 天后重考: due=%v", card.DueAt)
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

func TestOverdueGroupsMergeIntoOneImmediateBatch(t *testing.T) {
	a, _ := newTestApp(t)
	for _, word := range []string{"oldest", "middle", "recent", "future-a", "future-b", "future-c"} {
		addTestWord(t, a, word, word+"的释义")
	}
	now := time.Now().Truncate(time.Second)
	setCardDue(t, a.store, "oldest", now.Add(-72*time.Hour))
	setCardDue(t, a.store, "middle", now.Add(-2*time.Hour))
	setCardDue(t, a.store, "recent", now.Add(-10*time.Minute))
	setCardDue(t, a.store, "future-a", now.Add(time.Hour))
	setCardDue(t, a.store, "future-b", now.Add(time.Hour+5*time.Minute))
	setCardDue(t, a.store, "future-c", now.Add(3*time.Hour))

	plan, err := a.buildReviewPlan(now)
	if err != nil {
		t.Fatal(err)
	}
	if plan.overdueBatch == nil || len(plan.overdueBatch.cards) != 3 {
		t.Fatalf("三个不同时间的过期组应合并为一个过期批次: %+v", plan.overdueBatch)
	}
	gotOverdue := make([]string, 0, len(plan.overdueBatch.cards))
	for _, card := range plan.overdueBatch.cards {
		gotOverdue = append(gotOverdue, card.Word)
	}
	if strings.Join(gotOverdue, ",") != "oldest,middle,recent" {
		t.Fatalf("过期批次应按到期时间排序: %v", gotOverdue)
	}
	if !plan.overdueBatch.overdue || !plan.overdueBatch.originalReviewAtByWord["oldest"].Equal(now.Add(-72*time.Hour)) ||
		!plan.overdueBatch.originalReviewAtByWord["recent"].Equal(now.Add(-10*time.Minute)) {
		t.Fatalf("过期批次应保留每个单词原组的统一时间用于计算过期时长: %+v", plan.overdueBatch)
	}
	if len(plan.regularBatches) != 2 || len(plan.regularBatches[0].cards) != 2 ||
		!plan.regularBatches[0].reviewAt.Equal(now.Add(time.Hour)) ||
		!plan.regularBatches[1].reviewAt.Equal(now.Add(3*time.Hour)) {
		t.Fatalf("未过期单词仍应按 10 分钟窗口分组: %+v", plan.regularBatches)
	}

	page, err := a.ListWordsPage("", "all", 1, 50)
	if err != nil {
		t.Fatal(err)
	}
	display := map[string]int64{}
	for _, item := range page.Items {
		display[item.Word] = item.NextReviewDisplay
	}
	if display["oldest"] != display["middle"] || display["middle"] != display["recent"] ||
		display["oldest"] < now.Unix() || display["oldest"] > time.Now().Unix() {
		t.Fatalf("合并后的过期组应统一显示为现在: %+v", display)
	}
	if display["future-a"] != now.Add(time.Hour).Unix() || display["future-b"] != now.Add(time.Hour).Unix() ||
		display["future-c"] != now.Add(3*time.Hour).Unix() {
		t.Fatalf("未来单词应显示各自所在组的统一时间: %+v", display)
	}

	overview, err := a.GetReviewOverview()
	if err != nil {
		t.Fatal(err)
	}
	if overview.DueWords != 3 || overview.NextReviewAt < now.Unix() || overview.NextReviewAt > time.Now().Unix() {
		t.Fatalf("复习计划应显示下一个过期批次的单词数和现在时间: %+v", overview)
	}

	if !a.triggerQuiz() || a.session == nil || !a.session.overdue || len(a.session.cards) != 3 {
		t.Fatalf("应立刻弹出合并后的过期答题卡: %+v", a.session)
	}
	if card := a.currentCard(); card == nil || card.Word != "oldest" {
		t.Fatalf("过期批次第一张卡应为最早到期的单词: %+v", card)
	}
}

func TestFormatOverdueDuration(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{30 * time.Second, "不到 1 分钟"},
		{5 * time.Minute, "5 分钟"},
		{75 * time.Minute, "1 小时 15 分钟"},
		{49 * time.Hour, "2 天 1 小时"},
	}
	for _, c := range cases {
		if got := formatOverdueDuration(c.d); got != c.want {
			t.Fatalf("formatOverdueDuration(%v) = %q, want %q", c.d, got, c.want)
		}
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
	if err := a.store.UpsertWord(storage.WordEntry{Word: "apple", Accepted: []string{"苹果"}, Pos: "n.", Translation: "n. 苹果"}); err != nil {
		t.Fatalf("添加单词失败: %v", err)
	}
	setCardProgress(t, a.store, "apple", 60, 3, time.Now().Add(-time.Second))
	if !a.triggerQuiz() {
		t.Fatal("到期单词应触发复习")
	}

	// 重命名正在复习的单词：更新拼写、释义和详情，并取消当前复习组。
	if err := a.SaveWordForm(WordForm{
		OriginalWord: "apple", Word: "apples", Phonetic: "ˈæplz",
		Translation: "n. 苹果们, 苹果公司", Definition: "n. plural of apple",
		Forms: "复数：apples", Tags: "中考",
	}); err != nil {
		t.Fatalf("编辑单词失败: %v", err)
	}
	if a.currentCard() != nil || a.session != nil {
		t.Fatal("被重命名的单词所在复习组应被取消")
	}
	items := listAllWords(t, a)
	if len(items) != 1 || items[0].Word != "apples" || items[0].Pos != "n." || items[0].Phonetic != "ˈæplz" {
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
	if err := a.SaveWordForm(WordForm{
		OriginalWord: "apples", Word: "apples", Phonetic: "ˈæplz",
		Translation: "n. 苹果, 苹果公司, 苹果树", Definition: "n. updated definition",
		Forms: "复数：apples", Tags: "中考 / 高考",
	}); err != nil {
		t.Fatalf("修改同名单词失败: %v", err)
	}
	if a.currentCard() == nil || a.currentCard().Word != "apples" {
		t.Fatalf("只改释义不应取消当前复习卡: %+v", a.currentCard())
	}
	if res := a.SubmitAnswer("苹果树"); !res.Correct {
		t.Fatalf("应使用更新后的释义判分: %+v", res)
	}
	a.NextQuizWord()

	addTestWord(t, a, "banana", "香蕉")
	if err := a.SaveWordForm(WordForm{
		OriginalWord: "apples", Word: "banana", Translation: "n. 苹果",
	}); err == nil {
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

func TestAddWordAutoFillsFromECDICT(t *testing.T) {
	a, _ := newTestApp(t)
	looked, err := a.LookupWord("  Apple  ")
	if err != nil {
		t.Fatalf("自动查词失败: %v", err)
	}
	if looked.Word != "apple" {
		t.Fatalf("ECDICT 应返回标准拼写 apple: %+v", looked)
	}
	if err := a.SaveWordForm(WordForm{
		Word: looked.Word, Phonetic: looked.Phonetic, Translation: looked.Translation,
		Definition: looked.Definition, Forms: looked.Forms, Tags: looked.Tags,
	}); err != nil {
		t.Fatalf("保存自动查词结果失败: %v", err)
	}
	items := listAllWords(t, a)
	if len(items) != 1 || items[0].Word != "apple" {
		t.Fatalf("应按 ECDICT 词条添加 apple: %+v", items)
	}
	entry := items[0]
	if entry.Pos == "" || !strings.Contains(entry.Pos, "n.") {
		t.Fatalf("应自动填充词性: %+v", entry)
	}
	if entry.Phonetic == "" {
		t.Fatalf("应自动填充音标: %+v", entry)
	}
	if len(entry.Accepted) == 0 || !strings.Contains(strings.Join(entry.Accepted, "|"), "苹果") {
		t.Fatalf("应自动填充中文释义: %+v", entry)
	}
	if !strings.Contains(entry.Detail, "音标") || !strings.Contains(entry.Detail, "英文释义") {
		t.Fatalf("详情应包含音标和英文释义: %q", entry.Detail)
	}
	card, _ := a.store.GetCard("apple")
	if card == nil || card.Mastery != 0 || card.Stage != 0 {
		t.Fatalf("新添加的单词应建立记忆卡并处于初始阶段: %+v", card)
	}
	if wait := time.Until(card.DueAt); wait < 19*time.Minute || wait > 21*time.Minute {
		t.Fatalf("新添加的单词应在约 20 分钟后首次复习: due=%v", card.DueAt)
	}
	// 大小写不同仍然是同一个 ECDICT 词条，不应重复创建。
	upper, err := a.LookupWord("APPLE")
	if err != nil || upper.Word != "apple" {
		t.Fatalf("大写查询应返回同一个 ECDICT 词条: %+v err=%v", upper, err)
	}
	if err := a.SaveWordForm(WordForm{
		Word: upper.Word, Phonetic: upper.Phonetic, Translation: upper.Translation,
		Definition: upper.Definition, Forms: upper.Forms, Tags: upper.Tags,
	}); err != nil {
		t.Fatalf("大写重新添加失败: %v", err)
	}
	if items := listAllWords(t, a); len(items) != 1 {
		t.Fatalf("大小写不同的同一单词不应重复: %+v", items)
	}
	if missing, err := a.LookupWord("zzzz-not-in-dictionary"); err != nil || missing.Word != "" {
		t.Fatalf("ECDICT 未收录的单词应返回空条目: %+v err=%v", missing, err)
	}
}

func TestLookupWordAndSaveWordFormEdits(t *testing.T) {
	a, _ := newTestApp(t)
	entry, err := a.LookupWord("Apple")
	if err != nil {
		t.Fatal(err)
	}
	if entry.Word != "apple" || entry.Phonetic == "" || entry.Translation == "" || entry.Definition == "" || entry.Forms == "" || entry.Tags == "" {
		t.Fatalf("LookupWord 返回的结构化词典内容不符合预期: %+v", entry)
	}
	if !strings.Contains(strings.Join(entry.Accepted, "|"), "苹果") || entry.Pos == "" {
		t.Fatalf("LookupWord 应返回词性和释义: %+v", entry)
	}
	missing, err := a.LookupWord("zzzz-not-in-dictionary")
	if err != nil || missing.Word != "" {
		t.Fatalf("未收录单词 LookupWord 应返回空条目: %+v err=%v", missing, err)
	}

	// 用表单保存用户用铅笔修改过的结构化词典字段。
	if err := a.SaveWordForm(WordForm{
		Word: "apple", Phonetic: entry.Phonetic, Translation: "n. 苹果, 苹果树\nv. 估值",
		Definition: "n. fruit\nv. estimate", Forms: entry.Forms, Tags: "中考",
	}); err != nil {
		t.Fatalf("SaveWordForm 新增失败: %v", err)
	}
	got, _ := a.store.GetWord("apple")
	if got == nil || got.Phonetic != entry.Phonetic || got.Pos != "n. / v." || got.Definition != "n. fruit\nv. estimate" || got.Forms != entry.Forms || got.Tags != "中考" {
		t.Fatalf("保存后的词典字段不符合预期: %+v", got)
	}
	if strings.Join(got.Accepted, "|") != "苹果|苹果树|估值" {
		t.Fatalf("保存后的释义不符合预期: %v", got.Accepted)
	}

	// 编辑时修改音标和释义，掌握进度保留。
	setCardProgress(t, a.store, "apple", 60, 3, time.Now().Add(time.Hour))
	if err := a.SaveWordForm(WordForm{
		OriginalWord: "apple", Word: "apple", Phonetic: "ˈæpəl",
		Translation: "n. 苹果, 苹果公司", Definition: "n. fruit", Forms: "复数：apples", Tags: "中考 / 高考",
	}); err != nil {
		t.Fatalf("SaveWordForm 编辑失败: %v", err)
	}
	got, _ = a.store.GetWord("apple")
	if got == nil || got.Phonetic != "ˈæpəl" || got.Definition != "n. fruit" || strings.Join(got.Accepted, "|") != "苹果|苹果公司" {
		t.Fatalf("编辑后的词典字段不符合预期: %+v", got)
	}
	if card, _ := a.store.GetCard("apple"); card == nil || card.Mastery != 60 || card.Stage != 3 {
		t.Fatalf("编辑后应保留掌握程度: %+v", card)
	}

	// 重命名时保留掌握进度。
	if err := a.SaveWordForm(WordForm{
		OriginalWord: "apple", Word: "apples", Phonetic: "ˈæpəlz",
		Translation: "n. 苹果们", Definition: "plural of apple", Forms: "复数：apples",
	}); err != nil {
		t.Fatalf("SaveWordForm 重命名失败: %v", err)
	}
	if old, _ := a.store.GetWord("apple"); old != nil {
		t.Fatalf("重命名后旧单词不应存在: %+v", old)
	}
	renamed, _ := a.store.GetWord("apples")
	if renamed == nil || renamed.Phonetic != "ˈæpəlz" || renamed.Detail == "" {
		t.Fatalf("重命名后的词典字段不符合预期: %+v", renamed)
	}
	if card, _ := a.store.GetCard("apples"); card == nil || card.Mastery != 60 || card.Stage != 3 {
		t.Fatalf("重命名后应保留掌握程度: %+v", card)
	}
	if oldCard, _ := a.store.GetCard("apple"); oldCard != nil {
		t.Fatalf("重命名后旧记忆卡不应存在: %+v", oldCard)
	}

	// ECDICT 没收录的词也可以由用户用铅笔补全后保存。
	if err := a.SaveWordForm(WordForm{
		Word: "my-custom-word", Phonetic: "maɪ", Translation: "n. 我的词, 自定义词", Definition: "custom definition",
	}); err != nil {
		t.Fatalf("手动补充单词失败: %v", err)
	}
	if got, _ := a.store.GetWord("my-custom-word"); got == nil || got.Phonetic != "maɪ" || strings.Join(got.Accepted, "|") != "我的词|自定义词" {
		t.Fatalf("手动补充的单词未保存完整: %+v", got)
	}
	if got, _ := a.store.GetCard("my-custom-word"); got == nil {
		t.Fatal("手动补充的单词应建立记忆卡")
	}
}

func TestSaveWordFormAndPOSScopedQuestions(t *testing.T) {
	a, _ := newTestApp(t)
	form := WordForm{
		Word:        "good",
		Phonetic:    "ɡʊd",
		Translation: "n. 善行, 好处, 利益\na. 好的, 优良的, 上等的",
		Definition:  "n. benefit\na. having desirable qualities",
		Forms:       "最高级：best；比较级：better",
		Tags:        "中考 / 高考 / 雅思",
	}
	if err := a.SaveWordForm(form); err != nil {
		t.Fatalf("SaveWordForm 失败: %v", err)
	}
	entry, _ := a.store.GetWord("good")
	if entry == nil {
		t.Fatal("保存后应能读到 good")
	}
	if entry.Pos != "n. / adj." || entry.Forms != form.Forms || entry.Tags != form.Tags {
		t.Fatalf("结构化字段不符合预期: %+v", entry)
	}
	if entry.Detail == "" || !strings.Contains(entry.Detail, "词形变化：最高级：best；比较级：better") {
		t.Fatalf("详情应由结构化字段重新生成: %q", entry.Detail)
	}

	choices := quizChoices(entry)
	if len(choices) != 3 {
		t.Fatalf("good 应有名词、形容词、全部词性三个考察方案: %+v", choices)
	}
	var noun, adj quizScope
	var both []quizScope
	for _, choice := range choices {
		if len(choice) == 1 {
			switch choice[0].Label {
			case "名词":
				noun = choice[0]
			case "形容词":
				adj = choice[0]
			}
		} else if len(choice) == 2 {
			both = choice
		}
	}
	if noun.Label == "" || adj.Label == "" || len(both) != 2 ||
		both[0].Label != "名词" || both[1].Label != "形容词" {
		t.Fatalf("考察方案应为名词、形容词，以及依次名词+形容词: %+v", choices)
	}
	if !containsString(noun.Accepted, "善行") || containsString(noun.Accepted, "好的") {
		t.Fatalf("名词范围只应包含名词释义: %v", noun.Accepted)
	}
	if !containsString(adj.Accepted, "好的") || containsString(adj.Accepted, "善行") {
		t.Fatalf("形容词范围只应包含形容词释义: %v", adj.Accepted)
	}

	// 用一个包含 bad、good 两个单词的复习组验证：
	// good 选择“名词 + 形容词”时，连续回答两个词性问题，但组内仍然只有 2 个单词。
	if err := a.SaveWordForm(WordForm{Word: "bad", Translation: "a. 坏的, 不好的"}); err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(-time.Second).Truncate(time.Second)
	setCardDue(t, a.store, "bad", due)
	setCardDue(t, a.store, "good", due)
	if !a.triggerQuiz() || a.session == nil {
		t.Fatal("应触发 bad、good 的复习组")
	}
	if len(a.session.cards) != 2 {
		t.Fatalf("组内应只有 bad、good 两个单词: %+v", a.session.cards)
	}
	if res := a.SubmitAnswer("坏的"); !res.Correct {
		t.Fatalf("bad 应判对: %+v", res)
	}
	if !a.NextQuizWord() {
		t.Fatal("bad 答完后应进入 good")
	}
	if card := a.currentCard(); card == nil || card.Word != "good" || a.session.index != 1 || len(a.session.cards) != 2 {
		t.Fatalf("应进入组内第 2 个单词 good，总单词数仍为 2: %+v", a.session)
	}

	// 让 good 本次依次考察两个词性：先名词，再形容词。
	a.mu.Lock()
	a.session.prompts = append([]quizScope{}, both...)
	a.session.promptIndex = 0
	a.session.answered = false
	a.mu.Unlock()
	if a.SubmitAnswer("好的").Correct {
		t.Fatal("先考名词时，不应接受形容词释义")
	}
	if !a.NextQuizWord() {
		t.Fatal("答完 good 的名词问题后应继续问同一个单词的形容词问题")
	}
	if card := a.currentCard(); card == nil || card.Word != "good" || a.session.index != 1 || len(a.session.cards) != 2 {
		t.Fatalf("问 good 的第二个词性时，组内单词进度不应增加: %+v", a.session)
	}
	a.mu.Lock()
	prompt := a.currentPromptLocked()
	promptLabel := ""
	promptIndex, promptTotal := 0, 0
	if prompt != nil {
		promptLabel = prompt.Label
		promptIndex = a.session.promptIndex + 1
		promptTotal = len(a.session.prompts)
	}
	a.mu.Unlock()
	if promptLabel != "形容词" || promptIndex != 2 || promptTotal != 2 {
		t.Fatalf("第二个问题应为形容词（词性问题 2/2）: %q %d/%d", promptLabel, promptIndex, promptTotal)
	}
	if res := a.SubmitAnswer("好的"); !res.Correct {
		t.Fatalf("good 的形容词问题应判对: %+v", res)
	}
	if a.NextQuizWord() {
		t.Fatal("good 的两个词性问题答完后，这一组应结束")
	}
	if a.session != nil {
		t.Fatal("结束后的 session 应清空")
	}
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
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
		t.Fatal("空单词列表不应弹出复习")
	}
	if a.session != nil {
		t.Fatal("空单词列表不应创建复习组")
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
	if overview.TotalWords != 2 || overview.DueWords != 1 || overview.MasteredWords != 1 {
		t.Fatalf("复习总览统计不符合预期: %+v", overview)
	}
	if overview.NextReviewAt != due.Unix() || overview.PetName != "Haru" {
		t.Fatalf("下次复习时间或桌宠名字不符合预期: %+v", overview)
	}
}

func TestReviewOverviewCountsNextReviewGroup(t *testing.T) {
	a, _ := newTestApp(t)
	for _, word := range []string{"a", "b", "c"} {
		addTestWord(t, a, word, word+"的释义")
	}
	now := time.Now().Truncate(time.Second)
	setCardDue(t, a.store, "a", now.Add(-2*time.Minute))
	setCardDue(t, a.store, "b", now.Add(-1*time.Minute))
	setCardDue(t, a.store, "c", now.Add(30*time.Minute))
	overview, err := a.GetReviewOverview()
	if err != nil {
		t.Fatal(err)
	}
	if overview.DueWords != 2 || overview.NextReviewAt < now.Unix() || overview.NextReviewAt > time.Now().Unix() {
		t.Fatalf("过期组应合并立即复习并计为待复习数量: %+v", overview)
	}

	// 没有到期词时，预览下一组即将到期的单词数。
	setCardDue(t, a.store, "a", now.Add(time.Hour))
	setCardDue(t, a.store, "b", now.Add(time.Hour+5*time.Minute))
	setCardDue(t, a.store, "c", now.Add(3*time.Hour))
	overview, err = a.GetReviewOverview()
	if err != nil {
		t.Fatal(err)
	}
	if overview.DueWords != 2 || overview.NextReviewAt != now.Add(time.Hour).Unix() {
		t.Fatalf("没有到期词时应显示下一组的时间和数量: %+v", overview)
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

	filters := []struct{ key, word, label string }{
		{"low", "low", "初步掌握"}, {"mid", "mid", "学习中"},
		{"high", "high", "熟悉"}, {"full", "full", "已掌握"},
	}
	for _, tc := range filters {
		got, err := a.ListWordsPage("", tc.key, 1, 50)
		if err != nil || got.Total != 1 || len(got.Items) != 1 || got.Items[0].Word != tc.word ||
			got.Items[0].MasteryLabel != tc.label {
			t.Fatalf("掌握程度筛选 %s 不符合预期: total=%d items=%+v err=%v", tc.key, got.Total, got.Items, err)
		}
	}
	zeroPage, err := a.ListWordsPage("", "zero", 1, 500)
	if err != nil || zeroPage.Total != 56 { // zero 词 + 55 个未复习单词
		t.Fatalf("未开始筛选数量 = %d, want 56 (err=%v)", zeroPage.Total, err)
	}
	if len(zeroPage.Items) == 0 || zeroPage.Items[0].MasteryLabel != "未开始" {
		t.Fatalf("未开始筛选应使用展示枚举: %+v", zeroPage.Items)
	}
	search, err := a.ListWordsPage("word05", "all", 1, 50)
	if err != nil || search.Total != 5 {
		t.Fatalf("搜索匹配数量 = %d, want 5 (err=%v)", search.Total, err)
	}
}

func TestWordListSortsByDueAndUsesDisplayFields(t *testing.T) {
	a, _ := newTestApp(t)
	for _, word := range []string{"early", "middle", "late"} {
		addTestWord(t, a, word, word+"的释义")
	}
	now := time.Now().Truncate(time.Second)
	setCardProgress(t, a.store, "late", 100, 8, now.Add(3*time.Hour))
	setCardProgress(t, a.store, "early", 0, 0, now.Add(time.Hour))
	setCardProgress(t, a.store, "middle", 60, 3, now.Add(time.Hour+5*time.Minute))

	page, err := a.ListWordsPage("", "all", 1, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 3 || page.Items[0].Word != "early" || page.Items[1].Word != "middle" || page.Items[2].Word != "late" {
		t.Fatalf("单词列表应按下次复习时间正序排列: %+v", page.Items)
	}
	wantLabels := []string{"未开始", "学习中", "已掌握"}
	wantMastery := []int{0, 60, 100}
	wantDue := []time.Time{now.Add(time.Hour), now.Add(time.Hour + 5*time.Minute), now.Add(3 * time.Hour)}
	for i, item := range page.Items {
		if item.Mastery != wantMastery[i] || item.MasteryLabel != wantLabels[i] {
			t.Fatalf("第 %d 个单词的掌握程度/展示枚举不符合预期: %+v", i, item)
		}
		if item.DueAt != wantDue[i].Unix() {
			t.Fatalf("原始 dueAt 应保留用于排序计算: got=%d want=%d", item.DueAt, wantDue[i].Unix())
		}
	}

	overview, err := a.GetReviewOverview()
	if err != nil {
		t.Fatal(err)
	}
	wantDisplay := []int64{now.Add(time.Hour).Unix(), now.Add(time.Hour).Unix(), now.Add(3 * time.Hour).Unix()}
	for i, item := range page.Items {
		if item.NextReviewDisplay != wantDisplay[i] {
			t.Fatalf("第 %d 个单词应显示所在组的统一时间: got=%d want=%d", i, item.NextReviewDisplay, wantDisplay[i])
		}
	}
	if overview.NextReviewAt != wantDisplay[0] || overview.DueWords != 2 {
		t.Fatalf("复习计划应显示最早一组的统一时间和组内数量: %+v", overview)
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

func TestAppSettingsExposeVersion(t *testing.T) {
	a, _ := newTestApp(t)
	settings, err := a.GetAppSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings.Version != appVersion {
		t.Fatalf("版本号 = %q, want %q", settings.Version, appVersion)
	}
}

func TestDoNotDisturbBlocksAndCancelsQuiz(t *testing.T) {
	a, _ := newTestApp(t)
	addTestWord(t, a, "apple", "苹果")
	setCardDue(t, a.store, "apple", time.Now().Add(-2*time.Minute).Truncate(time.Second))
	a.applyDoNotDisturbState(true, false)
	defer a.applyDoNotDisturbState(false, false)

	if !a.isDoNotDisturbActive() {
		t.Fatal("手动开启后勿扰模式应为开启")
	}
	if a.triggerQuiz() {
		t.Fatal("勿扰模式开启时不应弹出到点复习")
	}
	if a.StartReview() {
		t.Fatal("勿扰模式开启时不应启动手动复习")
	}

	a.applyDoNotDisturbState(false, false)
	if !a.triggerQuiz() || a.session == nil {
		t.Fatal("关闭勿扰后应恢复复习（过期单词立即弹出）")
	}
	a.applyDoNotDisturbState(false, true)
	if a.session != nil || a.currentCard() != nil {
		t.Fatal("检测到游戏开启勿扰时应收起当前答题卡")
	}
	if !a.isDoNotDisturbActive() {
		t.Fatal("检测到游戏时应自动开启勿扰模式")
	}
}

func TestDoNotDisturbSettingPersists(t *testing.T) {
	a, st := newTestApp(t)
	defer a.applyDoNotDisturbState(false, false)
	if err := a.SetDoNotDisturb(true); err != nil {
		t.Fatal(err)
	}
	if manual, _ := a.loadManualDoNotDisturbSetting(); !manual {
		t.Fatal("开启勿扰后设置库应保存为 true")
	}
	if value, _ := st.GetSetting(doNotDisturbSettingKey); value != "1" {
		t.Fatalf("勿扰设置值 = %q, want 1", value)
	}
	if err := a.SetDoNotDisturb(false); err != nil {
		t.Fatal(err)
	}
	if manual, _ := a.loadManualDoNotDisturbSetting(); manual {
		t.Fatal("关闭勿扰后设置库应保存为 false")
	}
}

func TestSettingsCannotStartReview(t *testing.T) {
	_, st := newTestApp(t)
	settings := &App{store: st, settingsOnly: true}
	if settings.StartReview() {
		t.Fatal("设置进程不应启动复习")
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
