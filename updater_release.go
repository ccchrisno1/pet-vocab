package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strconv"
	"strings"
)

const (
	releaseAPI = "https://api.github.com/repos/ccchrisno1/wordling/releases/latest"
	userAgent  = "wordling-updater"
)

// UpdateInfo 是“检查更新”返回给前端的结果；HasUpdate 为 true 时下载字段有效。
type UpdateInfo struct {
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	HasUpdate      bool   `json:"hasUpdate"`
	ReleaseNotes   string `json:"releaseNotes"`
	ReleaseURL     string `json:"releaseUrl"`
	AssetName      string `json:"assetName"`
	AssetSize      int64  `json:"assetSize"`
	Digest         string `json:"digest"`
	DownloadURL    string `json:"downloadUrl"`
	Downloaded     bool   `json:"downloaded"`
}

// UpdateProgress 通过 Wails 事件发送下载进度。
type UpdateProgress struct {
	Phase      string `json:"phase"`
	Downloaded int64  `json:"downloaded"`
	Total      int64  `json:"total"`
	Percent    int    `json:"percent"`
}

type release struct {
	Tag    string  `json:"tag_name"`
	Notes  string  `json:"body"`
	URL    string  `json:"html_url"`
	Assets []asset `json:"assets"`
}

type asset struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
	URL    string `json:"browser_download_url"`
}

type version struct {
	major int
	minor int
	patch int
	pre   string
}

// fetchRelease 请求 GitHub 最新 Release；client 和 endpoint 分别决定网络客户端和接口地址。
func fetchRelease(ctx context.Context, client *http.Client, endpoint string) (release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return release{}, fmt.Errorf("创建更新检查请求失败: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")

	resp, err := client.Do(req)
	if err != nil {
		return release{}, fmt.Errorf("请求 GitHub Release 失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return release{}, fmt.Errorf("读取 GitHub Release 响应失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		var payload struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(body, &payload)
		if payload.Message != "" {
			return release{}, fmt.Errorf("GitHub Release 接口返回 HTTP %d: %s", resp.StatusCode, payload.Message)
		}
		return release{}, fmt.Errorf("GitHub Release 接口返回 HTTP %d", resp.StatusCode)
	}

	var result release
	if err := json.Unmarshal(body, &result); err != nil {
		return release{}, fmt.Errorf("解析 GitHub Release 失败: %w", err)
	}
	if strings.TrimSpace(result.Tag) == "" {
		return release{}, errors.New("GitHub Release 缺少 tag_name")
	}
	return result, nil
}

// buildInfo 比较 current 和 Release 标签；需要更新时要求存在完整可用的 Windows 安装包。
func buildInfo(current string, rel release) (UpdateInfo, error) {
	currentVersion, err := parseVersion(current)
	if err != nil {
		return UpdateInfo{}, fmt.Errorf("当前版本号无效: %w", err)
	}
	latestVersion, err := parseVersion(rel.Tag)
	if err != nil {
		return UpdateInfo{}, fmt.Errorf("GitHub Release 标签不是有效版本号: %w", err)
	}

	info := UpdateInfo{
		CurrentVersion: trimVersion(current),
		LatestVersion:  trimVersion(rel.Tag),
		HasUpdate:      compareVersion(currentVersion, latestVersion) < 0,
		ReleaseNotes:   strings.TrimSpace(rel.Notes),
		ReleaseURL:     strings.TrimSpace(rel.URL),
	}
	if selected, ok := selectAsset(rel.Assets); ok {
		if _, err := parseDigest(selected.Digest); err != nil {
			return UpdateInfo{}, err
		}
		if selected.Size <= 0 && strings.TrimSpace(selected.Digest) == "" {
			return UpdateInfo{}, errors.New("GitHub Release 安装包缺少文件大小和 SHA-256 摘要")
		}
		if strings.TrimSpace(selected.URL) == "" {
			return UpdateInfo{}, errors.New("GitHub Release 安装包缺少下载地址")
		}
		info.AssetName = selected.Name
		info.AssetSize = selected.Size
		info.Digest = strings.TrimSpace(selected.Digest)
		info.DownloadURL = strings.TrimSpace(selected.URL)
	} else if info.HasUpdate {
		return UpdateInfo{}, fmt.Errorf("GitHub Release %s 未找到适用于当前系统的 Windows 安装包", rel.Tag)
	}
	return info, nil
}

// selectAsset 从 Release 资产中选择当前 CPU 架构的安装包；优先应用的新旧安装包命名。
func selectAsset(assets []asset) (asset, bool) {
	arch := runtime.GOARCH
	exactNames := []string{
		"wordling-" + arch + "-installer.exe",
		"pet-vocab-" + arch + "-installer.exe",
	}
	for _, wanted := range exactNames {
		for _, item := range assets {
			if strings.EqualFold(strings.TrimSpace(item.Name), wanted) {
				return item, true
			}
		}
	}

	tokens := []string{arch}
	if arch == "amd64" {
		tokens = append(tokens, "x64", "x86_64")
	}
	for _, item := range assets {
		name := strings.ToLower(strings.TrimSpace(item.Name))
		if !strings.HasSuffix(name, ".exe") || !strings.Contains(name, "installer") {
			continue
		}
		for _, token := range tokens {
			if strings.Contains(name, token) {
				return item, true
			}
		}
	}
	return asset{}, false
}

// parseVersion 解析 vX.Y.Z 或 X.Y.Z；缺失的段按 0 处理，连字符后的内容视为预发布标记。
func parseVersion(raw string) (version, error) {
	value := trimVersion(raw)
	if i := strings.IndexByte(value, '+'); i >= 0 {
		value = value[:i]
	}
	pre := ""
	if i := strings.IndexByte(value, '-'); i >= 0 {
		pre = strings.TrimSpace(value[i+1:])
		value = value[:i]
	}
	if value == "" {
		return version{}, errors.New("版本号为空")
	}

	parts := strings.Split(value, ".")
	if len(parts) > 3 {
		return version{}, fmt.Errorf("不支持的版本号 %q", raw)
	}
	numbers := [3]int{}
	for i, part := range parts {
		if part == "" {
			return version{}, fmt.Errorf("不支持的版本号 %q", raw)
		}
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 {
			return version{}, fmt.Errorf("不支持的版本号 %q", raw)
		}
		numbers[i] = number
	}
	return version{major: numbers[0], minor: numbers[1], patch: numbers[2], pre: pre}, nil
}

func compareVersion(a, b version) int {
	if a.major != b.major {
		if a.major < b.major {
			return -1
		}
		return 1
	}
	if a.minor != b.minor {
		if a.minor < b.minor {
			return -1
		}
		return 1
	}
	if a.patch != b.patch {
		if a.patch < b.patch {
			return -1
		}
		return 1
	}
	switch {
	case a.pre == b.pre:
		return 0
	case a.pre == "":
		return 1
	case b.pre == "":
		return -1
	case a.pre < b.pre:
		return -1
	default:
		return 1
	}
}

func trimVersion(raw string) string {
	value := strings.TrimSpace(raw)
	if len(value) > 0 && (value[0] == 'v' || value[0] == 'V') {
		return value[1:]
	}
	return value
}
