package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"wordling/internal/logging"

	wailsruntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const progressEvent = "update:progress"

// updater 保存一次设置窗口生命周期内的更新状态。
type updater struct {
	mu          sync.Mutex
	client      *http.Client
	endpoint    string
	dir         string
	checking    bool
	downloading bool
	installing  bool
	info        UpdateInfo
	stop        context.CancelFunc
	path        string
}

// CheckUpdate 查询 GitHub 最新 Release 并与当前版本比较；返回当前版本、最新版本和下载信息。
func (a *App) CheckUpdate() (UpdateInfo, error) {
	return a.update.check(appVersion)
}

// DownloadUpdate 下载已检查到的更新包；下载进度通过 update:progress 事件发送给前端。
func (a *App) DownloadUpdate() error {
	return a.update.download(a.emitProgress)
}

// CancelUpdate 取消当前下载。
func (a *App) CancelUpdate() {
	a.update.cancel()
}

// InstallUpdate 校验已下载的安装包，并在应用退出后启动安装程序。
func (a *App) InstallUpdate() error {
	return a.update.install(func(path string) error {
		return runInstaller(a, path)
	})
}

func (a *App) emitProgress(progress UpdateProgress) {
	if a.ctx != nil {
		wailsruntime.EventsEmit(a.ctx, progressEvent, progress)
	}
}

// httpClient 返回测试指定的客户端，未指定时使用默认客户端。
func (u *updater) httpClient() *http.Client {
	if u.client != nil {
		return u.client
	}
	return http.DefaultClient
}

// apiURL 返回测试指定的接口地址，未指定时使用默认 Release 地址。
func (u *updater) apiURL() string {
	if endpoint := strings.TrimSpace(u.endpoint); endpoint != "" {
		return endpoint
	}
	return releaseAPI
}

// check 读取最新 Release 并更新缓存信息；已有有效安装包时会把 Downloaded 置为 true。
func (u *updater) check(current string) (UpdateInfo, error) {
	u.mu.Lock()
	if u.checking || u.downloading || u.installing {
		u.mu.Unlock()
		return UpdateInfo{}, errors.New("更新检查或下载正在进行中，请稍候")
	}
	u.checking = true
	u.mu.Unlock()

	defer func() {
		u.mu.Lock()
		u.checking = false
		u.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	rel, err := fetchRelease(ctx, u.httpClient(), u.apiURL())
	if err != nil {
		return UpdateInfo{}, err
	}
	info, err := buildInfo(current, rel)
	if err != nil {
		return UpdateInfo{}, err
	}

	path, cached := u.cachedFile(info)
	if cached {
		info.Downloaded = true
	}

	u.mu.Lock()
	u.info = info
	if cached {
		u.path = path
	} else {
		u.path = ""
	}
	u.mu.Unlock()

	if info.HasUpdate {
		logging.Infof("发现新版本: v%s，当前版本 %s", info.LatestVersion, info.CurrentVersion)
	} else {
		logging.Infof("检查更新完成，当前版本 %s 已是最新（GitHub 最新发布 v%s）", info.CurrentVersion, info.LatestVersion)
	}
	return info, nil
}

// download 下载当前更新包；info 来自最近一次 check，notify 用于发送进度。
func (u *updater) download(notify func(UpdateProgress)) error {
	u.mu.Lock()
	if u.installing {
		u.mu.Unlock()
		return errors.New("正在启动更新安装程序")
	}
	if u.downloading {
		u.mu.Unlock()
		return errors.New("更新包正在下载")
	}
	if u.checking {
		u.mu.Unlock()
		return errors.New("正在检查更新，请稍候")
	}
	if !u.info.HasUpdate {
		u.mu.Unlock()
		return errors.New("当前没有可下载的更新")
	}
	info := u.info
	u.downloading = true
	ctx, cancel := context.WithCancel(context.Background())
	u.stop = cancel
	u.mu.Unlock()

	defer func() {
		cancel()
		u.mu.Lock()
		u.downloading = false
		u.stop = nil
		u.mu.Unlock()
	}()

	if strings.TrimSpace(info.DownloadURL) == "" {
		return errors.New("更新包下载地址为空")
	}
	path, err := u.filePath(info)
	if err != nil {
		return err
	}
	if valid, matchErr := fileMatches(path, info.AssetSize, info.Digest); matchErr == nil && valid {
		u.markReady(info, path)
		notify(doneProgress(info.AssetSize))
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("清理旧更新包失败: %w", err)
	}

	part := path + ".part"
	_ = os.Remove(part)
	notify(UpdateProgress{Phase: "downloading"})
	logging.Infof("开始下载更新包: %s", info.DownloadURL)
	if err := downloadFile(ctx, u.httpClient(), info, part, notify); err != nil {
		_ = os.Remove(part)
		if ctx.Err() != nil {
			return errors.New("下载已取消")
		}
		return err
	}
	if err := os.Rename(part, path); err != nil {
		_ = os.Remove(part)
		return fmt.Errorf("保存更新包失败: %w", err)
	}

	u.markReady(info, path)
	logging.Infof("更新包下载并校验完成: %s", path)
	notify(doneProgress(info.AssetSize))
	return nil
}

func (u *updater) cancel() {
	u.mu.Lock()
	cancel := u.stop
	u.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// install 校验缓存安装包并调用 launch；launch 返回错误时会恢复可重试状态。
func (u *updater) install(launch func(string) error) error {
	u.mu.Lock()
	if u.installing {
		u.mu.Unlock()
		return errors.New("正在启动更新安装程序")
	}
	if u.downloading || u.checking {
		u.mu.Unlock()
		return errors.New("更新检查或下载尚未完成")
	}
	if !u.info.HasUpdate {
		u.mu.Unlock()
		return errors.New("当前没有已下载的更新")
	}
	info := u.info
	path := u.path
	if path == "" {
		u.mu.Unlock()
		return errors.New("请先下载更新包")
	}
	u.installing = true
	u.mu.Unlock()

	fail := func(err error) error {
		u.mu.Lock()
		u.installing = false
		u.mu.Unlock()
		return err
	}

	valid, err := fileMatches(path, info.AssetSize, info.Digest)
	if err != nil {
		return fail(fmt.Errorf("校验更新包失败: %w", err))
	}
	if !valid {
		return fail(errors.New("更新包不存在或已损坏，请重新下载"))
	}
	if err := launch(path); err != nil {
		return fail(err)
	}
	return nil
}

// markReady 记录已下载的安装包路径并更新 Downloaded 状态。
func (u *updater) markReady(info UpdateInfo, path string) {
	u.mu.Lock()
	u.path = path
	u.info.Downloaded = true
	u.mu.Unlock()
}

// doneProgress 构造下载完成事件；total 为安装包总字节数。
func doneProgress(total int64) UpdateProgress {
	return UpdateProgress{
		Phase:      "downloaded",
		Downloaded: total,
		Total:      total,
		Percent:    100,
	}
}
