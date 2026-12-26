package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"wordling/internal/logging"
)

const (
	copyBuffer   = 256 * 1024
	emitInterval = 150 * time.Millisecond
)

// filePath 返回更新包缓存路径；u.dir 为空时使用用户缓存目录下的 wordling/updates。
func (u *updater) filePath(info UpdateInfo) (string, error) {
	dir, err := u.downloadDir()
	if err != nil {
		return "", err
	}
	name := safeName(info.LatestVersion)
	if name == "" {
		name = "unknown"
	}
	return filepath.Join(dir, fmt.Sprintf("wordling-v%s-%s-installer.exe", name, runtime.GOARCH)), nil
}

// downloadDir 创建并返回缓存目录；调用者提供 u.dir 可覆盖默认位置。
func (u *updater) downloadDir() (string, error) {
	if dir := strings.TrimSpace(u.dir); dir != "" {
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

// cachedFile 检查已缓存的安装包是否完整；返回路径和是否存在可用文件。
func (u *updater) cachedFile(info UpdateInfo) (string, bool) {
	path, err := u.filePath(info)
	if err != nil {
		logging.Warnf("检查已下载更新包失败: %v", err)
		return "", false
	}
	valid, err := fileMatches(path, info.AssetSize, info.Digest)
	if err != nil {
		logging.Warnf("校验已下载更新包失败: %v", err)
		return "", false
	}
	return path, valid
}

// fileMatches 校验文件大小和 SHA-256 摘要；size 或 digest 可为 0/空，但两者不能同时缺失。
func fileMatches(path string, size int64, digest string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, nil
	}
	if size > 0 && info.Size() != size {
		return false, nil
	}
	expected, err := parseDigest(digest)
	if err != nil {
		return false, err
	}
	if size <= 0 && expected == "" {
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
	actual := hex.EncodeToString(hasher.Sum(nil))
	return strings.EqualFold(actual, expected), nil
}

// parseDigest 解析 sha256:<hex>；空摘要返回空字符串，不视为错误。
func parseDigest(digest string) (string, error) {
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

// downloadFile 将 info 指向的安装包下载到 path，校验大小和 SHA-256；onProgress 可为 nil。
func downloadFile(ctx context.Context, client *http.Client, info UpdateInfo, path string, onProgress func(UpdateProgress)) error {
	expected, err := parseDigest(info.Digest)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, info.DownloadURL, nil)
	if err != nil {
		return fmt.Errorf("创建更新下载请求失败: %w", err)
	}
	req.Header.Set("User-Agent", userAgent)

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

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建更新目录失败: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("创建更新包文件失败: %w", err)
	}
	defer file.Close()

	total := info.AssetSize
	if total <= 0 {
		total = resp.ContentLength
		if total < 0 {
			total = 0
		}
	}
	lastPercent := -1
	lastSeen := time.Time{}
	report := func(downloaded int64, force bool) {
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
		if !force && percent == lastPercent && time.Since(lastSeen) < emitInterval {
			return
		}
		lastPercent = percent
		lastSeen = time.Now()
		onProgress(UpdateProgress{
			Phase:      "downloading",
			Downloaded: downloaded,
			Total:      total,
			Percent:    percent,
		})
	}

	report(0, true)
	hasher := sha256.New()
	buffer := make([]byte, copyBuffer)
	var downloaded int64
	for {
		n, readErr := resp.Body.Read(buffer)
		if n > 0 {
			if _, err := file.Write(buffer[:n]); err != nil {
				return fmt.Errorf("写入更新包失败: %w", err)
			}
			_, _ = hasher.Write(buffer[:n])
			downloaded += int64(n)
			report(downloaded, false)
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
		return fmt.Errorf("关闭更新包失败: %w", err)
	}

	if info.AssetSize > 0 && downloaded != info.AssetSize {
		return fmt.Errorf("更新包大小不匹配: 实际 %d 字节，期望 %d 字节", downloaded, info.AssetSize)
	}
	if resp.ContentLength >= 0 && resp.ContentLength != downloaded {
		return fmt.Errorf("更新包下载不完整: 实际 %d 字节，响应声明 %d 字节", downloaded, resp.ContentLength)
	}
	if onProgress != nil {
		onProgress(UpdateProgress{Phase: "verifying", Downloaded: downloaded, Total: total, Percent: 100})
	}
	actual := hex.EncodeToString(hasher.Sum(nil))
	if expected == "" {
		logging.Warnf("更新包未提供 SHA-256 摘要，仅校验了文件大小")
	} else if !strings.EqualFold(actual, expected) {
		return errors.New("更新包 SHA-256 校验失败")
	}
	return nil
}

// safeName 移除文件名中不允许的字符，输入为空时返回空字符串。
func safeName(value string) string {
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
