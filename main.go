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

// frontend/dist 由 Vite 构建并嵌入可执行文件。
//
//go:embed all:frontend/dist
var frontendFS embed.FS

// main 按 WORDLING_MODE 打开桌宠窗口或设置窗口；设置窗口默认使用独立进程。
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

// runPetWindow 启动透明置顶的桌宠窗口。
func runPetWindow(assets fs.FS, app *App) {
	err := wails.Run(&options.App{
		Title:            "wordling",
		Width:            idleWindowWidth,
		Height:           idleWindowHeight,
		Frameless:        true,
		AlwaysOnTop:      true,
		DisableResize:    true,
		BackgroundColour: &options.RGBA{R: 0, G: 0, B: 0, A: 0},
		WindowStartState: options.Normal,
		Assets:           assets,
		OnStartup:        app.startup,
		OnDomReady:       app.domReady,
		OnShutdown:       app.shutdown,
		Windows: &windows.Options{
			WebviewIsTransparent:              true,
			WindowIsTranslucent:               false,
			DisableWindowIcon:                 true,
			DisableFramelessWindowDecorations: true,
		},
		Bind: []interface{}{
			app,
		},
	})
	if err != nil {
		logging.Fatalf("启动失败: %v", err)
	}
}

// runSettingsWindow 启动标准的设置窗口，并使用独立的 WebView2 数据目录。
func runSettingsWindow(assets fs.FS, app *App) {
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
		Frameless:        false,
		AlwaysOnTop:      false,
		DisableResize:    false,
		BackgroundColour: &options.RGBA{R: 255, G: 255, B: 255, A: 255},
		WindowStartState: options.Normal,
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

// settingsPageMiddleware 把设置窗口的根请求重写到 /settings/。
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
