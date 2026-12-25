package main

import (
	"time"

	"pet-vocab/internal/ebbinghaus"
)

// overdueGrace 给定时调度留出宽限，避免每 30 秒检查一次时把刚刚到期的单词
// 当成用户耽误了的过期单词。超过这个时间仍未复习的组才是过期组。
const overdueGrace = time.Minute

// reviewBatch 是一次实际弹出的复习批次。
// 普通批次对应一个按 10 分钟窗口划分的复习组；过期批次可能合并多个过期组。
type reviewBatch struct {
	cards        []*ebbinghaus.Card
	scheduledAt  time.Time
	overdue      bool
	overdueSince map[string]time.Time // 过期批次中每个单词原所属组的统一复习时间
}

// reviewPlan 是当前所有单词的分组状态。
type reviewPlan struct {
	overdue  *reviewBatch
	upcoming []reviewBatch // 未过期的原始组，按统一复习时间正序
}

func (p *reviewPlan) nextBatch() *reviewBatch {
	if p.overdue != nil {
		return p.overdue
	}
	if len(p.upcoming) == 0 {
		return nil
	}
	return &p.upcoming[0]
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
	overdueSince := make(map[string]time.Time)
	for _, group := range groups {
		if now.After(group.ScheduledAt.Add(overdueGrace)) {
			for _, card := range group.Cards {
				overdueCards = append(overdueCards, card)
				overdueSince[card.Word] = group.ScheduledAt
			}
			continue
		}
		plan.upcoming = append(plan.upcoming, reviewBatch{
			cards:       group.Cards,
			scheduledAt: group.ScheduledAt,
		})
	}
	if len(overdueCards) > 0 {
		plan.overdue = &reviewBatch{
			cards:        overdueCards,
			scheduledAt:  now,
			overdue:      true,
			overdueSince: overdueSince,
		}
	}
	return plan, nil
}

// displayTimeForPlan 返回单词列表中每个单词应展示的“下次复习”时间。
// 过期批次已合并为一个立刻复习的组，所以其中的单词统一显示为现在；
// 其余单词显示自己所属原始组的统一复习时间。
func displayTimeForPlan(plan reviewPlan, now time.Time) map[string]int64 {
	out := make(map[string]int64)
	if plan.overdue != nil {
		for _, card := range plan.overdue.cards {
			out[card.Word] = now.Unix()
		}
	}
	for _, batch := range plan.upcoming {
		for _, card := range batch.cards {
			out[card.Word] = batch.scheduledAt.Unix()
		}
	}
	return out
}
