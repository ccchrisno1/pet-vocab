//go:build windows

package platform

import "pet-vocab/internal/logging"

// 平台层日志统一走 internal/logging，按级别过滤。

func logf(format string, args ...interface{})     { logging.Debugf(format, args...) }
func logInfof(format string, args ...interface{}) { logging.Infof(format, args...) }
func logWarnf(format string, args ...interface{}) { logging.Warnf(format, args...) }
