// Package scheduler 负责"什么时候让宠物冒出来抽查"。
// 支持两种模式：固定间隔（每 N 分钟）和活跃时段限制（只在比如 9:00-22:00 内打扰）。
// 这是"少量、长时间、融入生活"节奏的调度中枢。
package scheduler

import (
	"sync"
	"time"

	"pet-vocab/internal/logging"
)

// Config 调度配置，前端设置页可改，持久化由上层负责。
type Config struct {
	Enabled         bool `json:"enabled"`         // 总开关
	IntervalMin     int  `json:"intervalMin"`     // 抽查间隔（分钟），1 表示每分钟检查一次
	ActiveStart     int  `json:"activeStart"`     // 活跃时段起始小时，如 9
	ActiveEnd       int  `json:"activeEnd"`       // 活跃时段结束小时，如 22（24 表示到当天结束）
	DailyMax        int  `json:"dailyMax"`        // 每天最多抽查次数，0=不限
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

// TriggerFunc 是到点后的触发回调。
// 返回 true 表示确实弹出了一次测验（应计入每日额度）；
// 返回 false 表示本次没有可抽查的词（不消耗每日额度）。
type TriggerFunc func() bool

// Scheduler 定时触发抽查。
type Scheduler struct {
	cfg        Config
	mu         sync.Mutex
	triggerMu  sync.Mutex // 串行化触发判定，避免重启瞬间并发弹出多张卡
	ticker     *time.Ticker
	stop       chan struct{}
	running    bool
	onTrigger  TriggerFunc
	todayCount int
	lastDate   string
}

// New 创建调度器，onTrigger 在到点且满足条件时被调用。
func New(cfg Config, onTrigger TriggerFunc) *Scheduler {
	return &Scheduler{
		cfg:       cfg,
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
	interval := s.cfg.IntervalMin
	if interval < 1 {
		interval = 1
	}
	ticker := time.NewTicker(time.Duration(interval) * time.Minute)
	stop := make(chan struct{})
	s.ticker = ticker
	s.stop = stop
	s.running = true
	s.mu.Unlock()

	logging.Infof("scheduler: 已启动，每 %d 分钟检查一次", interval)
	go s.loop(ticker, stop)
}

// Stop 停止调度。
func (s *Scheduler) Stop() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	s.running = false
	ticker := s.ticker
	stop := s.stop
	s.ticker = nil
	s.stop = nil
	s.mu.Unlock()

	if ticker != nil {
		ticker.Stop()
	}
	if stop != nil {
		close(stop)
	}
	logging.Infof("scheduler: 已停止")
}

// IsRunning 返回调度器是否在运行。
func (s *Scheduler) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// UpdateConfig 热更新配置（无需重启进程）。
func (s *Scheduler) UpdateConfig(cfg Config) {
	s.mu.Lock()
	s.cfg = cfg
	s.mu.Unlock()

	logging.Infof("scheduler: 配置更新 enabled=%v interval=%d分钟 活跃=%d-%d 每日上限=%d",
		cfg.Enabled, cfg.IntervalMin, cfg.ActiveStart, cfg.ActiveEnd, cfg.DailyMax)

	// 重建 ticker（间隔可能变化），并按总开关决定是否运行。
	s.Stop()
	if cfg.Enabled {
		s.Start()
	}
}

func (s *Scheduler) loop(ticker *time.Ticker, stop <-chan struct{}) {
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			s.tryTrigger()
		}
	}
}

// tryTrigger 检查各项条件，满足才真正触发抽查。
// 只有确实弹出测验时才计入每日额度，避免"没有到期词也把额度耗光"。
func (s *Scheduler) tryTrigger() {
	s.triggerMu.Lock()
	defer s.triggerMu.Unlock()

	s.mu.Lock()
	if !s.running || !s.cfg.Enabled {
		s.mu.Unlock()
		return
	}
	cfg := s.cfg
	// 跨天重置计数
	today := time.Now().Format("2006-01-02")
	if today != s.lastDate {
		s.todayCount = 0
		s.lastDate = today
	}
	// 活跃时段判断（支持跨午夜，如 22-6）
	hour := time.Now().Hour()
	if !inActiveHours(hour, cfg.ActiveStart, cfg.ActiveEnd) {
		s.mu.Unlock()
		logging.Debugf("scheduler: 跳过，当前小时 %d 不在活跃时段 %d-%d", hour, cfg.ActiveStart, cfg.ActiveEnd)
		return
	}
	// 每日上限判断
	if cfg.DailyMax > 0 && s.todayCount >= cfg.DailyMax {
		s.mu.Unlock()
		logging.Debugf("scheduler: 跳过，今日抽查已达上限 %d", cfg.DailyMax)
		return
	}
	s.mu.Unlock()

	logging.Debugf("scheduler: 到点检查，尝试触发抽查")
	if s.onTrigger == nil || !s.onTrigger() {
		logging.Debugf("scheduler: 本次未弹出测验卡（无到期单词或已有卡片未完成）")
		return
	}

	s.mu.Lock()
	s.todayCount++
	count := s.todayCount
	s.mu.Unlock()
	logging.Infof("scheduler: 已触发抽查，今日第 %d 次（上限 %d，0=不限）", count, cfg.DailyMax)
}

// inActiveHours 判断当前小时是否落在活跃时段内。
// ActiveEnd=24 表示到当天结束；start > end 时表示跨午夜（例如 22-6）。
func inActiveHours(hour, start, end int) bool {
	if start == end {
		return false
	}
	if start < end {
		return hour >= start && hour < end
	}
	return hour >= start || hour < end
}

// NotifyFullscreen 上层检测到全屏时调用：静默期不计数、不打扰。
// 这里简单处理为"回退本次计数"，让全屏期间不消耗每日额度。
func (s *Scheduler) NotifyFullscreen(isFullscreen bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if isFullscreen && s.cfg.QuietFullscreen && s.todayCount > 0 {
		s.todayCount--
	}
}
