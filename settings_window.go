package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"wordling/internal/logging"
	"wordling/internal/platform"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// QuitApp 退出桌宠进程；shutdown 里会同时结束设置窗口子进程。
func (a *App) QuitApp() {
	if a.settingsOnly {
		return
	}
	logging.Infof("用户选择退出 wordling")
	if a.ctx != nil {
		runtime.Quit(a.ctx)
	}
}

// OpenPetContextMenu 在桌宠窗口弹出原生右键菜单。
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
	case platform.PetMenuToggleDoNotDisturb:
		a.toggleDoNotDisturb()
	case platform.PetMenuSettings:
		if err := a.OpenSettings(); err != nil {
			logging.Errorf("打开设置窗口失败: %v", err)
		}
	case platform.PetMenuExit:
		a.QuitApp()
	}
}

// OpenSettings 启动设置窗口子进程，已有窗口时将其带到前台。
func (a *App) OpenSettings() error {
	if a.settingsOnly {
		return nil
	}

	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()

	if a.settingsProc != nil {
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

// settingsChildEnv 构造设置子进程的环境变量，移除开发服务器和模式相关变量。
func settingsChildEnv() []string {
	env := os.Environ()
	out := make([]string, 0, len(env)+2)
	for _, kv := range env {
		key := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			key = kv[:i]
		}
		switch strings.ToUpper(key) {
		case "DEVSERVER", "WORDLING_MODE", "WORDLING_PARENT_PID":
			continue
		}
		out = append(out, kv)
	}
	out = append(out, "WORDLING_MODE=settings", "WORDLING_PARENT_PID="+strconv.Itoa(os.Getpid()))
	return out
}
