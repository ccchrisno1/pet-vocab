package main

import (
	"pet-vocab/internal/logging"
	"pet-vocab/internal/platform"
)

const appVersion = "0.1.0"

// AppSettings 是“软件设置”页需要的应用级设置。
type AppSettings struct {
	Version   string `json:"version"`
	AutoStart bool   `json:"autoStart"`
}

// GetAppSettings 返回当前版本和当前用户的开机自启状态。
func (a *App) GetAppSettings() (AppSettings, error) {
	enabled, err := platform.IsAutoStartEnabled()
	if err != nil {
		logging.Warnf("读取开机自启状态失败: %v", err)
		return AppSettings{Version: appVersion}, err
	}
	return AppSettings{Version: appVersion, AutoStart: enabled}, nil
}

// SetAutoStart 开启或关闭当前用户的 PetVocab 开机自启。
func (a *App) SetAutoStart(enabled bool) error {
	if err := platform.SetAutoStart(enabled); err != nil {
		logging.Warnf("设置开机自启失败（enabled=%v）: %v", enabled, err)
		return err
	}
	if enabled {
		logging.Infof("已开启 PetVocab 开机自启")
	} else {
		logging.Infof("已关闭 PetVocab 开机自启")
	}
	return nil
}
