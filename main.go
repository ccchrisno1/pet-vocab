package main

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"

	"pet-vocab/internal/logging"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

// 纯静态前端：直接嵌入整个 frontend 目录（无构建步骤）
//
//go:embed all:frontend
var frontendFS embed.FS

func main() {
	// 启用文件日志（%TEMP%/petvocab.log），级别由 PETVOCAB_LOG_LEVEL / loglevel / 构建模式决定。
	logPath := filepath.Join(os.TempDir(), "petvocab.log")
	if err := logging.EnableFile(logPath); err != nil {
		logging.Warnf("启用日志文件失败: %v", err)
	}
	defer logging.Close()
	logging.Infof("日志级别: %s，日志文件: %s", logging.GetLevel(), logging.FilePath())

	app := NewApp()

	// embed 的根是模块根目录，需把 FS 根切到 frontend 下，
	// 让 Wails 能在 FS 根直接找到 index.html
	assets, err := fs.Sub(frontendFS, "frontend")
	if err != nil {
		logging.Fatalf("前端资源挂载失败: %v", err)
	}

	err = wails.Run(&options.App{
		Title: "PetVocab",
		// 窗口尺寸 = 宠物包围盒 + 四周余量（给头顶气泡/心心/测验卡留空间）。
		// 采用「点击穿透」方案后，窗口开大也没关系：透明区不挡鼠标，
		// 视觉上只有宠物可见，不需要靠缩小窗口来“藏边框”。
		Width:  320,
		Height: 400,
		// 桌宠窗口：无边框 + 透明 + 置顶 + 不占任务栏
		Frameless:        true,
		AlwaysOnTop:      true,
		DisableResize:    true,
		BackgroundColour: &options.RGBA{R: 0, G: 0, B: 0, A: 0}, // 全透明
		WindowStartState: options.Normal,
		Assets:           assets,
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		// Windows 专属：透明相关两个标志位必须都开
		Windows: &windows.Options{
			WebviewIsTransparent: true,  // WebView2 背景透明
			WindowIsTranslucent:  false, // 窗口透明
			DisableWindowIcon:    true,
		},
		// 绑定给前端调用的结构
		Bind: []interface{}{
			app,
		},
	})

	if err != nil {
		logging.Fatalf("启动失败: %v", err)
	}
}
