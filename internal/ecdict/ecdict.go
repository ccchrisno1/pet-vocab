// Package ecdict 提供本地 ECDICT 英汉词典查询，用于自动填充单词的词性、释义和详情。
package ecdict

import (
	"bytes"
	"compress/gzip"
	"database/sql"
	_ "embed"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	_ "modernc.org/sqlite"
)

// 数据来自 https://github.com/skywind3000/ECDICT（MIT License），
// 由 ecdict.csv（770611 条）整理成精简的本地 SQLite 查询库。
//
//go:embed data/ecdict.db.gz
var databaseGZ []byte

const (
	databaseFileName = "ecdict-v1.db"
	// databaseSize 是解压后的 SQLite 文件大小；文件缺失或不完整时会重新解压。
	databaseSize = 74227712
)

var extractMu sync.Mutex

// Entry 是 ECDICT 中一条原始词条。
type Entry struct {
	Word        string
	Phonetic    string
	Translation string
	Definition  string
	Exchange    string
	Tags        string
}

// Dictionary 是解开到本地用户目录后的只读 ECDICT 词典。
type Dictionary struct {
	db *sql.DB
}

// Open 确保内置词典已经解压到 dataDir，并打开它。
func Open(dataDir string) (*Dictionary, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, fmt.Errorf("创建词典数据目录失败: %w", err)
	}
	path := filepath.Join(dataDir, databaseFileName)
	if err := extractIfNeeded(path); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("打开本地 ECDICT 词典失败: %w", err)
	}
	db.SetMaxOpenConns(1)
	return &Dictionary{db: db}, nil
}

func extractIfNeeded(path string) error {
	if info, err := os.Stat(path); err == nil && info.Size() == databaseSize {
		return nil
	}
	extractMu.Lock()
	defer extractMu.Unlock()
	if info, err := os.Stat(path); err == nil && info.Size() == databaseSize {
		return nil
	}

	zr, err := gzip.NewReader(bytes.NewReader(databaseGZ))
	if err != nil {
		return fmt.Errorf("读取内置 ECDICT 数据失败: %w", err)
	}
	defer zr.Close()

	tmp, err := os.CreateTemp(filepath.Dir(path), "ecdict-*.tmp")
	if err != nil {
		return fmt.Errorf("创建词典临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	written, copyErr := io.Copy(tmp, zr)
	closeErr := tmp.Close()
	if copyErr != nil {
		return fmt.Errorf("解压内置 ECDICT 数据失败: %w", copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("写入本地 ECDICT 数据失败: %w", closeErr)
	}
	if written != databaseSize {
		return fmt.Errorf("内置 ECDICT 数据大小异常: %d != %d", written, databaseSize)
	}
	if err := os.Rename(tmpName, path); err != nil {
		// Windows 下目标文件已存在时 Rename 可能失败；重新解压时先移除旧文件。
		if removeErr := os.Remove(path); removeErr != nil && !os.IsNotExist(removeErr) {
			return fmt.Errorf("替换本地 ECDICT 词典失败: %w", err)
		}
		if err2 := os.Rename(tmpName, path); err2 != nil {
			return fmt.Errorf("保存本地 ECDICT 词典失败: %w", err2)
		}
	}
	return nil
}

// Lookup 按单词查询，大小写不敏感。找不到时返回 (nil, nil)。
func (d *Dictionary) Lookup(word string) (*Entry, error) {
	trimmed := strings.TrimSpace(word)
	if d == nil || trimmed == "" {
		return nil, nil
	}
	var e Entry
	err := d.db.QueryRow(
		`SELECT word, phonetic, translation, definition, exchange, tags FROM entries WHERE word_lower=?`,
		strings.ToLower(trimmed)).
		Scan(&e.Word, &e.Phonetic, &e.Translation, &e.Definition, &e.Exchange, &e.Tags)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("查询本地 ECDICT 词典失败: %w", err)
	}
	return &e, nil
}

// Close 关闭词典数据库。
func (d *Dictionary) Close() error {
	if d == nil || d.db == nil {
		return nil
	}
	return d.db.Close()
}
