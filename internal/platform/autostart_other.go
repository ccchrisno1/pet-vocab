//go:build !windows

package platform

import "fmt"

// 开机自启目前只支持 Windows。

func IsAutoStartEnabled() (bool, error) { return false, nil }

func SetAutoStart(enabled bool) error {
	return fmt.Errorf("开机自启目前仅支持 Windows")
}

func MigrateLegacyAutoStart() {}
