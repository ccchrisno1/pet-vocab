package main

import (
	"fmt"
	"time"

	"wordling/internal/ebbinghaus"
	"wordling/internal/logging"
	"wordling/internal/platform"
	"wordling/internal/scoring"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	// 下次复习时间相差不超过 10 分钟的单词视为同一组。
	reviewGroupWindow = 10 * time.Minute
	// 当前 Live2D 桌宠的名字，显示在设置页“带你复习的桌宠”里。
	reviewPetName = "Haru"
)

// QuizPayload 推送给前端的一张复习卡。
type QuizPayload struct {
	Word           string `json:"word"`
	Phonetic       string `json:"phonetic"`
	Detail         string `json:"detail"`
	Scope          string `json:"scope"`          // 本次提问的词性，例如“名词”或“形容词”
	Index          int    `json:"index"`          // 当前是组内第几个单词（从 1 开始）
	Total          int    `json:"total"`          // 当前组一共几个单词
	PromptIndex    int    `json:"promptIndex"`    // 当前是这个词的第几个词性问题（从 1 开始）
	PromptTotal    int    `json:"promptTotal"`    // 当前这个词一共要回答几个词性问题
	Overdue        bool   `json:"overdue"`        // 当前批次是否为过期补复习
	OverdueSeconds int64  `json:"overdueSeconds"` // 当前单词已经过期了多少秒
	OverdueText    string `json:"overdueText"`    // 当前单词的过期时长展示文本
}

type quizSession struct {
	cards                  []*ebbinghaus.Card
	index                  int
	prompts                []quizScope // 当前单词本次要依次回答的词性问题
	promptIndex            int
	answered               bool
	source                 string
	overdue                bool
	originalReviewAtByWord map[string]time.Time
}

// ReviewOverview 是设置页“复习计划”展示的内置节奏和整体进度。
type ReviewOverview struct {
	Stages        []ebbinghaus.StageInfo `json:"stages"`
	TotalWords    int                    `json:"totalWords"`
	MasteredWords int                    `json:"masteredWords"`
	NextReviewAt  int64                  `json:"nextReviewAt"`
	DueWords      int                    `json:"dueWords"`
	PetName       string                 `json:"petName"`
}

// currentCardLocked 返回当前待答卡；调用前必须持有 a.mu。
func (a *App) currentCardLocked() *ebbinghaus.Card {
	if a.session == nil || a.session.index < 0 || a.session.index >= len(a.session.cards) {
		return nil
	}
	return a.session.cards[a.session.index]
}

func (a *App) currentCard() *ebbinghaus.Card {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.currentCardLocked()
}

// currentPromptLocked 返回当前单词正在考察的词性问题；调用前必须持有 a.mu。
func (a *App) currentPromptLocked() *quizScope {
	if a.session == nil || a.session.promptIndex < 0 || a.session.promptIndex >= len(a.session.prompts) {
		return nil
	}
	return &a.session.prompts[a.session.promptIndex]
}

// emitCurrentQuiz 把当前组内的当前单词推给前端。
func (a *App) emitCurrentQuiz(source string) bool {
	a.mu.Lock()
	if a.session == nil {
		a.mu.Unlock()
		return false
	}
	card := a.currentCardLocked()
	index := a.session.index + 1
	total := len(a.session.cards)
	needsPrompts := len(a.session.prompts) == 0
	a.mu.Unlock()
	if card == nil {
		return false
	}

	entry, err := a.store.GetWord(card.Word)
	if err != nil {
		logging.Warnf("读取单词 %s 失败: %v", card.Word, err)
	}
	phonetic, detail := "", ""
	if entry != nil {
		phonetic = entry.Phonetic
		detail = entry.Detail
	}
	if needsPrompts {
		prompts := chooseQuizPrompts(entry)
		a.mu.Lock()
		if a.session == nil || a.session.index != index-1 {
			a.mu.Unlock()
			return false
		}
		if len(a.session.prompts) == 0 {
			a.session.prompts = prompts
			a.session.promptIndex = 0
		}
		a.mu.Unlock()
	}

	a.mu.Lock()
	if a.session == nil || a.session.index != index-1 ||
		len(a.session.prompts) == 0 || a.session.promptIndex >= len(a.session.prompts) {
		a.mu.Unlock()
		return false
	}
	prompt := a.session.prompts[a.session.promptIndex]
	promptIndex := a.session.promptIndex + 1
	promptTotal := len(a.session.prompts)
	overdue := a.session.overdue
	var originalReviewTime time.Time
	if overdue {
		originalReviewTime = a.session.originalReviewAtByWord[card.Word]
	}
	a.mu.Unlock()
	var overdueSeconds int64
	overdueText := ""
	if overdue && !originalReviewTime.IsZero() {
		elapsed := time.Since(originalReviewTime)
		if elapsed < 0 {
			elapsed = 0
		}
		overdueSeconds = int64(elapsed / time.Second)
		overdueText = formatOverdueDuration(elapsed)
	}
	if hwnd := platform.MainWindowHandle(); hwnd != 0 {
		platform.ShowPetForQuiz(hwnd)
	}
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "quiz:show", QuizPayload{
			Word: card.Word, Phonetic: phonetic, Detail: detail, Scope: prompt.Label,
			Index: index, Total: total, PromptIndex: promptIndex, PromptTotal: promptTotal,
			Overdue: overdue, OverdueSeconds: overdueSeconds, OverdueText: overdueText,
		})
	}
	logging.Infof("%s: 弹出第 %d/%d 个单词 %s（提问范围：%s，词性问题 %d/%d，过期=%v）",
		source, index, total, card.Word, prompt.Label, promptIndex, promptTotal, overdue)
	return true
}

// showReviewBatch 把一次复习批次设为当前复习内容，并弹出第一张卡。
func (a *App) showReviewBatch(batch *reviewBatch, source string) bool {
	if a.store == nil || batch == nil || len(batch.cards) == 0 {
		return false
	}
	a.mu.Lock()
	if a.session != nil || a.quickAddOpen {
		current := a.currentCardLocked()
		quickAddOpen := a.quickAddOpen
		a.mu.Unlock()
		if current != nil {
			logging.Debugf("上一组复习尚未完成（当前单词 %s），本次跳过", current.Word)
		} else if quickAddOpen {
			logging.Debugf("正在快速添加单词，本次跳过复习")
		}
		return false
	}
	a.session = &quizSession{
		cards:                  batch.cards,
		source:                 source,
		overdue:                batch.overdue,
		originalReviewAtByWord: batch.originalReviewAtByWord,
	}
	a.mu.Unlock()
	return a.emitCurrentQuiz(source)
}

// triggerQuiz 是定时调度器的回调：优先立即复习所有已过期组，其次复习到点的普通组。
func (a *App) triggerQuiz() bool {
	if a.store == nil || a.currentCard() != nil {
		return false
	}
	if a.isDoNotDisturbActive() {
		logging.Debugf("勿扰模式已开启，跳过到点复习")
		return false
	}
	if a.isQuickAddOpen() {
		logging.Debugf("正在快速添加单词，跳过到点复习")
		return false
	}
	now := time.Now()
	plan, err := a.buildReviewPlan(now)
	if err != nil {
		logging.Warnf("查询复习分组失败: %v", err)
		return false
	}
	batch := plan.nextReviewBatch()
	if batch == nil {
		logging.Debugf("暂无到期复习组")
		return false
	}
	if !batch.overdue && batch.reviewAt.After(now) {
		return false
	}
	if batch.overdue {
		logging.Infof("发现 %d 个过期单词，合并过期组立即复习", len(batch.cards))
		return a.showReviewBatch(batch, "过期单词复习")
	}
	return a.showReviewBatch(batch, "到点复习")
}

// StartReview 手动开始复习（桌宠右键菜单或托盘菜单的“开始复习”）。
// 有已过期组时立即补复习；否则优先到期组，没有到期词时提前复习最近的一组。
func (a *App) StartReview() bool {
	if a.settingsOnly || a.store == nil {
		return false
	}
	if a.isDoNotDisturbActive() {
		logging.Debugf("勿扰模式已开启，跳过手动复习")
		return false
	}
	if a.isQuickAddOpen() {
		a.emitPetNotice("先完成正在添加的单词，再开始复习")
		return false
	}
	if a.currentCard() != nil {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "pet:notice", "还有一组单词没复习完哦")
		}
		return false
	}

	now := time.Now()
	plan, err := a.buildReviewPlan(now)
	if err != nil {
		logging.Warnf("查询复习分组失败: %v", err)
		return false
	}
	batch := plan.nextReviewBatch()
	if batch == nil {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "pet:notice", "单词列表还是空的，先去添加单词吧")
		}
		return false
	}
	if batch.overdue {
		logging.Infof("开始复习: 发现 %d 个过期单词，立即复习", len(batch.cards))
		return a.showReviewBatch(batch, "开始复习（过期）")
	}
	if batch.reviewAt.After(now) {
		logging.Infof("开始复习: 暂无到期单词，提前复习最近的一组（%d 个）", len(batch.cards))
		return a.showReviewBatch(batch, "开始复习（提前）")
	}
	return a.showReviewBatch(batch, "开始复习")
}

// NextQuizWord 前端的答对反馈播放完后调用：切到组内下一个单词。
// 返回 true 表示已经推送下一张卡；返回 false 表示这一组复习结束。
func (a *App) NextQuizWord() bool {
	a.mu.Lock()
	if a.session == nil {
		a.mu.Unlock()
		return false
	}
	a.session.answered = false
	// 同一个单词选择了多个词性时，先依次问完这个词的各个词性。
	// 这时仍然停留在同一张单词卡上，组内“第 x / y 个单词”的进度不变。
	if a.session.promptIndex+1 < len(a.session.prompts) {
		a.session.promptIndex++
		source := a.session.source
		a.mu.Unlock()
		return a.emitCurrentQuiz(source)
	}
	return a.advanceToNextWordLocked()
}

// advanceToNextWordLocked 跳过当前单词剩余的词性问题，进入组内下一个单词。
func (a *App) advanceToNextWordLocked() bool {
	a.session.index++
	a.session.prompts = nil
	a.session.promptIndex = 0
	a.session.answered = false
	if a.session.index >= len(a.session.cards) {
		a.session = nil
		a.mu.Unlock()
		logging.Infof("本组复习完成")
		return false
	}
	source := a.session.source
	a.mu.Unlock()
	return a.emitCurrentQuiz(source)
}

// QuizDismissed 前端在整组复习完成/关闭后调用：没有进行中的复习时收起桌宠。
func (a *App) QuizDismissed() {
	if a.currentCard() != nil {
		return
	}
	if hwnd := platform.MainWindowHandle(); hwnd != 0 {
		platform.HidePetAfterQuiz(hwnd)
	}
}

// SubmitAnswer 前端收到用户输入的释义后调用，返回判分结果并更新该单词的掌握程度。
func (a *App) SubmitAnswer(userInput string) scoring.Result {
	a.mu.Lock()
	card := a.currentCardLocked()
	prompt := a.currentPromptLocked()
	if card == nil || prompt == nil || a.session.answered {
		a.mu.Unlock()
		logging.Debugf("SubmitAnswer: 当前没有可判分的单词")
		return scoring.Result{Correct: false, Quality: 0, Matched: ""}
	}
	a.session.answered = true
	scope := *prompt
	a.mu.Unlock()

	entry, err := a.store.GetWord(card.Word)
	if err != nil {
		logging.Warnf("读取单词 %s 失败: %v", card.Word, err)
	}
	accepted := []string{}
	if len(scope.Accepted) > 0 {
		accepted = scope.Accepted
	} else if entry != nil {
		accepted = entry.Accepted
	}
	result := scoring.Grade(userInput, accepted)

	card.Review(result.Quality, time.Now())
	if err := a.store.SaveCard(card); err != nil {
		logging.Warnf("保存单词 %s 的记忆卡失败: %v", card.Word, err)
	}
	logging.Infof("判分: word=%s scope=%q quality=%d correct=%v 掌握程度=%d stage=%d",
		card.Word, scope.Label, result.Quality, result.Correct, card.Mastery, card.Stage)
	return result
}

// SkipCurrent 用户点“稍后”：把当前单词推迟 10 分钟，不判分、不改掌握程度，
// 然后继续组内下一个单词。返回 true 表示还有下一个单词。
func (a *App) SkipCurrent() bool {
	a.mu.Lock()
	card := a.currentCardLocked()
	a.mu.Unlock()
	if card == nil {
		return false
	}
	card.DueAt = time.Now().Add(skipPostpone)
	if err := a.store.SaveCard(card); err != nil {
		logging.Warnf("保存单词 %s 的记忆卡失败: %v", card.Word, err)
	}
	logging.Infof("跳过本次复习: %s（推迟到 %s）", card.Word, card.DueAt.Format("15:04:05"))
	a.mu.Lock()
	if a.session == nil {
		a.mu.Unlock()
		return false
	}
	return a.advanceToNextWordLocked()
}

// syncQuizWithStore 如果当前复习组里的单词已在设置窗口被删除或重命名，取消整组复习。
func (a *App) syncQuizWithStore() {
	a.mu.Lock()
	if a.session == nil {
		a.mu.Unlock()
		return
	}
	words := make([]string, 0, len(a.session.cards))
	for _, card := range a.session.cards {
		words = append(words, card.Word)
	}
	a.mu.Unlock()

	missing := false
	for _, word := range words {
		entry, err := a.store.GetWord(word)
		if err == nil && entry == nil {
			missing = true
			break
		}
	}
	if !missing {
		return
	}
	a.mu.Lock()
	hadSession := a.session != nil
	a.session = nil
	a.mu.Unlock()
	if hadSession {
		logging.Infof("复习组中的单词已被删除或重命名，取消当前复习")
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "quiz:cancel")
		}
	}
}

// cancelQuizContainingWord 在单词编辑/删除时调用：若该词在当前复习组中，取消整组。
func (a *App) cancelQuizContainingWord(word string) bool {
	a.mu.Lock()
	if a.session == nil {
		a.mu.Unlock()
		return false
	}
	found := false
	for _, card := range a.session.cards {
		if card.Word == word {
			found = true
			break
		}
	}
	if found {
		a.session = nil
	}
	a.mu.Unlock()
	if found && a.ctx != nil {
		runtime.EventsEmit(a.ctx, "quiz:cancel")
	}
	return found
}

// GetReviewOverview 返回设置页“复习计划”所需的内置节奏和整体进度。
func (a *App) GetReviewOverview() (ReviewOverview, error) {
	overview := ReviewOverview{
		Stages:  ebbinghaus.Stages(),
		PetName: reviewPetName,
	}
	if a.store == nil {
		return overview, nil
	}
	now := time.Now()
	stats, err := a.store.GetCardStats()
	if err != nil {
		return overview, err
	}
	overview.TotalWords = stats.TotalWords
	overview.MasteredWords = stats.MasteredWords

	// “待复习单词数”表示下一组需要复习的单词数（与桌宠实际弹出的分组一致），
	// 不是所有已经逾期单词的总数。
	plan, err := a.buildReviewPlan(now)
	if err != nil {
		return overview, err
	}
	if batch := plan.nextReviewBatch(); batch != nil {
		overview.NextReviewAt = batch.reviewAt.Unix()
		overview.DueWords = len(batch.cards)
	}
	return overview, nil
}

// formatOverdueDuration 把过期时长格式化成答题卡上的简短中文。
func formatOverdueDuration(d time.Duration) string {
	if d < time.Minute {
		return "不到 1 分钟"
	}
	minutes := int(d / time.Minute)
	if minutes < 60 {
		return fmt.Sprintf("%d 分钟", minutes)
	}
	hours := minutes / 60
	remainMinutes := minutes % 60
	if hours < 24 {
		if remainMinutes > 0 {
			return fmt.Sprintf("%d 小时 %d 分钟", hours, remainMinutes)
		}
		return fmt.Sprintf("%d 小时", hours)
	}
	days := hours / 24
	remainHours := hours % 24
	if remainHours > 0 {
		return fmt.Sprintf("%d 天 %d 小时", days, remainHours)
	}
	return fmt.Sprintf("%d 天", days)
}
