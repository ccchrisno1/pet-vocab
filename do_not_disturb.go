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
	doNotDisturbSettingKey   = "do_not_disturb"
	doNotDisturbPollInterval = time.Second
)

type doNotDisturbState struct {
	manualEnabled bool
	gameDetected  bool
	active        bool
}

func parseSettingBool(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "on", "yes":
		return true
	default:
		return false
	}
}

func (a *App) loadManualDoNotDisturbSetting() (bool, error) {
	if a.store == nil {
		return false, nil
	}
	value, err := a.store.GetSetting(doNotDisturbSettingKey)
	if err != nil {
		return false, err
	}
	return parseSettingBool(value), nil
}

func (a *App) currentDoNotDisturbState() doNotDisturbState {
	a.doNotDisturbMu.Lock()
	defer a.doNotDisturbMu.Unlock()
	return a.doNotDisturb
}

func (a *App) isDoNotDisturbActive() bool {
	return a.currentDoNotDisturbState().active
}

func (a *App) detectGameProcess() bool {
	gameDetected, err := platform.IsGameRunning()
	if err != nil {
		logging.Warnf("检测游戏进程失败: %v", err)
	}
	return gameDetected
}

// refreshDoNotDisturbState 从设置库读取手动开关并检测游戏，然后应用实际的勿扰状态。
func (a *App) refreshDoNotDisturbState() {
	manualEnabled, err := a.loadManualDoNotDisturbSetting()
	if err != nil {
		logging.Warnf("读取勿扰模式设置失败: %v", err)
		return
	}
	a.applyDoNotDisturbState(manualEnabled, a.detectGameProcess())
}

func (a *App) applyDoNotDisturbState(manualEnabled, gameDetected bool) {
	nextState := doNotDisturbState{
		manualEnabled: manualEnabled,
		gameDetected:  gameDetected,
		active:        manualEnabled || gameDetected,
	}
	a.doNotDisturbMu.Lock()
	changed := a.doNotDisturb != nextState
	a.doNotDisturb = nextState
	a.doNotDisturbMu.Unlock()
	if !changed || a.settingsOnly {
		return
	}

	platform.SetDoNotDisturbMenuState(nextState.active, nextState.gameDetected)
	platform.SetDoNotDisturb(platform.MainWindowHandle(), nextState.active)
	if nextState.active {
		// 开启勿扰时收起当前答题卡；未完成的单词保持到期状态，关闭勿扰后会重新进入待复习。
		a.mu.Lock()
		hadSession := a.session != nil
		a.session = nil
		a.mu.Unlock()
		if hadSession && a.ctx != nil {
			runtime.EventsEmit(a.ctx, "quiz:cancel")
		}
		logging.Infof("勿扰模式已开启（手动=%v，检测到游戏=%v）",
			nextState.manualEnabled, nextState.gameDetected)
		return
	}
	logging.Infof("勿扰模式已关闭")
}

func (a *App) watchDoNotDisturb(ctx context.Context) {
	if a.settingsOnly {
		return
	}
	ticker := time.NewTicker(doNotDisturbPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.refreshDoNotDisturbState()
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
	if err := a.store.SetSetting(doNotDisturbSettingKey, value); err != nil {
		logging.Warnf("写入勿扰模式设置失败: %v", err)
		return err
	}
	logging.Infof("用户设置勿扰模式: %v", enabled)
	a.refreshDoNotDisturbState()
	return nil
}

// toggleDoNotDisturb 供桌宠托盘/右键菜单调用。检测到游戏时自动勿扰期间不可手动关闭。
func (a *App) toggleDoNotDisturb() {
	state := a.currentDoNotDisturbState()
	if state.gameDetected {
		logging.Infof("检测到游戏正在运行，勿扰模式保持自动开启")
		return
	}
	if err := a.SetDoNotDisturb(!state.manualEnabled); err != nil {
		logging.Warnf("切换勿扰模式失败: %v", err)
	}
}
