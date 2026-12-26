//go:build !windows

package main

import "errors"

func runInstaller(*App, string) error {
	return errors.New("自动安装更新仅支持 Windows")
}
