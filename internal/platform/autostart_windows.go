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
	autoStartRunKey          = `Software\Microsoft\Windows\CurrentVersion\Run`
	autoStartValueName       = "wordling"
	legacyAutoStartValueName = "PetVocab"
)

// IsAutoStartEnabled 检查当前用户是否已设置 wordling 开机自启。
func IsAutoStartEnabled() (bool, error) {
	return isAutoStartEnabled(autoStartValueName)
}

// SetAutoStart 在当前用户的 Run 注册表项中添加或删除 wordling。
// 只操作 HKCU，不需要管理员权限；启用时写入带引号的当前 exe 路径。
func SetAutoStart(enabled bool) error {
	if err := setAutoStart(enabled, autoStartValueName); err != nil {
		return err
	}
	// 清掉改名前的自启项，避免出现两个开机自启入口。
	if err := setAutoStart(false, legacyAutoStartValueName); err != nil {
		logWarnf("清理旧版开机自启失败: %v", err)
	}
	return nil
}

// MigrateLegacyAutoStart 把改名前的开机自启项指向当前程序。
// 只在旧项存在时执行；用户原本关闭了自启则不会主动开启。
func MigrateLegacyAutoStart() {
	key, err := registry.OpenKey(registry.CURRENT_USER, autoStartRunKey, registry.QUERY_VALUE|registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return
	}
	if err != nil {
		logWarnf("迁移旧版开机自启失败: %v", err)
		return
	}
	defer key.Close()

	oldValue, _, err := key.GetStringValue(legacyAutoStartValueName)
	if errors.Is(err, registry.ErrNotExist) || (err == nil && strings.TrimSpace(oldValue) == "") {
		return
	}
	if err != nil {
		logWarnf("读取旧版开机自启失败: %v", err)
		return
	}
	current, _, currentErr := key.GetStringValue(autoStartValueName)
	if currentErr != nil && !errors.Is(currentErr, registry.ErrNotExist) {
		logWarnf("读取新版开机自启失败: %v", currentErr)
		return
	}
	if strings.TrimSpace(current) == "" {
		exe, err := os.Executable()
		if err != nil {
			logWarnf("迁移旧版开机自启时获取程序路径失败: %v", err)
			return
		}
		if err := key.SetStringValue(autoStartValueName, `"`+exe+`"`); err != nil {
			logWarnf("迁移旧版开机自启失败: %v", err)
			return
		}
		logInfof("已将旧版开机自启迁移为 wordling")
	}
	if err := key.DeleteValue(legacyAutoStartValueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
		logWarnf("清理旧版开机自启失败: %v", err)
	}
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
