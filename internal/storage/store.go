// Package storage 负责把单词记忆卡、词库和复习计划持久化到 SQLite。
// 使用纯 Go 的 modernc.org/sqlite 驱动，无需 CGO。
package storage

import (
	"database/sql"

	_ "modernc.org/sqlite"
)

// Store 封装数据库操作。
type Store struct {
	db *sql.DB
}

type rowScanner interface {
	Scan(dest ...interface{}) error
}

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	// 设置窗口和桌宠是两个进程，会同时访问同一个 SQLite 文件。
	// 设置忙等超时，遇到短暂的写锁时自动重试，避免 "database is locked"。
	if _, err := db.Exec(`PRAGMA busy_timeout = 5000`); err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS cards (
			word        TEXT PRIMARY KEY,
			easiness    REAL NOT NULL,
			interval    REAL NOT NULL,
			repetitions INTEGER NOT NULL,
			due_at      INTEGER NOT NULL,
			last_review INTEGER NOT NULL,
			lapses      INTEGER NOT NULL,
			streak      INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS dictionary (
			word     TEXT PRIMARY KEY,
			accepted TEXT NOT NULL,
			pos      TEXT NOT NULL,
			detail   TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS settings (
			key   TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS libraries (
			id         INTEGER PRIMARY KEY AUTOINCREMENT,
			name       TEXT NOT NULL UNIQUE,
			is_default INTEGER NOT NULL DEFAULT 0,
			sort_order INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS library_words (
			library_id INTEGER NOT NULL,
			word       TEXT NOT NULL,
			PRIMARY KEY (library_id, word)
		)`,
		`CREATE TABLE IF NOT EXISTS review_plans (
			id         INTEGER PRIMARY KEY AUTOINCREMENT,
			name       TEXT NOT NULL UNIQUE,
			config     TEXT NOT NULL,
			is_default INTEGER NOT NULL DEFAULT 0,
			is_active  INTEGER NOT NULL DEFAULT 0,
			sort_order INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS plan_libraries (
			plan_id    INTEGER NOT NULL,
			library_id INTEGER NOT NULL,
			PRIMARY KEY (plan_id, library_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_library_words_word ON library_words(word)`,
		`CREATE INDEX IF NOT EXISTS idx_cards_due ON cards(due_at)`,
		`CREATE INDEX IF NOT EXISTS idx_plan_libraries_library ON plan_libraries(library_id)`,
	}
	for _, q := range stmts {
		if _, err := s.db.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

// GetSetting 读取一项持久化设置，不存在时返回空字符串。
func (s *Store) GetSetting(key string) (string, error) {
	var value string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return value, nil
}

// SetSetting 写入（新增或更新）一项持久化设置。
func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(
		`INSERT INTO settings(key, value) VALUES(?, ?)
		 ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
		key, value)
	return err
}

func (s *Store) Close() error { return s.db.Close() }
