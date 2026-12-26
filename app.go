package main

import (
	"context"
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
	skipPostpone = 10 * time.Minute

	idleWindowWidth  = 320
	idleWindowHeight = 480

	settingsWindowTitle     = "wordling 设置"
	settingsWindowWidth     = 840
	settingsWindowHeight    = 860
	settingsWindowMinWidth  = 680
	settingsWindowMinHeight = 560
)

// App 持有后端状态，并作为 Wails 绑定对象暴露给前端。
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

	settingsOnly bool
	parentPID    int
	settingsMu   sync.Mutex
	settingsProc *os.Process

	update updater
}

// NewApp 构造 App。
func NewApp() *App {
	return &App{}
}

// startup 初始化数据库和调度器；settingsOnly 为 true 时只打开数据库。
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
				platform.WaitForProcessExit(a.parentPID)
				logging.Infof("主程序已退出，设置窗口自动关闭")
				runtime.Quit(ctx)
			}()
		}
		return
	}

	a.refreshDoNotDisturbState()
	go a.watchDoNotDisturb(ctx)

	a.scheduler = scheduler.New(a.triggerQuiz)
	a.scheduler.Start()
	logging.Infof("wordling 后端已启动，数据库=%s，使用内置艾宾浩斯复习计划", dbFile)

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
		platform.DockPetToRightEdge(hwnd)
		a.syncGlobalHotkeys()
	}

	go a.watchExternalChanges(ctx)
}

// domReady 等前端完成事件绑定后立即触发一次到期复习。
func (a *App) domReady(context.Context) {
	if a.settingsOnly {
		return
	}
	go func() {
		time.Sleep(250 * time.Millisecond)
		if a.triggerQuiz() {
			logging.Infof("启动时已立即弹出到期/过期复习组")
		}
	}()
}

// shutdown 释放托盘、设置窗口、调度器、数据库和词典资源。
func (a *App) shutdown(ctx context.Context) {
	if !a.settingsOnly {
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

// closeDictionary 关闭当前打开的词典句柄。
func (a *App) closeDictionary() {
	a.dictMu.Lock()
	dict := a.dict
	a.dict = nil
	a.dictMu.Unlock()
	if dict != nil {
		_ = dict.Close()
	}
}

// stopSettingsChild 结束由本进程启动的设置窗口进程。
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

// watchExternalChanges 每 500 毫秒同步一次复习组和全局快捷键。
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
