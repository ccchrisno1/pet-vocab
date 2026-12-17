// Package sm2 实现 SM-2 间隔重复算法（SuperMemo 2）。
// 这是本产品"科学记忆"卖点的核心：根据用户对每个单词的回答质量，
// 动态计算该单词下一次应该何时再出现，以及它的记忆牢固度。
//
// 核心概念：
//   - EF (Easiness Factor 容易度因子)：初始 2.5，越低表示这个词对你越难，会被更频繁地抽查
//   - Interval (间隔天数)：距离上次回答后，多久再考一次
//   - Repetitions (连续答对次数)：连续答对会拉长间隔，答错则清零重来
//   - Quality (回答质量 0-5)：本次回答的评分，由判分层根据用户输入换算
package sm2

import (
	"math"
	"time"
)

// 默认常量，可按需调整
const (
	DefaultEasiness = 2.5 // 初始容易度
	MinEasiness     = 1.3 // 容易度下限（SM-2 规定不低于 1.3）
	FirstInterval   = 1   // 第一次答对后间隔 1 天
	SecondInterval  = 6   // 第二次答对后间隔 6 天
)

// Card 是单个单词的记忆状态，持久化到数据库。
type Card struct {
	Word        string    // 单词
	Easiness    float64   // 容易度因子 EF
	Interval    float64   // 当前间隔（天）
	Repetitions int       // 连续答对次数
	DueAt       time.Time // 下次到期时间（到点就该抽查）
	LastReview  time.Time // 上次复习时间
	Lapses      int       // 累计遗忘次数（答错过几次）
	Streak      int       // 当前连续答对（用于前端连击鼓励动画）
}

// NewCard 为一個新加入的生词创建初始记忆卡。
func NewCard(word string) *Card {
	return &Card{
		Word:        word,
		Easiness:    DefaultEasiness,
		Interval:    0,
		Repetitions: 0,
		DueAt:       time.Now(), // 新词立即可考
		Lapses:      0,
		Streak:      0,
	}
}

// 回答质量分级。判分层应把"用户输入"映射到这些等级之一。
const (
	QualityBlackout = 0 // 完全想不起来
	QualityWrong    = 1 // 答错
	QualityHard     = 3 // 勉强对/提示后才对
	QualityGood     = 4 // 答对，稍有犹豫
	QualityEasy     = 5 // 秒答正确
)

// Review 用本次回答质量更新记忆卡，返回更新后的卡片。
// quality < 3 视为"没记住"，间隔重置；>= 3 视为"记住了"，间隔拉长。
func (c *Card) Review(quality int) *Card {
	now := time.Now()
	c.LastReview = now

	if quality < 3 {
		// 没记住：连续次数清零，间隔回到第一轮，容易度下降
		c.Repetitions = 0
		c.Interval = FirstInterval
		c.Streak = 0
		c.Lapses++
	} else {
		// 记住了：连续次数+1，按 SM-2 公式拉长间隔
		if c.Repetitions == 0 {
			c.Interval = FirstInterval
		} else if c.Repetitions == 1 {
			c.Interval = SecondInterval
		} else {
			c.Interval = math.Round(c.Interval * c.Easiness)
		}
		c.Repetitions++
		c.Streak++
	}

	// 更新容易度因子（SM-2 标准公式）
	// EF' = EF + (0.1 - (5-q)*(0.08 + (5-q)*0.02))
	delta := 0.1 - float64(5-quality)*(0.08+float64(5-quality)*0.02)
	c.Easiness += delta
	if c.Easiness < MinEasiness {
		c.Easiness = MinEasiness
	}

	// 计算下次到期时间
	c.DueAt = now.AddDate(0, 0, int(math.Round(c.Interval)))
	return c
}

// IsDue 判断该词现在是否到期该考了。
func (c *Card) IsDue() bool {
	return !c.DueAt.After(time.Now())
}

// MasteryLevel 返回记忆牢固度 0-100，用于前端展示（比如宠物的开心程度、进度条）。
// 综合连续答对次数和容易度因子估算。
func (c *Card) MasteryLevel() int {
	if c.Repetitions == 0 {
		return 0
	}
	// 连续答对越多、容易度越高 => 越牢固
	score := float64(c.Repetitions) * (c.Easiness / DefaultEasiness) * 12
	if score > 100 {
		score = 100
	}
	return int(score)
}
