// Package scheduler 负责"什么时候让宠物冒出来抽查"。
// 支持两种模式：固定间隔（每 N 分钟）和活跃时段限制（只在比如 9:00-22:00 内打扰）。
// 这是"少量、长时间、融入生活"节奏的调度中枢。
package scheduler

import (
	"sync"
	"time"
)

// Config 调度配置，前端设置页可改，持久化由上层负责。
type Config struct {
	Enabled       bool   `json:"enabled"`       // 总开关
	IntervalMin   int    `json:"intervalMin"`   // 抽查间隔（分钟），如 45 表示每45分钟冒一次
	ActiveStart   int    `json:"activeStart"`   // 活跃时段起始小时，如 9
	ActiveEnd     int    `json:"activeEnd"`     // 活跃时段结束小时，如 22
	DailyMax      int    `json:"dailyMax"`      // 每天最多抽查次数，0=不限
	QuietFullscreen bool `json:"quietFullscreen"` // 全屏时静默（上层检测后调用）
}

// DefaultConfig 返回一套温和的默认配置：每45分钟、9点到22点、每天最多12次。
func DefaultConfig() Config {
	return Config{
		Enabled:     true,
		IntervalMin: 45,
		ActiveStart: 9,
		ActiveEnd:   22,
		DailyMax:    12,
	}
}

// Scheduler 定时触发抽查。
type Scheduler struct {
	cfg       Config
	mu        sync.Mutex
	ticker    *time.Ticker
	stop      chan struct{}
	running   bool
	onTrigger func() // 到点回调（上层让它弹卡）
	todayCount int
	lastDate   string
}

// New 创建调度器，onTrigger 在到点且满足条件时被调用。
func New(cfg Config, onTrigger func()) *Scheduler {
	return &Scheduler{
		cfg:       cfg,
		stop:      make(chan struct{}),
		onTrigger: onTrigger,
		lastDate:  time.Now().Format("2006-01-02"),
	}
}

// Start 启动调度循环（后台 goroutine）。
func (s *Scheduler) Start() {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	s.running = true
	s.ticker = time.NewTicker(time.Duration(s.cfg.IntervalMin) * time.Minute)
	s.stop = make(chan struct{})
	s.mu.Unlock()

	go s.loop()
}

// Stop 停止调度。
func (s *Scheduler) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return
	}
	s.running = false
	s.ticker.Stop()
	close(s.stop)
}

// UpdateConfig 热更新配置（无需重启调度）。
func (s *Scheduler) UpdateConfig(cfg Config) {
	s.mu.Lock()
	s.cfg = cfg
	needRestart := s.running
	s.mu.Unlock()

	if needRestart {
		s.Stop()
		s.Start()
	}
}

func (s *Scheduler) loop() {
	for {
		select {
		case <-s.ticker.C:
			s.tryTrigger()
		case <-s.stop:
			return
		}
	}
}

// tryTrigger 检查各项条件，满足才真正触发抽查。
func (s *Scheduler) tryTrigger() {
	s.mu.Lock()
	cfg := s.cfg
	// 跨天重置计数
	today := time.Now().Format("2006-01-02")
	if today != s.lastDate {
		s.todayCount = 0
		s.lastDate = today
	}
	if !cfg.Enabled {
		s.mu.Unlock()
		return
	}
	// 活跃时段判断
	hour := time.Now().Hour()
	if hour < cfg.ActiveStart || hour >= cfg.ActiveEnd {
		s.mu.Unlock()
		return
	}
	// 每日上限判断
	if cfg.DailyMax > 0 && s.todayCount >= cfg.DailyMax {
		s.mu.Unlock()
		return
	}
	s.todayCount++
	s.mu.Unlock()

	// 回调触发（在独立 goroutine 里，避免阻塞 ticker）
	go s.onTrigger()
}

// NotifyFullscreen 上层检测到全屏时调用：静默期不计数、不打扰。
// 这里简单处理为"回退本次计数"，让全屏期间不消耗每日额度。
func (s *Scheduler) NotifyFullscreen(isFullscreen bool) {
	if isFullscreen && s.cfg.QuietFullscreen {
		s.mu.Lock()
		if s.todayCount > 0 {
			s.todayCount--
		}
		s.mu.Unlock()
	}
}
