package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"pet-vocab/internal/logging"
	"pet-vocab/internal/platform"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// RequestQuiz 由设置窗口调用：写入一个请求序号，桌宠进程轮询到后会立即触发一次抽查。
func (a *App) RequestQuiz() error {
	if a.store == nil {
		return fmt.Errorf("数据库尚未就绪")
	}
	seq := strconv.FormatInt(time.Now().UnixNano(), 10)
	if err := a.store.SetSetting(manualTriggerKey, seq); err != nil {
		return fmt.Errorf("发送抽查请求失败: %w", err)
	}
	logging.Infof("设置窗口已发送手动抽查请求")
	return nil
}

// QuitApp 退出桌宠进程；shutdown 里会同时结束设置窗口子进程。
func (a *App) QuitApp() {
	if a.settingsOnly {
		return
	}
	logging.Infof("用户选择退出 PetVocab")
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
}

// OpenPetContextMenu 在桌宠窗口弹出原生右键菜单：开始复习 / 设置 / 退出。
// 菜单命令由 Win32 TrackPopupMenu 返回，用户点击后阻塞结束。
func (a *App) OpenPetContextMenu() {
	if a.settingsOnly {
		return
	}
	hwnd := platform.MainWindowHandle()
	if hwnd == 0 {
		return
	}
	logging.Infof("打开桌宠右键菜单")
	cmd := platform.ShowPetContextMenu(hwnd)
	logging.Infof("桌宠右键菜单选择: %d", cmd)
	a.handlePetMenuCommand(cmd)
}

// handlePetMenuCommand 统一处理桌宠窗口右键菜单和托盘菜单的命令。
func (a *App) handlePetMenuCommand(cmd int) {
	switch cmd {
	case platform.PetMenuStartReview:
		a.StartReview()
	case platform.PetMenuSettings:
		if err := a.OpenSettings(); err != nil {
			logging.Errorf("打开设置窗口失败: %v", err)
		}
	case platform.PetMenuExit:
		a.QuitApp()
	}
}

// OpenSettings 打开（或激活）设置窗口。
// Wails v2 单个进程只有一个窗口，所以这里启动同一个 exe 的第二个进程（设置模式），
// 得到真正的独立窗口：标准标题栏、可缩放、可最小化/关闭，也不受桌宠透明穿透影响。
func (a *App) OpenSettings() error {
	if a.settingsOnly {
		return nil
	}

	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()

	if a.settingsProc != nil {
		// 子进程仍在运行：把已有设置窗口带到前台。
		platform.ActivateWindowByTitle(settingsWindowTitle)
		return nil
	}

	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("获取程序路径失败: %w", err)
	}
	cmd := exec.Command(exe)
	cmd.Env = settingsChildEnv()
	if err := cmd.Start(); err != nil {
		logging.Errorf("启动设置窗口失败: %v", err)
		return fmt.Errorf("启动设置窗口失败: %w", err)
	}
	proc := cmd.Process
	a.settingsProc = proc
	logging.Infof("已打开设置窗口，pid=%d", proc.Pid)

	go func() {
		_ = cmd.Wait()
		a.settingsMu.Lock()
		if a.settingsProc == proc {
			a.settingsProc = nil
		}
		a.settingsMu.Unlock()
		logging.Infof("设置窗口已关闭")
	}()
	return nil
}

// settingsChildEnv 构造设置子进程的环境变量：
// 继承 assetdir / loglevel 等 Wails dev 环境，但去掉 devserver，避免和主进程争抢端口。
func settingsChildEnv() []string {
	env := os.Environ()
	out := make([]string, 0, len(env)+2)
	for _, kv := range env {
		key := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			key = kv[:i]
		}
		switch strings.ToUpper(key) {
		case "DEVSERVER", "PETVOCAB_MODE", "PETVOCAB_PARENT_PID":
			continue
		}
		out = append(out, kv)
	}
	out = append(out, "PETVOCAB_MODE=settings", "PETVOCAB_PARENT_PID="+strconv.Itoa(os.Getpid()))
	return out
}
