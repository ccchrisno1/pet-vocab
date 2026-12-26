package main

import (
	"encoding/json"
	"testing"
)

func TestWailsConfigVersionIsSingleSourced(t *testing.T) {
	var config struct {
		Version string `json:"version"`
		Info    struct {
			ProductVersion string `json:"productVersion"`
		} `json:"info"`
	}
	if err := json.Unmarshal(wailsConfigJSON, &config); err != nil {
		t.Fatalf("解析 wails.json 失败: %v", err)
	}
	if config.Version == "" {
		t.Fatal("wails.json version 为空")
	}
	if config.Version != config.Info.ProductVersion {
		t.Fatalf("wails.json version=%q 与 productVersion=%q 不一致", config.Version, config.Info.ProductVersion)
	}
	if appVersion != config.Version {
		t.Fatalf("appVersion=%q 与 wails.json version=%q 不一致", appVersion, config.Version)
	}
}
