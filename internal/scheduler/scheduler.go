// Package scheduler 负责定期检查是否有到期需要复习的单词。
//
// 复习节奏由每个单词自己的艾宾浩斯阶段决定，所以调度器只需要每 30 秒检查一次；
// 不再有用户可配置的间隔、活跃时段或每日上限。
package scheduler

import (
	"sync"
	"time"

	"pet-vocab/internal/logging"
)

// CheckInterval 是后台检查到期单词的固定间隔。
const CheckInterval = 30 * time.Second

// TriggerFunc 是到点后的触发回调。返回 true 表示确实弹出复习卡。
type TriggerFunc func() bool

// Scheduler 定时触发到期复习组。
type Scheduler struct {
	interval  time.Duration
	mu        sync.Mutex
	triggerMu sync.Mutex
	ticker    *time.Ticker
	stop      chan struct{}
	running   bool
	onTrigger TriggerFunc
}

// New 创建调度器。
func New(onTrigger TriggerFunc) *Scheduler {
	return &Scheduler{interval: CheckInterval, onTrigger: onTrigger}
}

// Start 启动调度循环（后台 goroutine）。
func (s *Scheduler) Start() {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	ticker := time.NewTicker(s.interval)
	stop := make(chan struct{})
	s.ticker = ticker
	s.stop = stop
	s.running = true
	s.mu.Unlock()

	logging.Infof("scheduler: 已启动，每 %s 检查一次到期分组", s.interval)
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

// tryTrigger 尝试弹出下一组到期单词。已有复习组未完成或暂无到期词时回调返回 false。
func (s *Scheduler) tryTrigger() {
	s.triggerMu.Lock()
	defer s.triggerMu.Unlock()

	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	onTrigger := s.onTrigger
	s.mu.Unlock()
	if onTrigger == nil {
		return
	}
	if onTrigger() {
		logging.Infof("scheduler: 已触发一组复习")
	}
}
