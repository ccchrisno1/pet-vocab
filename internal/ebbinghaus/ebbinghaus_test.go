package ebbinghaus

import (
	"testing"
	"time"
)

func TestStages(t *testing.T) {
	stages := Stages()
	if len(stages) != 9 {
		t.Fatalf("阶段数量 = %d, want 9", len(stages))
	}
	if stages[0].Interval != "20 分钟" || stages[1].Interval != "1 小时" || stages[2].Interval != "1 天" {
		t.Fatalf("前几个阶段不符合预期: %+v", stages[:3])
	}
	if IntervalAt(0) != 20*time.Minute || IntervalAt(1) != time.Hour || IntervalAt(2) != 24*time.Hour {
		t.Fatalf("阶段间隔不符合预期")
	}
	if IntervalAt(99) != intervals[len(intervals)-1] || IntervalAt(-1) != intervals[0] {
		t.Fatalf("越界阶段应取最近的合法间隔")
	}
}

func TestNewCardScheduledIn20Minutes(t *testing.T) {
	before := time.Now()
	card := NewCard("apple")
	after := time.Now()
	if card.Mastery != 0 || card.Stage != 0 || card.Lapses != 0 {
		t.Fatalf("新卡初始状态不符合预期: %+v", card)
	}
	if card.DueAt.Before(before.Add(20*time.Minute)) || card.DueAt.After(after.Add(20*time.Minute)) {
		t.Fatalf("新卡应在 20 分钟后复习: due=%v", card.DueAt)
	}
}

func TestReviewUpdatesMasteryAndInterval(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	card := &Card{Word: "apple", DueAt: now.Add(20 * time.Minute)}

	card.Review(5, now)
	if card.Mastery != 20 || card.Stage != 1 || !card.DueAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("完全正确后状态不符合预期: %+v", card)
	}

	now = now.Add(time.Hour)
	card.Review(3, now)
	if card.Mastery != 28 || card.Stage != 2 || !card.DueAt.Equal(now.Add(24*time.Hour)) {
		t.Fatalf("意思接近后状态不符合预期: %+v", card)
	}

	now = now.Add(24 * time.Hour)
	card.Review(1, now)
	if card.Mastery != 8 || card.Stage != 1 || card.Lapses != 1 || !card.DueAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("答错后应退回上一阶段并降低掌握程度: %+v", card)
	}
	// 已经在第一阶段时继续答错，不应退成负数。
	card.Stage = 0
	card.Review(1, now)
	if card.Stage != 0 {
		t.Fatalf("第一阶段答错后 stage 仍应为 0: %+v", card)
	}
}

func TestExactAnswersProgressThroughAllStages(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	card := &Card{Word: "apple"}
	for i := 0; i < IntervalCount(); i++ {
		card.Review(5, now)
		wantStage := i + 1
		if wantStage >= IntervalCount() {
			wantStage = IntervalCount() - 1
		}
		if card.Stage != wantStage {
			t.Fatalf("第 %d 次答对后 stage = %d, want %d", i+1, card.Stage, wantStage)
		}
		if !card.DueAt.Equal(now.Add(IntervalAt(wantStage))) {
			t.Fatalf("第 %d 次答对后 due = %v, want +%v", i+1, card.DueAt, IntervalAt(wantStage))
		}
		now = card.DueAt
	}
	if card.Mastery != 100 {
		t.Fatalf("连续答对后掌握程度 = %d, want 100", card.Mastery)
	}
}
