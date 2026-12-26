package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func payload() []byte {
	return bytes.Repeat([]byte("wordling update payload "), 12000)
}

func digestOf(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func installerAsset(data []byte, url string) asset {
	return asset{
		Name:   fmt.Sprintf("wordling-%s-installer.exe", runtime.GOARCH),
		Size:   int64(len(data)),
		Digest: digestOf(data),
		URL:    url,
	}
}

func makeRelease(tag string, assets ...asset) release {
	return release{
		Tag:    tag,
		Notes:  "test release notes",
		URL:    "https://example.test/releases/" + tag,
		Assets: assets,
	}
}

func TestVersionComparison(t *testing.T) {
	item := installerAsset([]byte("x"), "https://example.test/installer.exe")
	tests := []struct {
		name    string
		current string
		latest  string
		want    bool
	}{
		{name: "same", current: "0.2.2", latest: "v0.2.2", want: false},
		{name: "newer patch", current: "0.2.2", latest: "v0.2.3", want: true},
		{name: "older latest", current: "0.2.2", latest: "v0.2.1", want: false},
		{name: "stable over prerelease", current: "0.2.2", latest: "v0.2.2-beta.1", want: false},
		{name: "prerelease to stable", current: "0.2.2-beta.1", latest: "v0.2.2", want: true},
		{name: "missing v", current: "0.2.2", latest: "0.3", want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info, err := buildInfo(tt.current, makeRelease(tt.latest, item))
			if err != nil {
				t.Fatalf("buildInfo error: %v", err)
			}
			if info.HasUpdate != tt.want {
				t.Fatalf("HasUpdate = %v, want %v", info.HasUpdate, tt.want)
			}
		})
	}
}

func TestVersionComparisonRejectsInvalidVersion(t *testing.T) {
	item := installerAsset([]byte("x"), "https://example.test/installer.exe")
	if _, err := buildInfo("not-a-version", makeRelease("v0.2.3", item)); err == nil {
		t.Fatal("expected invalid current version error")
	}
	if _, err := buildInfo("0.2.2", makeRelease("vnext", item)); err == nil {
		t.Fatal("expected invalid release tag error")
	}
}

func TestSelectAsset(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("amd64 asset selection test")
	}
	assets := []asset{
		{Name: "wordling-arm64-installer.exe"},
		{Name: "wordling-amd64-installer.exe"},
		{Name: "pet-vocab-amd64-installer.exe"},
	}
	item, ok := selectAsset(assets)
	if !ok || item.Name != "wordling-amd64-installer.exe" {
		t.Fatalf("selectAsset = %+v, %v", item, ok)
	}

	if _, ok := selectAsset([]asset{{Name: "wordling.exe"}}); ok {
		t.Fatal("standalone exe should not be selected as installer")
	}
}

func TestBuildInfoRequiresAsset(t *testing.T) {
	if _, err := buildInfo("0.2.2", makeRelease("v0.2.3")); err == nil {
		t.Fatal("expected missing asset error when an update is available")
	}
	item := installerAsset([]byte("x"), "")
	if _, err := buildInfo("0.2.2", makeRelease("v0.2.3", item)); err == nil {
		t.Fatal("expected missing download URL error")
	}
	info, err := buildInfo("0.2.2", makeRelease("v0.2.1"))
	if err != nil {
		t.Fatalf("no-update release should not require asset: %v", err)
	}
	if info.HasUpdate {
		t.Fatal("older release must not be reported as an update")
	}
}

func TestParseDigest(t *testing.T) {
	valid := "sha256:" + strings.Repeat("ab", 32)
	hash, err := parseDigest(valid)
	if err != nil {
		t.Fatalf("parseDigest(valid) error: %v", err)
	}
	if hash != strings.Repeat("ab", 32) {
		t.Fatalf("hash = %q", hash)
	}
	if _, err := parseDigest("md5:1234"); err == nil {
		t.Fatal("expected unsupported digest format error")
	}
	if _, err := parseDigest("sha256:1234"); err == nil {
		t.Fatal("expected invalid digest length error")
	}
}

func TestFetchReleaseErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"rate limited"}`, http.StatusForbidden)
	}))
	defer server.Close()

	_, err := fetchRelease(context.Background(), server.Client(), server.URL)
	if err == nil || !strings.Contains(err.Error(), "HTTP 403") || !strings.Contains(err.Error(), "rate limited") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestUpdateCheckAndDownloadWorkflow(t *testing.T) {
	data := payload()
	var rel release
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(rel)
		case "/installer.exe":
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			_, _ = w.Write(data)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	rel = makeRelease("v9.9.9", installerAsset(data, server.URL+"/installer.exe"))
	a, _ := newTestApp(t)
	a.update.endpoint = server.URL + "/releases/latest"
	a.update.dir = t.TempDir()
	a.update.client = server.Client()

	info, err := a.CheckUpdate()
	if err != nil {
		t.Fatalf("CheckUpdate error: %v", err)
	}
	if !info.HasUpdate {
		t.Fatal("expected update available")
	}
	if info.CurrentVersion != appVersion {
		t.Fatalf("current version = %q, want %q", info.CurrentVersion, appVersion)
	}
	if info.LatestVersion != "9.9.9" {
		t.Fatalf("latest version = %q", info.LatestVersion)
	}
	if info.AssetSize != int64(len(data)) || info.Digest != digestOf(data) {
		t.Fatalf("asset metadata = %d / %q", info.AssetSize, info.Digest)
	}
	if info.Downloaded {
		t.Fatal("update should not be downloaded before DownloadUpdate")
	}

	if err := a.DownloadUpdate(); err != nil {
		t.Fatalf("DownloadUpdate error: %v", err)
	}
	path, err := a.update.filePath(info)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read downloaded update: %v", err)
	}
	if !bytes.Equal(got, data) {
		t.Fatal("downloaded update content mismatch")
	}

	info, err = a.CheckUpdate()
	if err != nil {
		t.Fatalf("second CheckUpdate error: %v", err)
	}
	if !info.Downloaded {
		t.Fatal("existing valid download should be reported as downloaded")
	}
}

func TestDownloadUpdateRejectsWhenNoUpdate(t *testing.T) {
	a, _ := newTestApp(t)
	if err := a.DownloadUpdate(); err == nil {
		t.Fatal("expected error without a checked update")
	}
}

func TestInstallUpdateRejectsWithoutDownload(t *testing.T) {
	a, _ := newTestApp(t)
	if err := a.InstallUpdate(); err == nil {
		t.Fatal("expected error without a downloaded update")
	}
}

func TestInstallUpdateRejectsCorruptedDownload(t *testing.T) {
	a, _ := newTestApp(t)
	a.update.dir = t.TempDir()
	info := UpdateInfo{
		LatestVersion: "9.9.9",
		HasUpdate:     true,
		Digest:        "sha256:" + strings.Repeat("0", 64),
	}
	path, err := a.update.filePath(info)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("corrupted"), 0o600); err != nil {
		t.Fatal(err)
	}
	info.AssetSize = int64(len("corrupted"))
	a.update.mu.Lock()
	a.update.info = info
	a.update.path = path
	a.update.mu.Unlock()

	if err := a.InstallUpdate(); err == nil || !strings.Contains(err.Error(), "损坏") {
		t.Fatalf("InstallUpdate error = %v, want corruption error", err)
	}
	a.update.mu.Lock()
	installing := a.update.installing
	a.update.mu.Unlock()
	if installing {
		t.Fatal("installing should reset after failed validation")
	}
}

func TestDownloadUpdateVerifiesIntegrityAndCleansPartialFile(t *testing.T) {
	data := payload()
	var rel release
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			_ = json.NewEncoder(w).Encode(rel)
		case "/installer.exe":
			_, _ = w.Write(data)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	bad := installerAsset(data, server.URL+"/installer.exe")
	bad.Digest = "sha256:" + strings.Repeat("f", 64)
	rel = makeRelease("v9.9.9", bad)
	a, _ := newTestApp(t)
	a.update.endpoint = server.URL + "/releases/latest"
	a.update.dir = t.TempDir()
	a.update.client = server.Client()

	if _, err := a.CheckUpdate(); err != nil {
		t.Fatalf("CheckUpdate error: %v", err)
	}
	if err := a.DownloadUpdate(); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("DownloadUpdate error = %v, want SHA-256 failure", err)
	}
	entries, err := os.ReadDir(a.update.dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed download left files behind: %v", entries)
	}
}

func TestDownloadFileProgress(t *testing.T) {
	data := payload()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = w.Write(data)
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "update.exe.part")
	info := UpdateInfo{
		DownloadURL: server.URL,
		AssetSize:   int64(len(data)),
		Digest:      digestOf(data),
	}
	var phases []string
	err := downloadFile(context.Background(), server.Client(), info, path, func(progress UpdateProgress) {
		phases = append(phases, progress.Phase)
	})
	if err != nil {
		t.Fatalf("downloadFile error: %v", err)
	}
	if len(phases) < 3 || phases[0] != "downloading" || phases[len(phases)-1] != "verifying" {
		t.Fatalf("unexpected progress phases: %v", phases)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) {
		t.Fatal("file content mismatch")
	}
}

func TestDownloadFileSizeMismatch(t *testing.T) {
	data := []byte("small update")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(data)
	}))
	defer server.Close()

	path := filepath.Join(t.TempDir(), "update.exe.part")
	info := UpdateInfo{
		DownloadURL: server.URL,
		AssetSize:   int64(len(data) + 100),
		Digest:      digestOf(data),
	}
	err := downloadFile(context.Background(), server.Client(), info, path, nil)
	if err == nil || !strings.Contains(err.Error(), "大小不匹配") {
		t.Fatalf("downloadFile error = %v, want size mismatch", err)
	}
}

func TestDownloadFileCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	data := []byte("canceled")
	info := UpdateInfo{
		DownloadURL: "http://127.0.0.1:1/update.exe",
		AssetSize:   int64(len(data)),
		Digest:      digestOf(data),
	}
	err := downloadFile(ctx, http.DefaultClient, info, filepath.Join(t.TempDir(), "update.exe.part"), nil)
	if !errors.Is(err, context.Canceled) && !strings.Contains(err.Error(), "context canceled") {
		t.Fatalf("downloadFile error = %v, want canceled", err)
	}
}

func TestDownloadUpdateCanBeCanceled(t *testing.T) {
	data := payload()
	started := make(chan struct{})
	var rel release
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			_ = json.NewEncoder(w).Encode(rel)
		case "/installer.exe":
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			_, _ = w.Write(data[:1024])
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
			close(started)
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	rel = makeRelease("v9.9.9", installerAsset(data, server.URL+"/installer.exe"))
	a, _ := newTestApp(t)
	a.update.endpoint = server.URL + "/releases/latest"
	a.update.dir = t.TempDir()
	a.update.client = server.Client()
	if _, err := a.CheckUpdate(); err != nil {
		t.Fatalf("CheckUpdate error: %v", err)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- a.DownloadUpdate()
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("download did not start")
	}
	a.CancelUpdate()
	select {
	case err := <-errCh:
		if err == nil || !strings.Contains(err.Error(), "取消") {
			t.Fatalf("DownloadUpdate error = %v, want canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("DownloadUpdate did not stop after cancellation")
	}
	entries, err := os.ReadDir(a.update.dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("canceled download left files behind: %v", entries)
	}
}
