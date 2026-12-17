//go:build windows

package platform

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// 轻量文件日志：排查点击/拖动/穿透问题用。
// 日志路径：%TEMP%/petvocab-clickthrough.log
// 跑一次后把这个文件内容发出来即可定位问题。

var (
	logMu   sync.Mutex
	logFile *os.File
	logPath string
)

func init() {
	logPath = filepath.Join(os.TempDir(), "petvocab-clickthrough.log")
}

func logf(format string, args ...interface{}) {
	logMu.Lock()
	defer logMu.Unlock()

	if logFile == nil {
		f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return
		}
		logFile = f
	}

	ts := time.Now().Format("15:04:05.000")
	line := fmt.Sprintf("[%s] %s\n", ts, fmt.Sprintf(format, args...))
	logFile.WriteString(line)
	// 同时打到 stderr（wails dev 终端可见）
	fmt.Fprint(os.Stderr, line)
}

// LogPath 返回日志文件路径，方便前端/主程序展示给用户。
func LogPath() string { return logPath }
