// Package storage 负责把单词、记忆卡与复习状态持久化到 SQLite。
// 使用纯 Go 的 modernc.org/sqlite 驱动，无需 CGO。
package storage

import (
	"database/sql"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"pet-vocab/internal/ebbinghaus"
)

// Store 封装数据库操作。
type Store struct {
	db *sql.DB
}

type rowScanner interface {
	Scan(dest ...interface{}) error
}

const createCardsTableSQL = `CREATE TABLE IF NOT EXISTS cards (
	word        TEXT PRIMARY KEY,
	mastery     INTEGER NOT NULL DEFAULT 0,
	stage       INTEGER NOT NULL DEFAULT 0,
	due_at      INTEGER NOT NULL,
	last_review INTEGER NOT NULL DEFAULT 0,
	lapses      INTEGER NOT NULL DEFAULT 0
)`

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
		createCardsTableSQL,
		`CREATE TABLE IF NOT EXISTS dictionary (
			word        TEXT PRIMARY KEY,
			phonetic    TEXT NOT NULL DEFAULT '',
			accepted    TEXT NOT NULL,
			pos         TEXT NOT NULL,
			detail      TEXT NOT NULL,
			translation TEXT NOT NULL DEFAULT '',
			definition  TEXT NOT NULL DEFAULT '',
			forms       TEXT NOT NULL DEFAULT '',
			tags        TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS settings (
			key   TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_cards_due ON cards(due_at)`,
		// 复习计划现在由软件自动管理，清理旧版本的自定义计划表。
		`DROP TABLE IF EXISTS plan_libraries`,
		`DROP TABLE IF EXISTS review_plans`,
	}
	for _, q := range stmts {
		if _, err := s.db.Exec(q); err != nil {
			return err
		}
	}
	if err := s.migrateLegacyCards(); err != nil {
		return err
	}
	if err := s.migrateDictionaryColumns(); err != nil {
		return err
	}
	// 清理旧版本的默认词库后，再移除已经完全不再使用的词库表。
	if err := s.removeDefaultLibraries(); err != nil {
		return err
	}
	for _, q := range []string{`DROP TABLE IF EXISTS library_words`, `DROP TABLE IF EXISTS libraries`} {
		if _, err := s.db.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

// tableHasColumn 检查表里是否已经有某个字段。
func (s *Store) tableHasColumn(table, column string) (bool, error) {
	rows, err := s.db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, kind string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &kind, &notNull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (s *Store) tableExists(name string) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&n)
	return n > 0, err
}

// migrateDictionaryColumns 为旧版 dictionary 表补上音标字段，并尽量从旧的 ECDICT 详情中恢复音标。
func (s *Store) migrateDictionaryColumns() error {
	columns := []struct{ name, ddl string }{
		{"phonetic", "phonetic TEXT NOT NULL DEFAULT '' "},
		{"translation", "translation TEXT NOT NULL DEFAULT '' "},
		{"definition", "definition TEXT NOT NULL DEFAULT '' "},
		{"forms", "forms TEXT NOT NULL DEFAULT '' "},
		{"tags", "tags TEXT NOT NULL DEFAULT '' "},
	}
	for _, col := range columns {
		has, err := s.tableHasColumn("dictionary", col.name)
		if err != nil {
			return err
		}
		if !has {
			if _, err := s.db.Exec(`ALTER TABLE dictionary ADD COLUMN ` + col.ddl); err != nil {
				return err
			}
		}
	}

	rows, err := s.db.Query(`SELECT word, phonetic, detail, translation, definition, forms, tags
		FROM dictionary
		WHERE (phonetic='' AND detail LIKE '音标：/%')
		   OR (translation='' AND definition='' AND forms='' AND tags='' AND detail <> '')`)
	if err != nil {
		return err
	}
	type rowData struct {
		word, phonetic, detail, translation, definition, forms, tags string
	}
	var all []rowData
	for rows.Next() {
		var r rowData
		if err := rows.Scan(&r.word, &r.phonetic, &r.detail, &r.translation, &r.definition, &r.forms, &r.tags); err != nil {
			rows.Close()
			return err
		}
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	type change struct{ word, phonetic, translation, definition, forms, tags string }
	var changes []change
	for _, r := range all {
		n := change{word: r.word, phonetic: r.phonetic, translation: r.translation, definition: r.definition, forms: r.forms, tags: r.tags}
		if n.phonetic == "" {
			n.phonetic = phoneticFromLegacyDetail(r.detail)
		}
		if n.translation == "" && n.definition == "" && n.forms == "" && n.tags == "" && r.detail != "" {
			n.translation, n.definition, n.forms, n.tags = parseLegacyDetail(r.detail)
		}
		if n != (change{word: r.word, phonetic: r.phonetic, translation: r.translation, definition: r.definition, forms: r.forms, tags: r.tags}) {
			changes = append(changes, n)
		}
	}
	if len(changes) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, c := range changes {
		if _, err := tx.Exec(`UPDATE dictionary SET phonetic=?, translation=?, definition=?, forms=?, tags=? WHERE word=?`,
			c.phonetic, c.translation, c.definition, c.forms, c.tags, c.word); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func phoneticFromLegacyDetail(detail string) string {
	line := detail
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	if !strings.HasPrefix(line, "音标：/") {
		return ""
	}
	ph := strings.TrimPrefix(line, "音标：/")
	ph = strings.TrimSuffix(ph, "/")
	return strings.TrimSpace(ph)
}

// parseLegacyDetail 从旧版合并的详情文本中恢复结构化词典字段。
func parseLegacyDetail(detail string) (translation, definition, forms, tags string) {
	section := ""
	var tr, def []string
	for _, line := range strings.Split(detail, "\n") {
		t := strings.TrimSpace(line)
		switch {
		case t == "中文释义：":
			section = "translation"
			continue
		case t == "英文释义：":
			section = "definition"
			continue
		case strings.HasPrefix(t, "词形变化："):
			forms = strings.TrimSpace(strings.TrimPrefix(t, "词形变化："))
			section = ""
			continue
		case strings.HasPrefix(t, "考试标签："):
			tags = strings.TrimSpace(strings.TrimPrefix(t, "考试标签："))
			section = ""
			continue
		case strings.HasPrefix(t, "音标：") || strings.HasPrefix(t, "词性："):
			section = ""
			continue
		}
		if t == "" || t == "…" {
			continue
		}
		if section == "translation" {
			tr = append(tr, t)
		} else if section == "definition" {
			def = append(def, t)
		}
	}
	return strings.Join(tr, "\n"), strings.Join(def, "\n"), forms, tags
}

// migrateLegacyCards 把旧版 SM-2 cards 表转换为“掌握程度 + 艾宾浩斯阶段”的新结构。
func (s *Store) migrateLegacyCards() error {
	hasMastery, err := s.tableHasColumn("cards", "mastery")
	if err != nil {
		return err
	}
	if hasMastery {
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	rows, err := tx.Query(`SELECT word, COALESCE(last_review, 0), COALESCE(repetitions, 0), COALESCE(lapses, 0) FROM cards`)
	if err != nil {
		return err
	}
	type legacyCard struct {
		word        string
		lastReview  int64
		repetitions int
		lapses      int
	}
	var oldCards []legacyCard
	for rows.Next() {
		var c legacyCard
		if err := rows.Scan(&c.word, &c.lastReview, &c.repetitions, &c.lapses); err != nil {
			rows.Close()
			return err
		}
		oldCards = append(oldCards, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	if _, err := tx.Exec(`DROP INDEX IF EXISTS idx_cards_due`); err != nil {
		return err
	}
	if _, err := tx.Exec(`CREATE TABLE cards_new (
		word        TEXT PRIMARY KEY,
		mastery     INTEGER NOT NULL DEFAULT 0,
		stage       INTEGER NOT NULL DEFAULT 0,
		due_at      INTEGER NOT NULL,
		last_review INTEGER NOT NULL DEFAULT 0,
		lapses      INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		return err
	}
	now := time.Now()
	maxStage := ebbinghaus.IntervalCount() - 1
	for _, old := range oldCards {
		stage := old.repetitions
		if stage < 0 {
			stage = 0
		}
		if stage > maxStage {
			stage = maxStage
		}
		mastery := ebbinghaus.MasteryForStage(stage)
		var due int64
		if old.lastReview > 0 {
			due = time.Unix(old.lastReview, 0).Add(ebbinghaus.IntervalAt(stage)).Unix()
		} else {
			due = now.Add(ebbinghaus.IntervalAt(0)).Unix()
		}
		if _, err := tx.Exec(
			`INSERT INTO cards_new(word, mastery, stage, due_at, last_review, lapses) VALUES(?,?,?,?,?,?)`,
			old.word, mastery, stage, due, old.lastReview, old.lapses); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DROP TABLE cards`); err != nil {
		return err
	}
	if _, err := tx.Exec(`ALTER TABLE cards_new RENAME TO cards`); err != nil {
		return err
	}
	if _, err := tx.Exec(`CREATE INDEX IF NOT EXISTS idx_cards_due ON cards(due_at)`); err != nil {
		return err
	}
	return tx.Commit()
}

// removeDefaultLibraries 删除旧版本自动创建的两个默认词库。
// 同时清理只属于这些词库、不再属于任何词库的单词与记忆卡。
func (s *Store) removeDefaultLibraries() error {
	exists, err := s.tableExists("libraries")
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM libraries WHERE is_default=1`).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM library_words WHERE library_id IN (SELECT id FROM libraries WHERE is_default=1)`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM libraries WHERE is_default=1`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM dictionary WHERE NOT EXISTS (SELECT 1 FROM library_words lw WHERE lw.word = dictionary.word)`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM cards WHERE NOT EXISTS (SELECT 1 FROM library_words lw WHERE lw.word = cards.word)`); err != nil {
		return err
	}
	return tx.Commit()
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
