package main

import (
	"context"
	"os"
	"sync"
	"time"

	"pet-vocab/internal/logging"
	"pet-vocab/internal/platform"
	"pet-vocab/internal/scheduler"
	"pet-vocab/internal/sm2"
	"pet-vocab/internal/storage"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	schedulerConfigKey = "scheduler_config"
	manualTriggerKey   = "manual_trigger_request"
	skipPostpone       = 10 * time.Minute // 点"稍后"后推迟多久再考

	// 桌宠窗口（透明、置顶、可点击穿透）只包围宠物和气泡。
	idleWindowWidth  = 320
	idleWindowHeight = 480

	// 设置窗口是独立的普通桌面窗口（标准标题栏、可缩放、可最小化/关闭）。
	settingsWindowTitle     = "PetVocab 设置"
	settingsWindowWidth     = 660
	settingsWindowHeight    = 700
	settingsWindowMinWidth  = 560
	settingsWindowMinHeight = 480
)

// App 是 Wails 后端主结构，所有方法都会暴露给前端调用。
type App struct {
	ctx       context.Context
	store     *storage.Store
	scheduler *scheduler.Scheduler
	cfg       scheduler.Config
	mu        sync.Mutex
	pending   *sm2.Card // 当前正在抽查的卡

	// 设置窗口是一个独立进程（同一个 exe 以设置模式启动），避免和桌宠共用
	// 透明置顶窗口。以下字段只用于桌宠进程里管理设置子进程。
	settingsOnly bool
	parentPID    int
	settingsMu   sync.Mutex
	settingsProc *os.Process
}

// NewApp 构造 App。
func NewApp() *App {
	return &App{}
}

// startup 在 Wails 就绪后调用：初始化数据库、调度器。
// 设置窗口模式下只打开数据库和配置，不启动调度器，避免同一份计划被触发两次。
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

	// 读取已保存的配置，首次运行时使用默认配置
	a.cfg = a.loadConfig()

	// 首次运行/升级：创建两个默认词库和默认的“艾宾浩斯复习计划”（幂等）。
	if err := a.store.SeedDefaultLibraries(); err != nil {
		logging.Warnf("初始化默认词库失败: %v", err)
	}
	if err := a.store.EnsureDefaultReviewPlan(a.cfg); err != nil {
		logging.Warnf("初始化默认复习计划失败: %v", err)
	}

	if a.settingsOnly {
		logging.Infof("PetVocab 设置窗口后端已启动，pid=%d，数据库=%s", os.Getpid(), dbFile)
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

	// 建调度器：到点触发抽查 -> 通知前端
	a.scheduler = scheduler.New(a.cfg, a.triggerQuiz)
	if a.cfg.Enabled {
		a.scheduler.Start()
	}

	logging.Infof("PetVocab 后端已启动，数据库=%s，配置: enabled=%v interval=%d分钟 活跃=%d-%d 每日上限=%d",
		dbFile, a.cfg.Enabled, a.cfg.IntervalMin, a.cfg.ActiveStart, a.cfg.ActiveEnd, a.cfg.DailyMax)

	// 桌宠只驻留在系统托盘，不出现在任务栏；设置窗口进程保持正常的任务栏按钮。
	if hwnd := platform.MainWindowHandle(); hwnd != 0 {
		platform.HideWindowFromTaskbar(hwnd)
		platform.SetPetMenuHandler(a.handlePetMenuCommand)
		if err := platform.AddTrayIcon(hwnd); err != nil {
			logging.Warnf("添加托盘图标失败: %v", err)
		} else {
			logging.Infof("托盘图标已添加")
		}
		// 启动时默认停靠到右下角并缩到右边缘；之后由拖动吸附和悬停展开逻辑接管。
		platform.DockPetToRightEdge(hwnd)
	}

	// 监听设置窗口对配置/词库的修改，以及手动抽查请求。
	go a.watchExternalChanges(ctx)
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
	logging.Infof("PetVocab 后端已关闭")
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
//   - 调度配置变化 -> 热更新本进程的调度器；
//   - 手动抽查请求 -> 立即触发一次抽查；
//   - 待抽查的单词被删除 -> 取消当前测验卡。
//
// 使用轮询而不是跨进程 IPC，简单可靠；500ms 的延迟对设置修改来说不可感知。
func (a *App) watchExternalChanges(ctx context.Context) {
	lastTrigger, _ := a.store.GetSetting(manualTriggerKey)
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.syncConfigFromStore()
			a.syncPendingWithStore()
			if cur, err := a.store.GetSetting(manualTriggerKey); err == nil && cur != "" && cur != lastTrigger {
				lastTrigger = cur
				logging.Infof("收到设置窗口的手动抽查请求")
				a.StartReview()
			}
		}
	}
}
