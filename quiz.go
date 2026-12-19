package main

import (
	"time"

	"pet-vocab/internal/logging"
	"pet-vocab/internal/platform"
	"pet-vocab/internal/scoring"
	"pet-vocab/internal/sm2"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// syncPendingWithStore 如果正在抽查的单词已在设置窗口里被删除，取消本次测验。
func (a *App) syncPendingWithStore() {
	a.mu.Lock()
	card := a.pending
	a.mu.Unlock()
	if card == nil {
		return
	}
	entry, err := a.store.GetWord(card.Word)
	if err != nil || entry != nil {
		return
	}

	if a.cancelPendingQuestion(card.Word) {
		logging.Infof("单词 %s 已在设置窗口中被删除，取消当前测验", card.Word)
	}
}

// cancelPendingQuestion 清除指定单词的待答题并通知前端收起；返回是否确实清除了。
func (a *App) cancelPendingQuestion(word string) bool {
	a.mu.Lock()
	wasPending := a.pending != nil && a.pending.Word == word
	if wasPending {
		a.pending = nil
	}
	a.mu.Unlock()
	if wasPending && a.ctx != nil {
		runtime.EventsEmit(a.ctx, "quiz:cancel")
	}
	return wasPending
}

// QuizPayload 推送给前端的一轮测验数据。
type QuizPayload struct {
	Word   string `json:"word"`
	Pos    string `json:"pos"`
	Detail string `json:"detail"` // 答错时"看详情"用
}

// showQuizCard 把一张记忆卡设为当前待答题，并通知前端弹卡。
// 返回 true 表示确实弹出了测验卡；已有卡片未完成时返回 false。
func (a *App) showQuizCard(card *sm2.Card, dueCount int, source string) bool {
	if a.store == nil || card == nil {
		return false
	}
	a.mu.Lock()
	if a.pending != nil {
		pendingWord := a.pending.Word
		a.mu.Unlock()
		logging.Debugf("上一张测验卡尚未完成（%s），本次跳过", pendingWord)
		return false
	}
	a.pending = card
	a.mu.Unlock()

	entry, err := a.store.GetWord(card.Word)
	if err != nil {
		logging.Warnf("读取单词 %s 失败: %v", card.Word, err)
	}
	pos, detail := "", ""
	if entry != nil {
		pos = entry.Pos
		detail = entry.Detail
	}
	// 如果桌宠吸附在屏幕边缘，先完整显示再弹测验卡。
	if hwnd := platform.MainWindowHandle(); hwnd != 0 {
		platform.ShowPetForQuiz(hwnd)
	}
	// 让前端：宠物跑出来 + 弹测验卡
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "quiz:show", QuizPayload{
			Word: card.Word, Pos: pos, Detail: detail,
		})
	}
	logging.Infof("%s: 弹出单词 %s（当前到期 %d 个）", source, card.Word, dueCount)
	return true
}

// triggerQuiz 是定时调度器的回调：只抽取当前使用中计划所绑定词库里的到期卡。
// 返回 true 表示确实弹出了测验卡；没有到期词、已有卡片未完成或出错时返回 false。
func (a *App) triggerQuiz() bool {
	if a.store == nil {
		return false
	}
	plan, err := a.activeReviewPlan()
	if err != nil {
		logging.Warnf("读取当前复习计划失败: %v", err)
		return false
	}
	if plan == nil {
		logging.Debugf("没有使用中的复习计划，本次跳过")
		return false
	}
	if len(plan.LibraryIDs) == 0 {
		logging.Debugf("复习计划 %q 没有绑定词库，本次跳过", plan.Name)
		return false
	}
	cards, err := a.store.DueCardsForPlan(plan.ID)
	if err != nil {
		logging.Warnf("查询到期单词失败: %v", err)
		return false
	}
	if len(cards) == 0 {
		logging.Debugf("暂无到期单词，本次跳过")
		return false
	}
	return a.showQuizCard(cards[0], len(cards), "到点抽查")
}

// StartReview 手动开始复习（右键菜单“开始复习” / 设置页“立即抽查”）。
// 优先抽取到期单词；如果没有到期词但词库里有单词，则提前复习最近将要到期的那一个，
// 保证用户点击后就能马上开始答题。返回 true 表示已弹出测验卡。
func (a *App) StartReview() bool {
	if a.settingsOnly || a.store == nil {
		return false
	}
	a.mu.Lock()
	pending := a.pending
	a.mu.Unlock()
	if pending != nil {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "pet:notice", "还有一道题没完成哦")
		}
		return false
	}

	plan, err := a.activeReviewPlan()
	if err != nil {
		logging.Warnf("读取当前复习计划失败: %v", err)
		return false
	}
	if plan == nil || len(plan.LibraryIDs) == 0 {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "pet:notice", "当前复习计划还没有绑定词库，请到设置里选择词库")
		}
		return false
	}

	cards, err := a.store.DueCardsForPlan(plan.ID)
	if err != nil {
		logging.Warnf("查询待复习单词失败: %v", err)
		return false
	}
	if len(cards) > 0 {
		return a.showQuizCard(cards[0], len(cards), "开始复习")
	}

	// 没有到期词：提前复习当前计划绑定的词库里最近将要到期的那一个。
	card, err := a.store.NextCardForPlan(plan.ID)
	if err != nil {
		logging.Warnf("查询待复习单词失败: %v", err)
		return false
	}
	if card == nil {
		if a.ctx != nil {
			runtime.EventsEmit(a.ctx, "pet:notice", "当前计划绑定的词库还是空的，先去添加单词吧")
		}
		return false
	}
	logging.Infof("开始复习: 暂无到期单词，提前复习 %s", card.Word)
	return a.showQuizCard(card, 0, "开始复习（提前）")
}

// QuizDismissed 前端在考核完成/关闭测验卡后调用：解除测验保持；
// 如果桌宠吸附在屏幕边缘且鼠标不在附近，就重新缩回边缘。
// 如果此时已有新测验（pending 非空）则不动，避免把新题缩回去。
func (a *App) QuizDismissed() {
	a.mu.Lock()
	pending := a.pending
	a.mu.Unlock()
	if pending != nil {
		return
	}
	if hwnd := platform.MainWindowHandle(); hwnd != 0 {
		platform.HidePetAfterQuiz(hwnd)
	}
}

// SubmitAnswer 前端收到用户输入的释义后调用，返回判分与情感反馈指令。
func (a *App) SubmitAnswer(userInput string) scoring.Result {
	a.mu.Lock()
	card := a.pending
	a.mu.Unlock()

	if card == nil {
		logging.Debugf("SubmitAnswer: 当前没有待判分的单词")
		return scoring.Result{Correct: false, Quality: 0, Matched: ""}
	}

	entry, err := a.store.GetWord(card.Word)
	if err != nil {
		logging.Warnf("读取单词 %s 失败: %v", card.Word, err)
	}
	accepted := []string{}
	if entry != nil {
		accepted = entry.Accepted
	}

	result := scoring.Grade(userInput, accepted)

	// 用质量分更新记忆卡
	card.Review(result.Quality)
	if err := a.store.SaveCard(card); err != nil {
		logging.Warnf("保存单词 %s 的记忆卡失败: %v", card.Word, err)
	}

	// 清空 pending
	a.mu.Lock()
	a.pending = nil
	a.mu.Unlock()

	logging.Infof("判分: word=%s quality=%d correct=%v mastery=%d",
		card.Word, result.Quality, result.Correct, card.MasteryLevel())
	return result
}

// SkipCurrent 用户点"跳过/稍后"，把当前词推迟一会儿再考，不判分。
func (a *App) SkipCurrent() {
	a.mu.Lock()
	card := a.pending
	a.pending = nil
	a.mu.Unlock()
	if card != nil {
		// 推迟 10 分钟再考，不算答错，也不改 SM-2 间隔
		card.DueAt = time.Now().Add(skipPostpone)
		if err := a.store.SaveCard(card); err != nil {
			logging.Warnf("保存单词 %s 的记忆卡失败: %v", card.Word, err)
		}
		logging.Infof("跳过本次抽查: %s（推迟到 %s）", card.Word, card.DueAt.Format("15:04:05"))
	}
}
