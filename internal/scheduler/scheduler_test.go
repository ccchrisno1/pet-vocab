package scheduler

import (
	"testing"
	"time"
)

func TestInActiveHours(t *testing.T) {
	cases := []struct {
		hour, start, end int
		want             bool
	}{
		{9, 9, 22, true},
		{21, 9, 22, true},
		{22, 9, 22, false},
		{8, 9, 22, false},
		{23, 22, 6, true},
		{2, 22, 6, true},
		{12, 22, 6, false},
		{23, 0, 24, true},
		{0, 0, 24, true},
		{9, 9, 9, false},
	}
	for _, c := range cases {
		if got := inActiveHours(c.hour, c.start, c.end); got != c.want {
			t.Errorf("inActiveHours(%d, %d, %d) = %v, want %v", c.hour, c.start, c.end, got, c.want)
		}
	}
}

func TestTryTriggerOnlyConsumesQuotaWhenShown(t *testing.T) {
	cfg := Config{
		Enabled:     true,
		IntervalMin: 1,
		ActiveStart: 0,
		ActiveEnd:   24,
		DailyMax:    2,
	}
	calls := 0
	show := false
	s := New(cfg, func() bool {
		calls++
		return show
	})
	// 直接测试触发逻辑，不启动真实 ticker。
	s.mu.Lock()
	s.running = true
	s.mu.Unlock()

	// 没有可抽查的单词：回调被调用，但不消耗每日额度。
	for i := 0; i < 5; i++ {
		s.tryTrigger()
	}
	if calls != 5 {
		t.Fatalf("回调次数 = %d, want 5", calls)
	}
	if s.todayCount != 0 {
		t.Fatalf("没有弹出测验时不应计数，todayCount = %d", s.todayCount)
	}

	// 开始弹出测验：每天最多 2 次，之后不再调用回调。
	show = true
	for i := 0; i < 5; i++ {
		s.tryTrigger()
	}
	if calls != 7 {
		t.Fatalf("达到上限后不应再触发，回调次数 = %d, want 7", calls)
	}
	if s.todayCount != 2 {
		t.Fatalf("todayCount = %d, want 2", s.todayCount)
	}
}

func TestUpdateConfigStartStop(t *testing.T) {
	cfg := Config{Enabled: true, IntervalMin: 1, ActiveStart: 0, ActiveEnd: 24}
	s := New(cfg, func() bool { return false })

	s.UpdateConfig(cfg)
	if !s.IsRunning() {
		t.Fatal("启用配置更新后调度器应在运行")
	}

	disabled := cfg
	disabled.Enabled = false
	s.UpdateConfig(disabled)
	if s.IsRunning() {
		t.Fatal("禁用配置更新后调度器应停止")
	}

	// 重新启用必须能再次启动（修复此前无法从停止态恢复的问题）。
	s.UpdateConfig(cfg)
	if !s.IsRunning() {
		t.Fatal("从禁用恢复启用后调度器应重新运行")
	}
	s.Stop()

	// 简单的跨天重置检查：把 lastDate 改成昨天，再触发一次（回调返回 false 不计数）。
	s.mu.Lock()
	s.lastDate = time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	s.todayCount = 99
	s.running = true
	s.mu.Unlock()
	s.tryTrigger()
	if s.todayCount != 0 {
		t.Fatalf("跨天后 todayCount 应重置为 0，实际 %d", s.todayCount)
	}
}
