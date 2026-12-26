package main

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// 版本号只在 wails.json 中维护，Go 代码直接读取它，避免应用内版本和安装包版本不一致。
//
//go:embed wails.json
var wailsConfigJSON []byte

var appVersion = loadAppVersion()

func loadAppVersion() string {
	var config struct {
		Version string `json:"version"`
		Info    struct {
			ProductVersion string `json:"productVersion"`
		} `json:"info"`
	}
	if err := json.Unmarshal(wailsConfigJSON, &config); err != nil {
		return "0.0.0"
	}
	if version := strings.TrimSpace(config.Info.ProductVersion); version != "" {
		return version
	}
	if version := strings.TrimSpace(config.Version); version != "" {
		return version
	}
	return "0.0.0"
}
