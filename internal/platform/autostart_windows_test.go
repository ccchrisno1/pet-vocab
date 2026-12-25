//go:build windows

package platform

import (
	"fmt"
	"os"
	"testing"
)

func TestAutoStartRoundTrip(t *testing.T) {
	name := fmt.Sprintf("PetVocab-test-%d", os.Getpid())
	t.Cleanup(func() { _ = setAutoStart(false, name) })
	_ = setAutoStart(false, name)

	enabled, err := isAutoStartEnabled(name)
	if err != nil || enabled {
		t.Fatalf("初始状态应为未启用: enabled=%v err=%v", enabled, err)
	}
	if err := setAutoStart(true, name); err != nil {
		t.Fatalf("开启开机自启失败: %v", err)
	}
	enabled, err = isAutoStartEnabled(name)
	if err != nil || !enabled {
		t.Fatalf("开启后应检测到自启: enabled=%v err=%v", enabled, err)
	}
	if err := setAutoStart(false, name); err != nil {
		t.Fatalf("关闭开机自启失败: %v", err)
	}
	enabled, err = isAutoStartEnabled(name)
	if err != nil || enabled {
		t.Fatalf("关闭后不应检测到自启: enabled=%v err=%v", enabled, err)
	}
}
