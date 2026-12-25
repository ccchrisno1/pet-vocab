//go:build !windows

package platform

// 游戏检测目前仅支持 Windows。
func IsGameRunning() (bool, error) { return false, nil }
