package main

import (
	"wordling/internal/logging"
	"wordling/internal/platform"
)

const appVersion = "0.1.0"

// AppSettings 是“软件设置”页需要的应用级设置。
type AppSettings struct {
	Version      string         `json:"version"`
	AutoStart    bool           `json:"autoStart"`
	DoNotDisturb bool           `json:"doNotDisturb"`
	GameDetected bool           `json:"gameDetected"`
	Hotkeys      []HotkeyConfig `json:"hotkeys"`
}

// GetAppSettings 返回版本、开机自启、勿扰模式、游戏检测状态及全局快捷键配置。
func (a *App) GetAppSettings() (AppSettings, error) {
	settings := AppSettings{Version: appVersion}
	if configs, err := a.hotkeyConfigs(); err != nil {
		logging.Warnf("读取全局快捷键配置失败: %v", err)
	} else {
		settings.Hotkeys = configs
	}

	enabled, err := platform.IsAutoStartEnabled()
	if err != nil {
		logging.Warnf("读取开机自启状态失败: %v", err)
		return settings, err
	}
	settings.AutoStart = enabled
	manualEnabled, err := a.loadManualDoNotDisturbSetting()
	if err != nil {
		logging.Warnf("读取勿扰模式设置失败: %v", err)
		return settings, err
	}
	gameDetected := a.detectGameProcess()
	settings.DoNotDisturb = manualEnabled || gameDetected
	settings.GameDetected = gameDetected
	return settings, nil
}

// SetAutoStart 开启或关闭当前用户的 wordling 开机自启。
func (a *App) SetAutoStart(enabled bool) error {
	if err := platform.SetAutoStart(enabled); err != nil {
		logging.Warnf("设置开机自启失败（enabled=%v）: %v", enabled, err)
		return err
	}
	if enabled {
		logging.Infof("已开启 wordling 开机自启")
	} else {
		logging.Infof("已关闭 wordling 开机自启")
	}
	return nil
}
