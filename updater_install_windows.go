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
	petWindowTitle = "wordling"
	createNoWindow = 0x08000000

	updateInstallHelperScript = `
$ErrorActionPreference = 'SilentlyContinue'
$installer = $env:WORDLING_UPDATE_INSTALLER
$petPid = 0
$settingsPid = 0
if ($env:WORDLING_UPDATE_WAIT_PET) { $petPid = [int]$env:WORDLING_UPDATE_WAIT_PET }
if ($env:WORDLING_UPDATE_WAIT_SETTINGS) { $settingsPid = [int]$env:WORDLING_UPDATE_WAIT_SETTINGS }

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

// installDownloadedUpdate 启动一个等待桌宠退出的 PowerShell 辅助进程，然后让桌宠正常关闭。
// 桌宠关闭时会同时结束设置窗口；辅助进程随后启动 NSIS 安装包。
func installDownloadedUpdate(a *App, installerPath string) error {
	if _, err := os.Stat(installerPath); err != nil {
		return fmt.Errorf("更新安装包不存在: %w", err)
	}

	cmd := exec.Command(
		windowsPowerShellPath(),
		"-NoProfile",
		"-NonInteractive",
		"-ExecutionPolicy", "Bypass",
		"-WindowStyle", "Hidden",
		"-Command", updateInstallHelperScript,
	)
	cmd.Env = append(os.Environ(),
		"WORDLING_UPDATE_INSTALLER="+installerPath,
		fmt.Sprintf("WORDLING_UPDATE_WAIT_PET=%d", a.parentPID),
		fmt.Sprintf("WORDLING_UPDATE_WAIT_SETTINGS=%d", os.Getpid()),
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动更新辅助进程失败: %w", err)
	}

	if !platform.CloseWindowByTitle(petWindowTitle) {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return errors.New("未找到正在运行的桌宠窗口")
	}

	go func() {
		if err := cmd.Wait(); err != nil {
			logging.Warnf("更新辅助进程退出异常: %v", err)
		}
	}()
	logging.Infof("已启动更新安装辅助进程，桌宠退出后将运行安装包: %s", installerPath)
	return nil
}

func windowsPowerShellPath() string {
	if root := strings.TrimSpace(os.Getenv("SystemRoot")); root != "" {
		candidate := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return "powershell.exe"
}
