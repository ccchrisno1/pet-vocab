//go:build windows

package platform

import "pet-vocab/internal/logging"

// 平台层日志统一走 internal/logging，按级别过滤。
// 这些轻量包装保留原有调用风格，同时让调用点能明确表达日志级别。

func logTracef(format string, args ...interface{}) { logging.Tracef(format, args...) }
func logf(format string, args ...interface{})      { logging.Debugf(format, args...) }
func logInfof(format string, args ...interface{})  { logging.Infof(format, args...) }
func logWarnf(format string, args ...interface{})  { logging.Warnf(format, args...) }

// LogPath 返回日志文件路径，方便前端/主程序展示给用户。
func LogPath() string { return logging.FilePath() }
