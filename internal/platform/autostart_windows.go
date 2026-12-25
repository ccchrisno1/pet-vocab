//go:build windows

package platform

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	autoStartRunKey    = `Software\Microsoft\Windows\CurrentVersion\Run`
	AutoStartValueName = "PetVocab"
)

// IsAutoStartEnabled 检查当前用户是否已设置 PetVocab 开机自启。
func IsAutoStartEnabled() (bool, error) {
	return isAutoStartEnabled(AutoStartValueName)
}

// SetAutoStart 在当前用户的 Run 注册表项中添加或删除 PetVocab。
// 只操作 HKCU，不需要管理员权限；启用时写入带引号的当前 exe 路径。
func SetAutoStart(enabled bool) error {
	return setAutoStart(enabled, AutoStartValueName)
}

func isAutoStartEnabled(name string) (bool, error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, autoStartRunKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer key.Close()
	value, _, err := key.GetStringValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(value) != "", nil
}

func setAutoStart(enabled bool, name string) error {
	if !enabled {
		key, err := registry.OpenKey(registry.CURRENT_USER, autoStartRunKey, registry.SET_VALUE)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		defer key.Close()
		if err := key.DeleteValue(name); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}

	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("获取程序路径失败: %w", err)
	}
	if strings.TrimSpace(exe) == "" {
		return fmt.Errorf("程序路径为空")
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, autoStartRunKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if err := key.SetStringValue(name, `"`+exe+`"`); err != nil {
		return fmt.Errorf("写入开机自启失败: %w", err)
	}
	return nil
}
