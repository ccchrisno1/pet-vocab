package main

import (
	"embed"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"wordling/internal/logging"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

// Vue + Vite 前端的构建产物（frontend/dist）会被嵌入最终可执行文件。
//
//go:embed all:frontend/dist
var frontendFS embed.FS

// 同一个 exe 以两种模式运行：
//   - 默认（桌宠模式）：透明、置顶、点击穿透的小窗口，只能放宠物和测验卡；
//   - 设置模式（WORDLING_MODE=settings）：由桌宠进程启动的独立进程，是标准可缩放桌面窗口。
//
// 因为 Wails v2 一个进程只有一个窗口，用独立进程就能获得真正的第二扇原生窗口，
// 同时也彻底避免设置页继承桌宠窗口的透明/点击穿透样式。
func main() {
	settingsOnly := strings.EqualFold(strings.TrimSpace(os.Getenv("WORDLING_MODE")), "settings")
	parentPID := 0
	if raw := strings.TrimSpace(os.Getenv("WORDLING_PARENT_PID")); raw != "" {
		parentPID, _ = strconv.Atoi(raw)
	}

	logName := "wordling.log"
	if settingsOnly {
		logName = "wordling-settings.log"
	}
	logPath := filepath.Join(os.TempDir(), logName)
	if err := logging.EnableFile(logPath); err != nil {
		logging.Warnf("启用日志文件失败: %v", err)
	}
	defer logging.Close()
	logging.Infof("日志级别: %s，日志文件: %s", logging.GetLevel(), logging.FilePath())

	app := NewApp()
	app.settingsOnly = settingsOnly
	app.parentPID = parentPID

	// embed 的根是模块根目录，需把 FS 根切到 frontend/dist 下，
	// 让 Wails 能在 FS 根直接找到 index.html
	assets, err := fs.Sub(frontendFS, "frontend/dist")
	if err != nil {
		logging.Fatalf("前端资源挂载失败: %v", err)
	}

	if settingsOnly {
		runSettingsWindow(assets, app)
	} else {
		runPetWindow(assets, app)
	}
}

func runPetWindow(assets fs.FS, app *App) {
	err := wails.Run(&options.App{
		Title: "wordling",
		// 桌宠窗口只包围宠物、气泡和测验卡；停靠时会被移到屏幕右边缘外侧。
		Width:  idleWindowWidth,
		Height: idleWindowHeight,
		// 桌宠窗口：无边框 + 透明 + 置顶 + 不占任务栏
		Frameless:        true,
		AlwaysOnTop:      true,
		DisableResize:    true,
		BackgroundColour: &options.RGBA{R: 0, G: 0, B: 0, A: 0}, // 全透明
		WindowStartState: options.Normal,
		Assets:           assets,
		OnStartup:        app.startup,
		OnDomReady:       app.domReady,
		OnShutdown:       app.shutdown,
		// Windows 专属：透明相关两个标志位
		Windows: &windows.Options{
			WebviewIsTransparent: true,  // WebView2 背景透明
			WindowIsTranslucent:  false, // 由 WebView2 负责透明，不使用整窗透明模式
			DisableWindowIcon:    true,
			// 关闭 Wails 无边框窗口默认附加的 DWM 边框 / 投影，否则桌宠周围会看到矩形边框和阴影。
			DisableFramelessWindowDecorations: true,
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

func runSettingsWindow(assets fs.FS, app *App) {
	// 设置窗口使用独立的 WebView2 数据目录，避免和桌宠进程共用同一份浏览器配置。
	webviewDataDir := ""
	if dir, err := appDataDir(); err == nil {
		webviewDataDir = filepath.Join(dir, "settings-webview")
		if err := os.MkdirAll(webviewDataDir, 0o755); err != nil {
			logging.Warnf("创建设置窗口数据目录失败: %v", err)
		}
	} else {
		logging.Warnf("获取应用数据目录失败: %v", err)
	}

	err := wails.Run(&options.App{
		Title:            settingsWindowTitle,
		Width:            settingsWindowWidth,
		Height:           settingsWindowHeight,
		MinWidth:         settingsWindowMinWidth,
		MinHeight:        settingsWindowMinHeight,
		Frameless:        false, // 系统标准标题栏：可拖动、最小化、最大化、关闭
		AlwaysOnTop:      false,
		DisableResize:    false, // 自由调整窗口大小
		BackgroundColour: &options.RGBA{R: 255, G: 255, B: 255, A: 255},
		WindowStartState: options.Normal,
		// 设置窗口的入口是 frontend/settings/index.html。
		// 用一个中间件把根请求重写到 /settings/（目录以 / 结尾会被 Wails 当作入口注入运行时和绑定）。
		AssetServer: &assetserver.Options{
			Assets:     assets,
			Middleware: settingsPageMiddleware,
		},
		OnStartup:  app.startup,
		OnShutdown: app.shutdown,
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			WebviewUserDataPath:  webviewDataDir,
		},
		Bind: []interface{}{
			app,
		},
	})
	if err != nil {
		logging.Fatalf("设置窗口启动失败: %v", err)
	}
}

// settingsPageMiddleware 只在设置窗口的进程里使用：把根路径改写到设置页目录。
// 桌宠窗口不经过这个中间件，仍然直接加载 frontend/index.html。
func settingsPageMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && (r.URL.Path == "/" || r.URL.Path == "/index.html") {
			clone := r.Clone(r.Context())
			clone.URL.Path = "/settings/"
			clone.URL.RawPath = ""
			next.ServeHTTP(w, clone)
			return
		}
		next.ServeHTTP(w, r)
	})
}
