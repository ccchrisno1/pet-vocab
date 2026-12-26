package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"wordling/internal/logging"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	updateAPIEndpoint          = "https://api.github.com/repos/ccchrisno1/wordling/releases/latest"
	updateUserAgent            = "wordling-updater"
	updateProgressEventName    = "update:progress"
	updateDownloadBufferSize   = 256 * 1024
	updateProgressEmitInterval = 150 * time.Millisecond
)

var defaultUpdateHTTPClient = &http.Client{}

// UpdateInfo 是设置页“检查更新”返回给前端的信息。
type UpdateInfo struct {
	CurrentVersion string `json:"currentVersion"`
	LatestVersion  string `json:"latestVersion"`
	LatestTag      string `json:"latestTag"`
	HasUpdate      bool   `json:"hasUpdate"`
	ReleaseName    string `json:"releaseName"`
	ReleaseNotes   string `json:"releaseNotes"`
	ReleaseURL     string `json:"releaseUrl"`
	PublishedAt    string `json:"publishedAt"`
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

type githubRelease struct {
	TagName     string        `json:"tag_name"`
	Name        string        `json:"name"`
	Body        string        `json:"body"`
	HTMLURL     string        `json:"html_url"`
	PublishedAt string        `json:"published_at"`
	Assets      []githubAsset `json:"assets"`
}

type githubAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	Digest             string `json:"digest"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type parsedVersion struct {
	major      int
	minor      int
	patch      int
	prerelease string
}

// CheckForUpdate 查询 GitHub 最新 Release，并比较当前版本。
func (a *App) CheckForUpdate() (UpdateInfo, error) {
	a.updateMu.Lock()
	if a.updateChecking || a.updateDownloading || a.updateInstalling {
		a.updateMu.Unlock()
		return UpdateInfo{}, errors.New("更新检查或下载正在进行中，请稍候")
	}
	a.updateChecking = true
	a.updateMu.Unlock()

	defer func() {
		a.updateMu.Lock()
		a.updateChecking = false
		a.updateMu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	release, err := fetchLatestRelease(ctx, a.updateHTTPClient(), a.updateAPIEndpoint())
	if err != nil {
		return UpdateInfo{}, err
	}
	info, err := buildUpdateInfo(appVersion, release)
	if err != nil {
		return UpdateInfo{}, err
	}

	downloadedPath := ""
	if info.HasUpdate {
		if path, ok := a.existingUpdateFile(info); ok {
			info.Downloaded = true
			downloadedPath = path
		}
	}

	a.updateMu.Lock()
	if a.updateDownloadedVersion != info.LatestVersion {
		a.updateDownloadedPath = ""
		a.updateDownloadedVersion = ""
	}
	if downloadedPath != "" {
		a.updateDownloadedPath = downloadedPath
		a.updateDownloadedVersion = info.LatestVersion
	}
	a.updateInfo = info
	a.updateInfoReady = true
	a.updateMu.Unlock()

	if info.HasUpdate {
		logging.Infof("发现新版本: v%s，当前版本 %s", info.LatestVersion, info.CurrentVersion)
	} else {
		logging.Infof("检查更新完成，当前版本 %s 已是最新（GitHub 最新发布 %s）", info.CurrentVersion, info.LatestTag)
	}
	return info, nil
}

// DownloadUpdate 下载并校验最新 Release 的 Windows 安装包。
func (a *App) DownloadUpdate() error {
	a.updateMu.Lock()
	if a.updateInstalling {
		a.updateMu.Unlock()
		return errors.New("正在启动更新安装程序")
	}
	if a.updateDownloading {
		a.updateMu.Unlock()
		return errors.New("更新包正在下载")
	}
	if a.updateChecking {
		a.updateMu.Unlock()
		return errors.New("正在检查更新，请稍候")
	}
	if !a.updateInfoReady || !a.updateInfo.HasUpdate {
		a.updateMu.Unlock()
		return errors.New("当前没有可下载的更新")
	}
	info := a.updateInfo
	a.updateDownloading = true
	ctx, cancel := context.WithCancel(context.Background())
	a.updateDownloadCancel = cancel
	a.updateMu.Unlock()

	defer func() {
		cancel()
		a.updateMu.Lock()
		a.updateDownloading = false
		a.updateDownloadCancel = nil
		a.updateMu.Unlock()
	}()

	if strings.TrimSpace(info.DownloadURL) == "" {
		return errors.New("更新包下载地址为空")
	}
	destination, err := a.updateFileDestination(info)
	if err != nil {
		return err
	}

	if valid, matchErr := updateFileMatches(destination, info.AssetSize, info.Digest); matchErr == nil && valid {
		a.markUpdateDownloaded(info, destination)
		a.emitUpdateProgress(UpdateProgress{
			Phase:      "downloaded",
			Downloaded: info.AssetSize,
			Total:      info.AssetSize,
			Percent:    100,
		})
		return nil
	}
	if err := os.Remove(destination); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("清理旧更新包失败: %w", err)
	}

	partPath := destination + ".part"
	_ = os.Remove(partPath)
	a.emitUpdateProgress(UpdateProgress{Phase: "downloading"})
	logging.Infof("开始下载更新包: %s", info.DownloadURL)
	if err := downloadUpdateFile(ctx, a.updateHTTPClient(), info, partPath, a.emitUpdateProgress); err != nil {
		_ = os.Remove(partPath)
		if ctx.Err() != nil {
			return errors.New("下载已取消")
		}
		return err
	}
	if err := os.Rename(partPath, destination); err != nil {
		_ = os.Remove(partPath)
		return fmt.Errorf("保存更新包失败: %w", err)
	}

	a.markUpdateDownloaded(info, destination)
	logging.Infof("更新包下载并校验完成: %s", destination)
	a.emitUpdateProgress(UpdateProgress{
		Phase:      "downloaded",
		Downloaded: info.AssetSize,
		Total:      info.AssetSize,
		Percent:    100,
	})
	return nil
}

// CancelUpdateDownload 取消正在进行的更新包下载。
func (a *App) CancelUpdateDownload() {
	a.updateMu.Lock()
	cancel := a.updateDownloadCancel
	a.updateMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// InstallUpdate 关闭桌宠和设置窗口，并在它们退出后启动安装程序。
func (a *App) InstallUpdate() error {
	a.updateMu.Lock()
	if a.updateInstalling {
		a.updateMu.Unlock()
		return errors.New("正在启动更新安装程序")
	}
	if a.updateDownloading || a.updateChecking {
		a.updateMu.Unlock()
		return errors.New("更新检查或下载尚未完成")
	}
	if !a.updateInfoReady || !a.updateInfo.HasUpdate {
		a.updateMu.Unlock()
		return errors.New("当前没有已下载的更新")
	}
	info := a.updateInfo
	installerPath := a.updateDownloadedPath
	if installerPath == "" {
		a.updateMu.Unlock()
		return errors.New("请先下载更新包")
	}
	a.updateInstalling = true
	a.updateMu.Unlock()

	fail := func(err error) error {
		a.updateMu.Lock()
		a.updateInstalling = false
		a.updateMu.Unlock()
		return err
	}

	valid, err := updateFileMatches(installerPath, info.AssetSize, info.Digest)
	if err != nil {
		return fail(fmt.Errorf("校验更新包失败: %w", err))
	}
	if !valid {
		return fail(errors.New("更新包不存在或已损坏，请重新下载"))
	}
	if err := installDownloadedUpdate(a, installerPath); err != nil {
		return fail(err)
	}
	return nil
}

func (a *App) updateHTTPClient() *http.Client {
	if a.updateHTTPClientOverride != nil {
		return a.updateHTTPClientOverride
	}
	return defaultUpdateHTTPClient
}

func (a *App) updateAPIEndpoint() string {
	if endpoint := strings.TrimSpace(a.updateAPIURL); endpoint != "" {
		return endpoint
	}
	return updateAPIEndpoint
}

func (a *App) updateFileDestination(info UpdateInfo) (string, error) {
	dir, err := a.updateDownloadDirectory()
	if err != nil {
		return "", err
	}
	version := sanitizeFilenamePart(info.LatestVersion)
	if version == "" {
		version = "unknown"
	}
	return filepath.Join(dir, fmt.Sprintf("wordling-v%s-%s-installer.exe", version, runtime.GOARCH)), nil
}

func (a *App) updateDownloadDirectory() (string, error) {
	if dir := strings.TrimSpace(a.updateDir); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", fmt.Errorf("创建更新目录失败: %w", err)
		}
		return filepath.Clean(dir), nil
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("定位本地缓存目录失败: %w", err)
	}
	dir := filepath.Join(base, "wordling", "updates")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("创建更新目录失败: %w", err)
	}
	return dir, nil
}

func (a *App) existingUpdateFile(info UpdateInfo) (string, bool) {
	if !info.HasUpdate {
		return "", false
	}
	path, err := a.updateFileDestination(info)
	if err != nil {
		logging.Warnf("检查已下载更新包失败: %v", err)
		return "", false
	}
	valid, err := updateFileMatches(path, info.AssetSize, info.Digest)
	if err != nil {
		logging.Warnf("校验已下载更新包失败: %v", err)
		return "", false
	}
	return path, valid
}

func (a *App) markUpdateDownloaded(info UpdateInfo, path string) {
	a.updateMu.Lock()
	a.updateDownloadedPath = path
	a.updateDownloadedVersion = info.LatestVersion
	a.updateInfo.Downloaded = true
	a.updateMu.Unlock()
}

func (a *App) emitUpdateProgress(progress UpdateProgress) {
	if a.ctx != nil {
		wailsruntime.EventsEmit(a.ctx, updateProgressEventName, progress)
	}
}

func fetchLatestRelease(ctx context.Context, client *http.Client, endpoint string) (githubRelease, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return githubRelease{}, fmt.Errorf("创建更新检查请求失败: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", updateUserAgent)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")

	resp, err := client.Do(req)
	if err != nil {
		return githubRelease{}, fmt.Errorf("请求 GitHub Release 失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return githubRelease{}, fmt.Errorf("读取 GitHub Release 响应失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		var payload struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(body, &payload)
		if payload.Message != "" {
			return githubRelease{}, fmt.Errorf("GitHub Release 接口返回 HTTP %d: %s", resp.StatusCode, payload.Message)
		}
		return githubRelease{}, fmt.Errorf("GitHub Release 接口返回 HTTP %d", resp.StatusCode)
	}

	var release githubRelease
	if err := json.Unmarshal(body, &release); err != nil {
		return githubRelease{}, fmt.Errorf("解析 GitHub Release 失败: %w", err)
	}
	if strings.TrimSpace(release.TagName) == "" {
		return githubRelease{}, errors.New("GitHub Release 缺少 tag_name")
	}
	return release, nil
}

func buildUpdateInfo(current string, release githubRelease) (UpdateInfo, error) {
	currentVersion, err := parseVersion(current)
	if err != nil {
		return UpdateInfo{}, fmt.Errorf("当前版本号无效: %w", err)
	}
	latestVersion, err := parseVersion(release.TagName)
	if err != nil {
		return UpdateInfo{}, fmt.Errorf("GitHub Release 标签不是有效版本号: %w", err)
	}

	tag := strings.TrimSpace(release.TagName)
	info := UpdateInfo{
		CurrentVersion: normalizeVersionLabel(current),
		LatestVersion:  normalizeVersionLabel(tag),
		LatestTag:      tag,
		HasUpdate:      compareVersions(currentVersion, latestVersion) < 0,
		ReleaseName:    strings.TrimSpace(release.Name),
		ReleaseNotes:   strings.TrimSpace(release.Body),
		ReleaseURL:     strings.TrimSpace(release.HTMLURL),
		PublishedAt:    strings.TrimSpace(release.PublishedAt),
	}
	if info.ReleaseName == "" {
		info.ReleaseName = tag
	}

	if asset, ok := selectUpdateAsset(release.Assets); ok {
		if _, err := parseSHA256Digest(asset.Digest); err != nil {
			return UpdateInfo{}, err
		}
		if asset.Size <= 0 && strings.TrimSpace(asset.Digest) == "" {
			return UpdateInfo{}, errors.New("GitHub Release 安装包缺少文件大小和 SHA-256 摘要")
		}
		if strings.TrimSpace(asset.BrowserDownloadURL) == "" {
			return UpdateInfo{}, errors.New("GitHub Release 安装包缺少下载地址")
		}
		info.AssetName = asset.Name
		info.AssetSize = asset.Size
		info.Digest = strings.TrimSpace(asset.Digest)
		info.DownloadURL = strings.TrimSpace(asset.BrowserDownloadURL)
	} else if info.HasUpdate {
		return UpdateInfo{}, fmt.Errorf("GitHub Release %s 未找到适用于当前系统的 Windows 安装包", tag)
	}
	return info, nil
}

func selectUpdateAsset(assets []githubAsset) (githubAsset, bool) {
	arch := runtime.GOARCH
	exactNames := []string{
		"wordling-" + arch + "-installer.exe",
		"pet-vocab-" + arch + "-installer.exe",
	}
	for _, wanted := range exactNames {
		for _, asset := range assets {
			if strings.EqualFold(strings.TrimSpace(asset.Name), wanted) {
				return asset, true
			}
		}
	}

	archTokens := []string{arch}
	if arch == "amd64" {
		archTokens = append(archTokens, "x64", "x86_64")
	}
	for _, asset := range assets {
		name := strings.ToLower(strings.TrimSpace(asset.Name))
		if !strings.HasSuffix(name, ".exe") || !strings.Contains(name, "installer") {
			continue
		}
		for _, token := range archTokens {
			if strings.Contains(name, token) {
				return asset, true
			}
		}
	}
	return githubAsset{}, false
}

func parseVersion(raw string) (parsedVersion, error) {
	value := normalizeVersionLabel(raw)
	if i := strings.IndexByte(value, '+'); i >= 0 {
		value = value[:i]
	}
	prerelease := ""
	if i := strings.IndexByte(value, '-'); i >= 0 {
		prerelease = strings.TrimSpace(value[i+1:])
		value = value[:i]
	}
	if value == "" {
		return parsedVersion{}, errors.New("版本号为空")
	}
	parts := strings.Split(value, ".")
	if len(parts) > 3 {
		return parsedVersion{}, fmt.Errorf("不支持的版本号 %q", raw)
	}
	numbers := [3]int{}
	for i, part := range parts {
		if part == "" {
			return parsedVersion{}, fmt.Errorf("不支持的版本号 %q", raw)
		}
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 {
			return parsedVersion{}, fmt.Errorf("不支持的版本号 %q", raw)
		}
		numbers[i] = number
	}
	return parsedVersion{
		major:      numbers[0],
		minor:      numbers[1],
		patch:      numbers[2],
		prerelease: prerelease,
	}, nil
}

func compareVersions(a, b parsedVersion) int {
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
	case a.prerelease == b.prerelease:
		return 0
	case a.prerelease == "":
		return 1
	case b.prerelease == "":
		return -1
	case a.prerelease < b.prerelease:
		return -1
	default:
		return 1
	}
}

func normalizeVersionLabel(raw string) string {
	value := strings.TrimSpace(raw)
	if len(value) > 0 && (value[0] == 'v' || value[0] == 'V') {
		return value[1:]
	}
	return value
}

func parseSHA256Digest(digest string) (string, error) {
	value := strings.TrimSpace(digest)
	if value == "" {
		return "", nil
	}
	lower := strings.ToLower(value)
	if !strings.HasPrefix(lower, "sha256:") {
		return "", fmt.Errorf("不支持的更新包摘要格式: %s", digest)
	}
	hexPart := strings.TrimPrefix(lower, "sha256:")
	decoded, err := hex.DecodeString(hexPart)
	if err != nil || len(decoded) != sha256.Size {
		return "", errors.New("更新包 SHA-256 摘要格式无效")
	}
	return hexPart, nil
}

func updateFileMatches(path string, expectedSize int64, digest string) (bool, error) {
	fileInfo, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if !fileInfo.Mode().IsRegular() {
		return false, nil
	}
	if expectedSize > 0 && fileInfo.Size() != expectedSize {
		return false, nil
	}
	expectedHash, err := parseSHA256Digest(digest)
	if err != nil {
		return false, err
	}
	if expectedSize <= 0 && expectedHash == "" {
		return false, nil
	}

	file, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer file.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return false, err
	}
	return strings.EqualFold(hex.EncodeToString(hasher.Sum(nil)), expectedHash), nil
}

func downloadUpdateFile(ctx context.Context, client *http.Client, info UpdateInfo, partPath string, onProgress func(UpdateProgress)) error {
	expectedHash, err := parseSHA256Digest(info.Digest)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.DownloadURL, nil)
	if err != nil {
		return fmt.Errorf("创建更新下载请求失败: %w", err)
	}
	req.Header.Set("User-Agent", updateUserAgent)

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("下载更新包失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		if message := strings.TrimSpace(string(body)); message != "" {
			return fmt.Errorf("下载更新包失败: HTTP %d %s", resp.StatusCode, message)
		}
		return fmt.Errorf("下载更新包失败: HTTP %d", resp.StatusCode)
	}

	if err := os.MkdirAll(filepath.Dir(partPath), 0o755); err != nil {
		return fmt.Errorf("创建更新目录失败: %w", err)
	}
	file, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("创建更新包文件失败: %w", err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = file.Close()
		}
	}()

	total := info.AssetSize
	if total <= 0 {
		total = resp.ContentLength
		if total < 0 {
			total = 0
		}
	}
	emit := func(force bool, lastPercent *int, lastEmit *time.Time, downloaded int64) {
		if onProgress == nil {
			return
		}
		percent := 0
		if total > 0 {
			percent = int(downloaded * 100 / total)
			if percent > 100 {
				percent = 100
			}
		}
		now := time.Now()
		if !force && percent == *lastPercent && now.Sub(*lastEmit) < updateProgressEmitInterval {
			return
		}
		*lastPercent = percent
		*lastEmit = now
		onProgress(UpdateProgress{
			Phase:      "downloading",
			Downloaded: downloaded,
			Total:      total,
			Percent:    percent,
		})
	}
	hasher := sha256.New()
	buffer := make([]byte, updateDownloadBufferSize)
	var downloaded int64
	lastPercent := -1
	lastEmit := time.Time{}
	emit(true, &lastPercent, &lastEmit, 0)
	for {
		n, readErr := resp.Body.Read(buffer)
		if n > 0 {
			if _, err := file.Write(buffer[:n]); err != nil {
				return fmt.Errorf("写入更新包失败: %w", err)
			}
			_, _ = hasher.Write(buffer[:n])
			downloaded += int64(n)
			emit(false, &lastPercent, &lastEmit, downloaded)
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("读取更新包失败: %w", readErr)
		}
	}
	if err := file.Sync(); err != nil {
		return fmt.Errorf("写入更新包失败: %w", err)
	}
	if err := file.Close(); err != nil {
		closed = true
		return fmt.Errorf("关闭更新包失败: %w", err)
	}
	closed = true

	if info.AssetSize > 0 && downloaded != info.AssetSize {
		return fmt.Errorf("更新包大小不匹配: 实际 %d 字节，期望 %d 字节", downloaded, info.AssetSize)
	}
	if resp.ContentLength >= 0 && resp.ContentLength != downloaded {
		return fmt.Errorf("更新包下载不完整: 实际 %d 字节，响应声明 %d 字节", downloaded, resp.ContentLength)
	}
	if onProgress != nil {
		onProgress(UpdateProgress{Phase: "verifying", Downloaded: downloaded, Total: total, Percent: 100})
	}
	actualHash := hex.EncodeToString(hasher.Sum(nil))
	if expectedHash == "" {
		logging.Warnf("更新包未提供 SHA-256 摘要，仅校验了文件大小")
	} else if !strings.EqualFold(actualHash, expectedHash) {
		return errors.New("更新包 SHA-256 校验失败")
	}
	return nil
}

func sanitizeFilenamePart(value string) string {
	var builder strings.Builder
	for _, r := range strings.TrimSpace(value) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			builder.WriteRune(r)
		default:
			builder.WriteByte('_')
		}
	}
	return strings.Trim(builder.String(), ".")
}
