package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"pet-vocab/internal/logging"
	"pet-vocab/internal/scheduler"
)

// syncConfigFromStore 检查设置窗口是否保存了新的调度配置，有变化则热更新。
func (a *App) syncConfigFromStore() {
	raw, err := a.store.GetSetting(schedulerConfigKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return
	}
	var cfg scheduler.Config
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil || validateConfig(cfg) != nil {
		return
	}

	a.mu.Lock()
	if a.cfg == cfg {
		a.mu.Unlock()
		return
	}
	a.cfg = cfg
	a.mu.Unlock()

	logging.Infof("检测到设置窗口修改配置，热更新调度: enabled=%v interval=%d分钟 活跃=%d-%d 每日上限=%d",
		cfg.Enabled, cfg.IntervalMin, cfg.ActiveStart, cfg.ActiveEnd, cfg.DailyMax)
	if a.scheduler != nil {
		a.scheduler.UpdateConfig(cfg)
	}
}

// loadConfig 从数据库读取调度配置；读取失败或配置非法时回退默认配置。
func (a *App) loadConfig() scheduler.Config {
	cfg := scheduler.DefaultConfig()
	raw, err := a.store.GetSetting(schedulerConfigKey)
	if err != nil {
		logging.Warnf("读取调度配置失败，使用默认配置: %v", err)
		return cfg
	}
	if strings.TrimSpace(raw) == "" {
		return cfg
	}
	var saved scheduler.Config
	if err := json.Unmarshal([]byte(raw), &saved); err != nil {
		logging.Warnf("解析调度配置失败，使用默认配置: %v", err)
		return cfg
	}
	if err := validateConfig(saved); err != nil {
		logging.Warnf("已保存的调度配置无效（%v），使用默认配置", err)
		return cfg
	}
	logging.Infof("已加载持久化调度配置: enabled=%v interval=%d分钟 活跃=%d-%d 每日上限=%d",
		saved.Enabled, saved.IntervalMin, saved.ActiveStart, saved.ActiveEnd, saved.DailyMax)
	return saved
}

// validateConfig 校验调度配置。
func validateConfig(cfg scheduler.Config) error {
	if cfg.IntervalMin < 1 {
		return fmt.Errorf("抽查间隔至少为 1 分钟")
	}
	if cfg.ActiveStart < 0 || cfg.ActiveStart > 23 {
		return fmt.Errorf("活跃起始小时必须在 0-23 之间")
	}
	if cfg.ActiveEnd < 0 || cfg.ActiveEnd > 24 {
		return fmt.Errorf("活跃结束小时必须在 0-24 之间")
	}
	if cfg.ActiveStart == cfg.ActiveEnd {
		return fmt.Errorf("活跃起始和结束时间不能相同")
	}
	if cfg.DailyMax < 0 {
		return fmt.Errorf("每日上限不能为负数")
	}
	return nil
}

// GetConfig 返回当前调度配置。
func (a *App) GetConfig() scheduler.Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// SetConfig 校验并持久化调度配置，然后热生效。
func (a *App) SetConfig(cfg scheduler.Config) error {
	if err := validateConfig(cfg); err != nil {
		return err
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if err := a.store.SetSetting(schedulerConfigKey, string(raw)); err != nil {
		logging.Warnf("保存调度配置失败: %v", err)
		return fmt.Errorf("保存配置失败: %w", err)
	}

	a.mu.Lock()
	a.cfg = cfg
	a.mu.Unlock()

	if a.scheduler != nil {
		a.scheduler.UpdateConfig(cfg)
	}
	logging.Infof("调度配置已保存: enabled=%v interval=%d分钟 活跃=%d-%d 每日上限=%d",
		cfg.Enabled, cfg.IntervalMin, cfg.ActiveStart, cfg.ActiveEnd, cfg.DailyMax)
	return nil
}
