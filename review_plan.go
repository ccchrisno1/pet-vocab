package main

import (
	"time"

	"pet-vocab/internal/ebbinghaus"
)

// overdueGracePeriod 给定时调度留出宽限，避免每 30 秒检查一次时把刚刚到期的单词
// 当成用户耽误了的过期单词。超过这个时间仍未复习的组才是过期组。
const overdueGracePeriod = time.Minute

// reviewBatch 是一次实际弹出的复习批次。
// 普通批次对应一个按 10 分钟窗口划分的复习组；过期批次可能合并多个过期组。
type reviewBatch struct {
	cards                  []*ebbinghaus.Card
	reviewAt               time.Time
	overdue                bool
	originalReviewAtByWord map[string]time.Time // 过期批次中每个单词原所属组的统一复习时间
}

// reviewPlan 是当前所有单词的分组状态。
type reviewPlan struct {
	overdueBatch   *reviewBatch
	regularBatches []reviewBatch // 未过期的原始组，按统一复习时间正序
}

func (p *reviewPlan) nextReviewBatch() *reviewBatch {
	if p.overdueBatch != nil {
		return p.overdueBatch
	}
	if len(p.regularBatches) == 0 {
		return nil
	}
	return &p.regularBatches[0]
}

// buildReviewPlan 根据当前所有记忆卡的原始 dueAt 分组，并识别出所有过期组。
// 所有过期组的单词会合并成同一个过期批次，立即复习；未来组仍按 10 分钟窗口划分。
func (a *App) buildReviewPlan(now time.Time) (reviewPlan, error) {
	var plan reviewPlan
	if a.store == nil {
		return plan, nil
	}
	groups, err := a.store.ReviewGroups(reviewGroupWindow)
	if err != nil {
		return plan, err
	}
	var overdueCards []*ebbinghaus.Card
	originalReviewAtByWord := make(map[string]time.Time)
	for _, group := range groups {
		if now.After(group.ReviewAt.Add(overdueGracePeriod)) {
			for _, card := range group.Cards {
				overdueCards = append(overdueCards, card)
				originalReviewAtByWord[card.Word] = group.ReviewAt
			}
			continue
		}
		plan.regularBatches = append(plan.regularBatches, reviewBatch{
			cards:    group.Cards,
			reviewAt: group.ReviewAt,
		})
	}
	if len(overdueCards) > 0 {
		plan.overdueBatch = &reviewBatch{
			cards:                  overdueCards,
			reviewAt:               now,
			overdue:                true,
			originalReviewAtByWord: originalReviewAtByWord,
		}
	}
	return plan, nil
}

// nextReviewTimesByWord 返回单词列表中每个单词应展示的“下次复习”时间：
// 普通批次显示原组的统一时间，合并后的过期批次统一显示为现在。
func nextReviewTimesByWord(plan reviewPlan) map[string]int64 {
	out := make(map[string]int64)
	if plan.overdueBatch != nil {
		for _, card := range plan.overdueBatch.cards {
			out[card.Word] = plan.overdueBatch.reviewAt.Unix()
		}
	}
	for _, batch := range plan.regularBatches {
		for _, card := range batch.cards {
			out[card.Word] = batch.reviewAt.Unix()
		}
	}
	return out
}
