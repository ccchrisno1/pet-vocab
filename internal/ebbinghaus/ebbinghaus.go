// Package ebbinghaus 实现内置的艾宾浩斯复习节奏。
//
// 每个单词按固定阶段复习（间隔逐级拉长）：20 分钟、1 小时、1 天、2 天、4 天、
// 7 天、15 天、30 天、60 天。复习计划由软件自动管理，用户不需要配置。
package ebbinghaus

import (
	"math"
	"time"
)

var (
	intervals = []time.Duration{
		20 * time.Minute,
		1 * time.Hour,
		24 * time.Hour,
		2 * 24 * time.Hour,
		4 * 24 * time.Hour,
		7 * 24 * time.Hour,
		15 * 24 * time.Hour,
		30 * 24 * time.Hour,
		60 * 24 * time.Hour,
	}
	labels = []string{
		"20 分钟", "1 小时", "1 天", "2 天", "4 天", "7 天", "15 天", "30 天", "60 天",
	}
)

// StageInfo 是给设置页展示的一个复习阶段。
type StageInfo struct {
	Number   int    `json:"number"`
	Interval string `json:"interval"`
}

// Stages 返回内置复习节奏的全部阶段。
func Stages() []StageInfo {
	out := make([]StageInfo, 0, len(labels))
	for i, label := range labels {
		out = append(out, StageInfo{Number: i + 1, Interval: label})
	}
	return out
}

// IntervalCount 返回复习阶段总数。
func IntervalCount() int { return len(intervals) }

// IntervalAt 返回第 stage 个阶段对应的复习间隔（stage 从 0 开始）。
func IntervalAt(stage int) time.Duration {
	if stage < 0 {
		stage = 0
	}
	if stage >= len(intervals) {
		stage = len(intervals) - 1
	}
	return intervals[stage]
}

// MasteryForStage 把阶段折算成 0-100 的掌握程度，用于旧数据迁移。
func MasteryForStage(stage int) int {
	if stage <= 0 {
		return 0
	}
	if stage >= len(intervals)-1 {
		return 100
	}
	return int(math.Round(float64(stage) * 100 / float64(len(intervals)-1)))
}

// Card 是单个单词的记忆状态。
type Card struct {
	Word       string
	Mastery    int       // 掌握程度 0-100
	Stage      int       // 下一次复习使用的间隔阶段（0 对应 20 分钟）
	DueAt      time.Time // 下次复习时间
	LastReview time.Time // 上次复习时间
	Lapses     int       // 累计答错次数
}

// NewCard 为新录入的单词创建记忆卡：第一个复习点在 20 分钟后。
func NewCard(word string) *Card {
	return &Card{Word: word, DueAt: time.Now().Add(IntervalAt(0))}
}

// Review 根据本次回答的质量更新掌握程度，并按艾宾浩斯阶段安排下次复习。
// quality: 5 完全正确，4 回答正确，3 意思接近，<=2 答错。
// 答错时掌握程度降低，阶段退回上一阶段；已经是第一阶段时保持不变。
func (c *Card) Review(quality int, now time.Time) *Card {
	c.LastReview = now
	if quality >= 3 {
		gain := 15
		switch quality {
		case 5:
			gain = 20
		case 4:
			gain = 15
		case 3:
			gain = 8
		}
		c.Mastery += gain
		if c.Mastery > 100 {
			c.Mastery = 100
		}
		if c.Stage < len(intervals)-1 {
			c.Stage++
		}
	} else {
		c.Mastery -= 20
		if c.Mastery < 0 {
			c.Mastery = 0
		}
		if c.Stage > 0 {
			c.Stage--
		}
		c.Lapses++
	}
	c.DueAt = now.Add(IntervalAt(c.Stage))
	return c
}
