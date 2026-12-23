package main

import (
	"time"

	"pet-vocab/internal/ebbinghaus"
	"pet-vocab/internal/logging"
	"pet-vocab/internal/platform"
	"pet-vocab/internal/scoring"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	// 下次复习时间相差不超过 10 分钟的单词视为同一组。
	reviewGroupWindow = 10 * time.Minute
	// 每组最多一起复习的单词数，避免一次弹出太多卡片。
	reviewGroupLimit = 10
	// 当前 Live2D 桌宠的名字，显示在设置页“带你复习的桌宠”里。
	reviewPetName = "Haru"
)

// QuizPayload 推送给前端的一张复习卡。
type QuizPayload struct {
	Word        string `json:"word"`
	Pos         string `json:"pos"`
	Detail      string `json:"detail"`
	Scope       string `json:"scope"`       // 本次提问的词性，例如“名词”或“形容词”
	Index       int    `json:"index"`       // 当前是组内第几个单词（从 1 开始）
	Total       int    `json:"total"`       // 当前组一共几个单词
	PromptIndex int    `json:"promptIndex"` // 当前是这个词的第几个词性问题（从 1 开始）
	PromptTotal int    `json:"promptTotal"` // 当前这个词一共要回答几个词性问题
}

type quizSession struct {
	cards       []*ebbinghaus.Card
	index       int
	prompts     []quizScope // 当前单词本次要依次回答的词性问题
	promptIndex int
	answered    bool
	source      string
}

// ReviewOverview 是设置页“复习计划”展示的内置节奏和整体进度。
type ReviewOverview struct {
	Stages             []ebbinghaus.StageInfo `json:"stages"`
	TotalWords         int                    `json:"totalWords"`
	MasteredWords      int                    `json:"masteredWords"`
	NextReviewAt       int64                  `json:"nextReviewAt"`
	DueWords           int                    `json:"dueWords"`
	AverageMastery     int                    `json:"averageMastery"`
	GroupWindowMinutes int                    `json:"groupWindowMinutes"`
	GroupLimit         int                    `json:"groupLimit"`
	PetName            string                 `json:"petName"`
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
	pos, detail := "", ""
	if entry != nil {
		pos = entry.Pos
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
	a.mu.Unlock()
	if hwnd := platform.MainWindowHandle(); hwnd != 0 {
		platform.ShowPetForQuiz(hwnd)
	}
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "quiz:show", QuizPayload{
			Word: card.Word, Pos: pos, Detail: detail, Scope: prompt.Label,
			Index: index, Total: total, PromptIndex: promptIndex, PromptTotal: promptTotal,
		})
	}
	logging.Infof("%s: 弹出第 %d/%d 个单词 %s（提问范围：%s，词性问题 %d/%d）",
		source, index, total, card.Word, prompt.Label, promptIndex, promptTotal)
	return true
}

// showQuizGroup 把一组单词设为当前复习内容，并弹出第一张卡。
func (a *App) showQuizGroup(cards []*ebbinghaus.Card, source string) bool {
	if a.store == nil || len(cards) == 0 {
		return false
	}
	a.mu.Lock()
	if a.session != nil {
		current := a.currentCardLocked()
		a.mu.Unlock()
		if current != nil {
			logging.Debugf("上一组复习尚未完成（当前单词 %s），本次跳过", current.Word)
		}
		return false
	}
	a.session = &quizSession{cards: cards, source: source}
	a.mu.Unlock()
	return a.emitCurrentQuiz(source)
}

// triggerQuiz 是定时调度器的回调：按下次复习时间找一组到期单词。
func (a *App) triggerQuiz() bool {
	if a.store == nil {
		return false
	}
	if a.currentCard() != nil {
		return false
	}
	cards, err := a.store.NextDueReviewGroup(time.Now(), reviewGroupWindow, reviewGroupLimit)
	if err != nil {
		logging.Warnf("查询到期复习组失败: %v", err)
		return false
	}
	if len(cards) == 0 {
		logging.Debugf("暂无到期复习组")
		return false
	}
	return a.showQuizGroup(cards, "到点复习")
}

// StartReview 手动开始复习（右键菜单“开始复习” / 设置页“立即复习”）。
// 优先选择到期的一组；如果没有到期词，会提前复习最近将要到期的一组。
func (a *App) StartReview() bool {
	if a.settingsOnly || a.store == nil {
		return false
	}
	if a.currentCard() != nil {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "pet:notice", "还有一组单词没复习完哦")
		}
		return false
	}

	cards, err := a.store.NextDueReviewGroup(time.Now(), reviewGroupWindow, reviewGroupLimit)
	if err != nil {
		logging.Warnf("查询到期复习组失败: %v", err)
		return false
	}
	if len(cards) > 0 {
		return a.showQuizGroup(cards, "开始复习")
	}

	cards, err = a.store.NextUpcomingReviewGroup(reviewGroupWindow, reviewGroupLimit)
	if err != nil {
		logging.Warnf("查询待复习组失败: %v", err)
		return false
	}
	if len(cards) == 0 {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "pet:notice", "词库还是空的，先去添加单词吧")
		}
		return false
	}
	logging.Infof("开始复习: 暂无到期单词，提前复习最近的一组（%d 个）", len(cards))
	return a.showQuizGroup(cards, "开始复习（提前）")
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
		Stages:             ebbinghaus.Stages(),
		GroupWindowMinutes: int(reviewGroupWindow.Minutes()),
		GroupLimit:         reviewGroupLimit,
		PetName:            reviewPetName,
	}
	if a.store == nil {
		return overview, nil
	}
	now := time.Now()
	stats, err := a.store.GetCardStats(now)
	if err != nil {
		return overview, err
	}
	overview.TotalWords = stats.TotalWords
	overview.MasteredWords = stats.MasteredWords
	overview.AverageMastery = stats.AverageMastery

	// “待复习单词数”表示下一组需要复习的单词数（与桌宠实际弹出的分组一致），
	// 不是所有已经逾期单词的总数。
	group, err := a.store.NextDueReviewGroup(now, reviewGroupWindow, reviewGroupLimit)
	if err != nil {
		return overview, err
	}
	if len(group) == 0 {
		group, err = a.store.NextUpcomingReviewGroup(reviewGroupWindow, reviewGroupLimit)
		if err != nil {
			return overview, err
		}
	}
	if len(group) > 0 {
		overview.NextReviewAt = group[0].DueAt.Unix()
		overview.DueWords = len(group)
	}
	return overview, nil
}
