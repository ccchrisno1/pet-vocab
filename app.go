package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"wordling/internal/ecdict"
	"wordling/internal/logging"
	"wordling/internal/platform"
	"wordling/internal/scheduler"
	"wordling/internal/storage"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	skipPostpone = 10 * time.Minute // 点"稍后"后推迟多久再考

	// 桌宠窗口（透明、置顶、可点击穿透）只包围宠物和气泡。
	idleWindowWidth  = 320
	idleWindowHeight = 480

	// 设置窗口是独立的普通桌面窗口（标准标题栏、可缩放、可最小化/关闭）。
	settingsWindowTitle     = "wordling 设置"
	settingsWindowWidth     = 840
	settingsWindowHeight    = 860
	settingsWindowMinWidth  = 680
	settingsWindowMinHeight = 560
)

// App 是 Wails 后端主结构，所有方法都会暴露给前端调用。
type App struct {
	ctx            context.Context
	store          *storage.Store
	scheduler      *scheduler.Scheduler
	mu             sync.Mutex
	session        *quizSession // 当前正在复习的一组单词
	quickAddOpen   bool         // 桌宠窗口正在显示快速添加卡片
	dataDir        string
	dictMu         sync.Mutex
	dict           *ecdict.Dictionary
	hotkeySyncMu   sync.Mutex
	hotkeySnapshot string
	hotkeyRetryAt  time.Time
	doNotDisturbMu sync.Mutex
	doNotDisturb   doNotDisturbState

	// 设置窗口是一个独立进程（同一个 exe 以设置模式启动），避免和桌宠共用
	// 透明置顶窗口。以下字段只用于桌宠进程里管理设置子进程。
	settingsOnly bool
	parentPID    int
	settingsMu   sync.Mutex
	settingsProc *os.Process

	// 设置窗口内的版本更新状态。每个进程各自持有一份，不需要跨进程共享。
	updateMu                 sync.Mutex
	updateHTTPClientOverride *http.Client
	updateAPIURL             string
	updateDir                string
	updateChecking           bool
	updateDownloading        bool
	updateInstalling         bool
	updateInfo               UpdateInfo
	updateInfoReady          bool
	updateDownloadCancel     context.CancelFunc
	updateDownloadedPath     string
	updateDownloadedVersion  string
}

// NewApp 构造 App。
func NewApp() *App {
	return &App{}
}

// startup 在 Wails 就绪后调用：初始化数据库、调度器。
// 设置窗口模式下只打开数据库，不启动调度器，避免同一份计划被触发两次。
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	dbFile, err := appDatabasePath()
	if err != nil {
		logging.Fatalf("准备数据库路径失败: %v", err)
	}
	st, err := storage.Open(dbFile)
	if err != nil {
		logging.Fatalf("打开数据库 %s 失败: %v", dbFile, err)
	}
	a.store = st
	a.dataDir = filepath.Dir(dbFile)

	if a.settingsOnly {
		logging.Infof("wordling 设置窗口后端已启动，pid=%d，数据库=%s", os.Getpid(), dbFile)
		if a.parentPID > 0 {
			go func() {
				// 主程序退出（或被 wails dev 重启）后，设置窗口也随之关闭，避免留下孤儿窗口。
				platform.WaitForProcessExit(a.parentPID)
				logging.Infof("主程序已退出，设置窗口自动关闭")
				runtime.Quit(ctx)
			}()
		}
		return
	}

	// 勿扰模式：用户手动开关来自设置库，检测到游戏进程时自动开启。
	a.refreshDoNotDisturbState()
	go a.watchDoNotDisturb(ctx)

	// 内置的艾宾浩斯节奏自动运行，每 30 秒检查一次是否有到期分组。
	a.scheduler = scheduler.New(a.triggerQuiz)
	a.scheduler.Start()
	logging.Infof("wordling 后端已启动，数据库=%s，使用内置艾宾浩斯复习计划", dbFile)

	// 桌宠只驻留在系统托盘，不出现在任务栏；设置窗口进程保持正常的任务栏按钮。
	platform.MigrateLegacyAutoStart()
	if hwnd := platform.MainWindowHandle(); hwnd != 0 {
		platform.InstallPetWindowHook(hwnd)
		platform.SetGlobalHotkeyHandler(a.handleGlobalHotkey)
		platform.HideWindowFromTaskbar(hwnd)
		platform.SetPetMenuHandler(a.handlePetMenuCommand)
		if err := platform.AddTrayIcon(hwnd); err != nil {
			logging.Warnf("添加托盘图标失败: %v", err)
		} else {
			logging.Infof("托盘图标已添加")
		}
		// 启动时默认停靠到右下角并缩到右边缘；之后由拖动吸附和悬停展开逻辑接管。
		platform.DockPetToRightEdge(hwnd)
		a.syncGlobalHotkeys()
	}

	// 持续检查设置窗口（独立进程）对单词和快捷键设置的修改。
	go a.watchExternalChanges(ctx)
}

// domReady 在桌宠前端事件监听已经注册完成后立即检查一次。
// 启动时就已经过期（或刚刚到期）的单词无需再等 30 秒调度周期，马上弹卡补复习。
func (a *App) domReady(context.Context) {
	if a.settingsOnly {
		return
	}
	go func() {
		// 等前端脚本完成事件绑定，避免启动瞬间的 quiz:show 没有被监听。
		time.Sleep(250 * time.Millisecond)
		if a.triggerQuiz() {
			logging.Infof("启动时已立即弹出到期/过期复习组")
		}
	}()
}

func (a *App) shutdown(ctx context.Context) {
	if !a.settingsOnly {
		// 退出桌宠时一并清理托盘图标，并结束设置窗口进程。
		platform.RemoveTrayIcon()
		platform.SetPetMenuHandler(nil)
		a.stopSettingsChild()
	}
	if a.scheduler != nil {
		a.scheduler.Stop()
	}
	if a.store != nil {
		a.store.Close()
	}
	a.closeDictionary()
	logging.Infof("wordling 后端已关闭")
}

func (a *App) closeDictionary() {
	a.dictMu.Lock()
	dict := a.dict
	a.dict = nil
	a.dictMu.Unlock()
	if dict != nil {
		_ = dict.Close()
	}
}

// stopSettingsChild 结束由本进程启动的设置窗口进程（如果还在运行）。
func (a *App) stopSettingsChild() {
	a.settingsMu.Lock()
	proc := a.settingsProc
	a.settingsProc = nil
	a.settingsMu.Unlock()
	if proc != nil {
		_ = proc.Kill()
		logging.Infof("已结束设置窗口进程")
	}
}

// watchExternalChanges 在桌宠进程中轮询数据库，接收设置窗口（独立进程）的改动：
//   - 复习中的单词被删除或重命名 -> 取消当前复习组。
//
// 使用轮询而不是跨进程 IPC，简单可靠；500ms 的延迟对设置修改来说不可感知。
func (a *App) watchExternalChanges(ctx context.Context) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.syncQuizWithStore()
			a.syncGlobalHotkeys()
		}
	}
}
