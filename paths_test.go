package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestAppDatabasePathMigratesLegacyDatabase(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows 用户数据目录测试")
	}
	base := t.TempDir()
	appData := filepath.Join(base, "AppData")
	t.Setenv("APPDATA", appData)

	oldDir := filepath.Join(base, "old-install")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(oldDir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)

	legacyContent := []byte("legacy sqlite database placeholder")
	if err := os.WriteFile(filepath.Join(oldDir, dbFileName), legacyContent, 0o644); err != nil {
		t.Fatal(err)
	}

	dbFile, err := appDatabasePath()
	if err != nil {
		t.Fatalf("appDatabasePath() error = %v", err)
	}
	want := filepath.Join(appData, appDataFolderName, dbFileName)
	if filepath.Clean(dbFile) != filepath.Clean(want) {
		t.Fatalf("appDatabasePath() = %q, want %q", dbFile, want)
	}
	got, err := os.ReadFile(dbFile)
	if err != nil {
		t.Fatalf("读取迁移后的数据库失败: %v", err)
	}
	if string(got) != string(legacyContent) {
		t.Fatalf("迁移后的数据库内容不一致")
	}

	// 新位置已经存在数据库时不能被旧文件覆盖。
	if err := os.WriteFile(filepath.Join(oldDir, dbFileName), []byte("should not overwrite"), 0o644); err != nil {
		t.Fatal(err)
	}
	dbFile2, err := appDatabasePath()
	if err != nil || filepath.Clean(dbFile2) != filepath.Clean(want) {
		t.Fatalf("第二次解析路径 = %q, err=%v", dbFile2, err)
	}
	got2, err := os.ReadFile(dbFile2)
	if err != nil || string(got2) != string(legacyContent) {
		t.Fatalf("已有数据库不应被旧文件覆盖: content=%q err=%v", got2, err)
	}
}

func TestAppDatabasePathWithoutLegacyDatabase(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows 用户数据目录测试")
	}
	base := t.TempDir()
	appData := filepath.Join(base, "AppData")
	t.Setenv("APPDATA", appData)

	emptyDir := filepath.Join(base, "empty")
	if err := os.MkdirAll(emptyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(emptyDir); err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(wd)

	dbFile, err := appDatabasePath()
	if err != nil {
		t.Fatalf("appDatabasePath() error = %v", err)
	}
	want := filepath.Join(appData, appDataFolderName, dbFileName)
	if filepath.Clean(dbFile) != filepath.Clean(want) {
		t.Fatalf("appDatabasePath() = %q, want %q", dbFile, want)
	}
	if _, err := os.Stat(filepath.Dir(dbFile)); err != nil {
		t.Fatalf("应用数据目录应已创建: %v", err)
	}
}
