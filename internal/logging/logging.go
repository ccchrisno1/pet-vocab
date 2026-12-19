// Package logging 提供带级别的轻量日志，供后端与平台层共用。
//
// 级别从低到高：trace < debug < info < warn < error。
// 默认级别按以下顺序确定：
//  1. 环境变量 PETVOCAB_LOG_LEVEL（例如 debug / info / warn / error）
//  2. 环境变量 loglevel —— wails dev 会自动设置它，可通过 `wails dev -loglevel Debug` 控制
//  3. 构建标签：dev 构建默认 debug，生产构建默认 info
//
// 日志同时写到 stderr，并在调用 EnableFile 后额外写入文件。
package logging

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// Level 日志级别。
type Level int

const (
	// Trace 最细粒度，例如每 150ms 一次的窗口坐标上报。
	Trace Level = iota
	// Debug 调试信息，例如穿透状态切换、点击/拖动判定。
	Debug
	// Info 关键生命周期事件，例如启动、配置更新、触发抽查。
	Info
	// Warn 可恢复的异常。
	Warn
	// Error 错误。
	Error
)

// String 返回级别的名字。
func (l Level) String() string {
	switch l {
	case Trace:
		return "TRACE"
	case Debug:
		return "DEBUG"
	case Info:
		return "INFO"
	case Warn:
		return "WARN"
	case Error:
		return "ERROR"
	default:
		return "INFO"
	}
}

// ParseLevel 解析级别名，大小写不敏感。
func ParseLevel(s string) (Level, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "trace":
		return Trace, true
	case "debug":
		return Debug, true
	case "info":
		return Info, true
	case "warn", "warning":
		return Warn, true
	case "error", "err":
		return Error, true
	default:
		return Info, false
	}
}

var (
	mu       sync.Mutex
	current  = resolveDefaultLevel()
	writers  = []io.Writer{os.Stderr}
	file     *os.File
	filePath string
)

// resolveDefaultLevel 按优先级读取环境变量，最终回退到构建标签对应的默认级别。
func resolveDefaultLevel() Level {
	for _, key := range []string{"PETVOCAB_LOG_LEVEL", "loglevel"} {
		if raw := strings.TrimSpace(os.Getenv(key)); raw != "" {
			if l, ok := ParseLevel(raw); ok {
				return l
			}
		}
	}
	return defaultLevel
}

// SetLevel 在运行时修改日志级别（并发安全）。
func SetLevel(l Level) {
	mu.Lock()
	current = l
	mu.Unlock()
}

// GetLevel 返回当前日志级别。
func GetLevel() Level {
	mu.Lock()
	defer mu.Unlock()
	return current
}

// Enabled 判断某级别当前是否会输出。
func Enabled(l Level) bool {
	return l >= GetLevel()
}

// EnableFile 启用文件日志（每次启动截断重建）。失败时仍保留 stderr 输出。
func EnableFile(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	if file != nil {
		_ = file.Close()
	}
	file = f
	filePath = path
	writers = []io.Writer{os.Stderr, f}
	return nil
}

// FilePath 返回当前日志文件路径（未启用文件日志时为空）。
func FilePath() string {
	mu.Lock()
	defer mu.Unlock()
	return filePath
}

// Close 关闭日志文件。
func Close() {
	mu.Lock()
	defer mu.Unlock()
	if file != nil {
		_ = file.Close()
		file = nil
	}
	writers = []io.Writer{os.Stderr}
}

func logf(level Level, format string, args ...interface{}) {
	mu.Lock()
	defer mu.Unlock()
	if level < current {
		return
	}
	line := fmt.Sprintf("%s [%s] %s\n",
		time.Now().Format("2006-01-02 15:04:05.000"),
		level.String(),
		fmt.Sprintf(format, args...))
	for _, w := range writers {
		if w != nil {
			_, _ = io.WriteString(w, line)
		}
	}
}

// Tracef 输出 trace 级别日志。
func Tracef(format string, args ...interface{}) { logf(Trace, format, args...) }

// Debugf 输出 debug 级别日志。
func Debugf(format string, args ...interface{}) { logf(Debug, format, args...) }

// Infof 输出 info 级别日志。
func Infof(format string, args ...interface{}) { logf(Info, format, args...) }

// Warnf 输出 warn 级别日志。
func Warnf(format string, args ...interface{}) { logf(Warn, format, args...) }

// Errorf 输出 error 级别日志。
func Errorf(format string, args ...interface{}) { logf(Error, format, args...) }

// Fatalf 输出 error 级别日志后退出进程。
func Fatalf(format string, args ...interface{}) {
	logf(Error, format, args...)
	os.Exit(1)
}
