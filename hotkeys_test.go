package main

import (
	"testing"
)

func TestDefaultHotkeysAreValidAndUnique(t *testing.T) {
	seenActions := make(map[string]bool)
	seenAccelerators := make(map[string]bool)
	for _, def := range hotkeyDefinitions {
		if seenActions[def.action] {
			t.Fatalf("快捷键动作重复: %s", def.action)
		}
		seenActions[def.action] = true
		parsed, err := parseAccelerator(def.defaultAccelerator)
		if err != nil {
			t.Fatalf("%s 的默认快捷键 %q 无效: %v", def.label, def.defaultAccelerator, err)
		}
		if parsed.text != def.defaultAccelerator {
			t.Fatalf("%s 的默认快捷键应为规范格式 %q，得到 %q", def.label, def.defaultAccelerator, parsed.text)
		}
		if seenAccelerators[parsed.text] {
			t.Fatalf("默认快捷键重复: %s", parsed.text)
		}
		seenAccelerators[parsed.text] = true
	}
	if len(hotkeyDefinitions) < 3 {
		t.Fatalf("至少应提供快速添加、开始复习、打开设置三个全局快捷键: %+v", hotkeyDefinitions)
	}
}

func TestNormalizeAccelerator(t *testing.T) {
	cases := map[string]string{
		"ctrl + alt + w":    "Ctrl+Alt+W",
		"ALT+Shift+F5":      "Alt+Shift+F5",
		"win+control+comma": "Ctrl+Win+,",
		"Ctrl+Alt+Space":    "Ctrl+Alt+Space",
		"Shift+Win+PageUp":  "Shift+Win+PageUp",
	}
	for input, want := range cases {
		got, err := normalizeAccelerator(input)
		if err != nil {
			t.Fatalf("normalizeAccelerator(%q) error = %v", input, err)
		}
		if got != want {
			t.Fatalf("normalizeAccelerator(%q) = %q, want %q", input, got, want)
		}
	}
	if got, err := normalizeAccelerator("   "); err != nil || got != "" {
		t.Fatalf("空快捷键应表示停用: got=%q err=%v", got, err)
	}
	for _, input := range []string{"W", "Ctrl+Shift", "Ctrl+Bogus", "Ctrl+Alt+W+Q", "Ctrl++"} {
		if _, err := normalizeAccelerator(input); err == nil {
			t.Fatalf("无效快捷键 %q 应返回错误", input)
		}
	}
}

func TestSetHotkeyPersistsAndValidatesDuplicates(t *testing.T) {
	a, _ := newTestApp(t)

	settings, err := a.GetAppSettings()
	if err != nil {
		t.Fatal(err)
	}
	if len(settings.Hotkeys) != len(hotkeyDefinitions) {
		t.Fatalf("AppSettings 应返回全部快捷键配置: %+v", settings.Hotkeys)
	}
	if settings.Hotkeys[0].Accelerator != hotkeyDefinitions[0].defaultAccelerator {
		t.Fatalf("初始快捷键应为默认值: %+v", settings.Hotkeys[0])
	}

	if err := a.SetHotkey(hotkeyQuickAdd, "ctrl+alt+e"); err != nil {
		t.Fatalf("设置快捷键失败: %v", err)
	}
	settings, err = a.GetAppSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings.Hotkeys[0].Accelerator != "Ctrl+Alt+E" {
		t.Fatalf("快捷键应保存为规范格式: %+v", settings.Hotkeys[0])
	}

	if err := a.SetHotkey(hotkeyStartReview, "Ctrl+Alt+E"); err == nil {
		t.Fatal("重复快捷键应被拒绝")
	}
	if err := a.SetHotkey("missing", "Ctrl+Alt+Q"); err == nil {
		t.Fatal("未知快捷键动作应被拒绝")
	}
	if err := a.SetHotkey(hotkeyQuickAdd, ""); err != nil {
		t.Fatalf("清除快捷键失败: %v", err)
	}
	settings, err = a.GetAppSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings.Hotkeys[0].Accelerator != "" {
		t.Fatalf("清除后快捷键应为空: %+v", settings.Hotkeys[0])
	}

	if err := a.ResetHotkeys(); err != nil {
		t.Fatalf("恢复默认快捷键失败: %v", err)
	}
	settings, err = a.GetAppSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings.Hotkeys[0].Accelerator != hotkeyDefinitions[0].defaultAccelerator {
		t.Fatalf("恢复默认后快捷键不符合预期: %+v", settings.Hotkeys[0])
	}
}

func TestHotkeyConfigOnlyReportsMatchingRegistrationStatus(t *testing.T) {
	a, _ := newTestApp(t)
	settings, err := a.GetAppSettings()
	if err != nil {
		t.Fatal(err)
	}
	quickAdd := settings.Hotkeys[0]
	if quickAdd.Registered || quickAdd.Error != "" {
		t.Fatalf("没有生效状态时不应显示为已生效: %+v", quickAdd)
	}

	a.saveHotkeyStatuses(map[string]hotkeyRegistrationStatus{
		quickAdd.Action: {Accelerator: quickAdd.Accelerator, Registered: true},
	})
	settings, err = a.GetAppSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !settings.Hotkeys[0].Registered {
		t.Fatalf("生效状态与当前快捷键一致时应显示已生效: %+v", settings.Hotkeys[0])
	}

	if err := a.SetHotkey(quickAdd.Action, "Ctrl+Alt+Q"); err != nil {
		t.Fatal(err)
	}
	settings, err = a.GetAppSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings.Hotkeys[0].Registered {
		t.Fatalf("快捷键已变化但桌宠尚未重新注册时不应沿用旧状态: %+v", settings.Hotkeys[0])
	}
}
