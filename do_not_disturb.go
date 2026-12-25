package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"pet-vocab/internal/logging"
	"pet-vocab/internal/platform"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	dndSettingKey   = "do_not_disturb"
	dndPollInterval = time.Second
)

func boolSetting(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "on", "yes":
		return true
	default:
		return false
	}
}

func (a *App) readManualDND() (bool, error) {
	if a.store == nil {
		return false, nil
	}
	value, err := a.store.GetSetting(dndSettingKey)
	if err != nil {
		return false, err
	}
	return boolSetting(value), nil
}

func (a *App) isDNDActive() bool {
	a.dndMu.Lock()
	defer a.dndMu.Unlock()
	return a.dndActive
}

func (a *App) dndStatus() (manual, game, active bool) {
	a.dndMu.Lock()
	defer a.dndMu.Unlock()
	return a.manualDND, a.gameRunning, a.dndActive
}

// refreshDNDState 从设置库读取手动开关并检测游戏，然后应用实际的勿扰状态。
func (a *App) refreshDNDState() {
	manual, err := a.readManualDND()
	if err != nil {
		logging.Warnf("读取勿扰模式设置失败: %v", err)
		return
	}
	game, err := platform.IsGameRunning()
	if err != nil {
		logging.Warnf("检测游戏进程失败: %v", err)
	}
	a.applyDNDState(manual, game)
}

func (a *App) applyDNDState(manual, game bool) {
	active := manual || game
	a.dndMu.Lock()
	changed := a.manualDND != manual || a.gameRunning != game || a.dndActive != active
	a.manualDND = manual
	a.gameRunning = game
	a.dndActive = active
	a.dndMu.Unlock()
	if !changed || a.settingsOnly {
		return
	}

	platform.SetDNDMenuState(active, game)
	platform.SetDoNotDisturb(platform.MainWindowHandle(), active)
	if active {
		// 开启勿扰时收起当前答题卡；未完成的单词保持到期状态，关闭勿扰后会重新进入待复习。
		a.mu.Lock()
		hadSession := a.session != nil
		a.session = nil
		a.mu.Unlock()
		if hadSession && a.ctx != nil {
			runtime.EventsEmit(a.ctx, "quiz:cancel")
		}
		logging.Infof("勿扰模式已开启（手动=%v，检测到游戏=%v）", manual, game)
		return
	}
	logging.Infof("勿扰模式已关闭")
}

func (a *App) watchDoNotDisturb(ctx context.Context) {
	if a.settingsOnly {
		return
	}
	ticker := time.NewTicker(dndPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.refreshDNDState()
		}
	}
}

// SetDoNotDisturb 设置用户手动勿扰开关。检测到游戏时仍会保持自动勿扰。
func (a *App) SetDoNotDisturb(enabled bool) error {
	if a.store == nil {
		return fmt.Errorf("数据库尚未就绪")
	}
	value := "0"
	if enabled {
		value = "1"
	}
	if err := a.store.SetSetting(dndSettingKey, value); err != nil {
		logging.Warnf("写入勿扰模式设置失败: %v", err)
		return err
	}
	logging.Infof("用户设置勿扰模式: %v", enabled)
	a.refreshDNDState()
	return nil
}

// toggleDoNotDisturb 供桌宠托盘/右键菜单调用。检测到游戏时自动勿扰期间不可手动关闭。
func (a *App) toggleDoNotDisturb() {
	manual, game, _ := a.dndStatus()
	if game {
		logging.Infof("检测到游戏正在运行，勿扰模式保持自动开启")
		return
	}
	if err := a.SetDoNotDisturb(!manual); err != nil {
		logging.Warnf("切换勿扰模式失败: %v", err)
	}
}
