//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"wordling/internal/logging"
	"wordling/internal/platform"
)

const (
	petTitle = "wordling"
	noWindow = 0x08000000

	helperScript = `
$ErrorActionPreference = 'SilentlyContinue'
$installer = $env:WORDLING_INSTALLER
$petPid = 0
$settingsPid = 0
if ($env:WORDLING_PET_PID) { $petPid = [int]$env:WORDLING_PET_PID }
if ($env:WORDLING_SETTINGS_PID) { $settingsPid = [int]$env:WORDLING_SETTINGS_PID }

if ($petPid -gt 0) {
  $pet = Get-Process -Id $petPid -ErrorAction SilentlyContinue
  if ($null -ne $pet) { try { [void]$pet.WaitForExit(30000) } catch {} }
  if (Get-Process -Id $petPid -ErrorAction SilentlyContinue) { exit 1 }
}
if ($settingsPid -gt 0) {
  $settings = Get-Process -Id $settingsPid -ErrorAction SilentlyContinue
  if ($null -ne $settings) { try { [void]$settings.WaitForExit(5000) } catch {} }
  if (Get-Process -Id $settingsPid -ErrorAction SilentlyContinue) { exit 1 }
}
if ([string]::IsNullOrWhiteSpace($installer)) { exit 2 }
Start-Process -FilePath $installer
`
)

// runInstaller 等待桌宠和设置窗口退出后运行安装包；path 为已校验的安装包路径。
func runInstaller(a *App, path string) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("更新安装包不存在: %w", err)
	}

	cmd := exec.Command(
		powerShell(),
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy", "Bypass",
		"-WindowStyle", "Hidden",
		"-Command", helperScript,
	)
	cmd.Env = append(os.Environ(),
		"WORDLING_INSTALLER="+path,
		fmt.Sprintf("WORDLING_PET_PID=%d", a.parentPID),
		fmt.Sprintf("WORDLING_SETTINGS_PID=%d", os.Getpid()),
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: noWindow,
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动更新辅助进程失败: %w", err)
	}

	if !platform.CloseWindowByTitle(petTitle) {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return errors.New("未找到正在运行的桌宠窗口")
	}

	go func() {
		if err := cmd.Wait(); err != nil {
			logging.Warnf("更新辅助进程退出异常: %v", err)
		}
	}()
	logging.Infof("已启动更新安装辅助进程，桌宠退出后将运行安装包: %s", path)
	return nil
}

// powerShell 返回系统自带的 Windows PowerShell 路径；找不到时回退到 PATH。
func powerShell() string {
	if root := strings.TrimSpace(os.Getenv("SystemRoot")); root != "" {
		candidate := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return "powershell.exe"
}
