// Package storage 负责把单词记忆卡和词库持久化到 SQLite。
// 使用纯 Go 的 modernc.org/sqlite 驱动，无需 CGO，交叉编译和分发都省心。
package storage

import (
	"database/sql"
	"time"

	_ "modernc.org/sqlite"
	"pet-vocab/internal/sm2"
)

// Store 封装数据库操作。
type Store struct {
	db *sql.DB
}

// WordEntry 词库条目：单词 + 可接受的标准释义（多个同义词用分隔存）。
type WordEntry struct {
	Word     string   `json:"word"`
	Accepted []string `json:"accepted"` // 可接受的中文释义
	Pos      string   `json:"pos"`      // 词性
	Detail   string   `json:"detail"`   // 详细说明（例句/用法），答错时"看详情"用
}

// Open 打开（或创建）数据库并建表。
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

// --- 词库操作 ---

// UpsertWord 新增或更新一个词库条目（用户导入生词时调用）。
func (s *Store) UpsertWord(e WordEntry) error {
	accepted := joinAccepted(e.Accepted)
	_, err := s.db.Exec(
		`INSERT INTO dictionary(word, accepted, pos, detail) VALUES(?,?,?,?)
		 ON CONFLICT(word) DO UPDATE SET accepted=?, pos=?, detail=?`,
		e.Word, accepted, e.Pos, e.Detail, accepted, e.Pos, e.Detail)
	if err != nil {
		return err
	}
	// 如果是新词，同时建立记忆卡
	if !s.hasCard(e.Word) {
		c := sm2.NewCard(e.Word)
		return s.SaveCard(c)
	}
	return nil
}

// GetWord 取词库条目。
func (s *Store) GetWord(word string) (*WordEntry, error) {
	var accepted, pos, detail string
	err := s.db.QueryRow(`SELECT accepted, pos, detail FROM dictionary WHERE word=?`, word).
		Scan(&accepted, &pos, &detail)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &WordEntry{Word: word, Accepted: splitAccepted(accepted), Pos: pos, Detail: detail}, nil
}

// WordItem 是词库列表项：词库信息 + 记忆卡状态（设置页展示用）。
type WordItem struct {
	Word        string   `json:"word"`
	Accepted    []string `json:"accepted"`
	Pos         string   `json:"pos"`
	Detail      string   `json:"detail"`
	DueAt       int64    `json:"dueAt"`       // 下次到期时间（Unix 秒），0 表示没有记忆卡
	Repetitions int      `json:"repetitions"` // 连续答对次数
}

// ListWords 返回整个词库（附带到期时间），按单词字母序排列。
func (s *Store) ListWords() ([]WordItem, error) {
	rows, err := s.db.Query(
		`SELECT d.word, d.accepted, d.pos, d.detail,
		        COALESCE(c.due_at, 0), COALESCE(c.repetitions, 0)
		   FROM dictionary d
		   LEFT JOIN cards c ON c.word = d.word
		  ORDER BY d.word COLLATE NOCASE ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]WordItem, 0)
	for rows.Next() {
		item := WordItem{}
		var accepted string
		if err := rows.Scan(&item.Word, &accepted, &item.Pos, &item.Detail, &item.DueAt, &item.Repetitions); err != nil {
			return nil, err
		}
		item.Accepted = splitAccepted(accepted)
		out = append(out, item)
	}
	return out, rows.Err()
}

// DeleteWord 删除一个单词（同时删除它的记忆卡）。
func (s *Store) DeleteWord(word string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	// Commit 成功后 Rollback 是空操作；失败路径由 defer 回滚。
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM library_words WHERE word=?`, word); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM dictionary WHERE word=?`, word); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM cards WHERE word=?`, word); err != nil {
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

// --- 记忆卡操作 ---

func (s *Store) hasCard(word string) bool {
	var n int
	s.db.QueryRow(`SELECT 1 FROM cards WHERE word=?`, word).Scan(&n)
	return n == 1
}

// SaveCard 持久化记忆卡。
func (s *Store) SaveCard(c *sm2.Card) error {
	_, err := s.db.Exec(
		`INSERT INTO cards(word,easiness,interval,repetitions,due_at,last_review,lapses,streak)
		 VALUES(?,?,?,?,?,?,?,?)
		 ON CONFLICT(word) DO UPDATE SET
		   easiness=?, interval=?, repetitions=?, due_at=?, last_review=?, lapses=?, streak=?`,
		c.Word, c.Easiness, c.Interval, c.Repetitions, c.DueAt.Unix(), c.LastReview.Unix(), c.Lapses, c.Streak,
		c.Easiness, c.Interval, c.Repetitions, c.DueAt.Unix(), c.LastReview.Unix(), c.Lapses, c.Streak)
	return err
}

// GetCard 取记忆卡，不存在返回 nil。
func (s *Store) GetCard(word string) (*sm2.Card, error) {
	c := &sm2.Card{}
	var due, last int64
	err := s.db.QueryRow(
		`SELECT word,easiness,interval,repetitions,due_at,last_review,lapses,streak FROM cards WHERE word=?`, word).
		Scan(&c.Word, &c.Easiness, &c.Interval, &c.Repetitions, &due, &last, &c.Lapses, &c.Streak)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.DueAt = time.Unix(due, 0)
	c.LastReview = time.Unix(last, 0)
	return c, nil
}

// DueCards 返回所有已到期的记忆卡（到点该抽查的），按到期时间排序。
func (s *Store) DueCards() ([]*sm2.Card, error) {
	now := time.Now().Unix()
	rows, err := s.db.Query(
		`SELECT word,easiness,interval,repetitions,due_at,last_review,lapses,streak 
		 FROM cards WHERE due_at<=? ORDER BY due_at ASC LIMIT 50`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*sm2.Card
	for rows.Next() {
		c := &sm2.Card{}
		var due, last int64
		if err := rows.Scan(&c.Word, &c.Easiness, &c.Interval, &c.Repetitions, &due, &last, &c.Lapses, &c.Streak); err != nil {
			return nil, err
		}
		c.DueAt = time.Unix(due, 0)
		c.LastReview = time.Unix(last, 0)
		out = append(out, c)
	}
	return out, nil
}

// NextCard 返回最近将要到期的记忆卡（不限制是否已到期），词库为空时返回 nil。
// 用于“开始复习”手动提前复习：即使当前没有到期单词，也能马上抽一个词。
func (s *Store) NextCard() (*sm2.Card, error) {
	c := &sm2.Card{}
	var due, last int64
	err := s.db.QueryRow(
		`SELECT word,easiness,interval,repetitions,due_at,last_review,lapses,streak
		   FROM cards ORDER BY due_at ASC LIMIT 1`).
		Scan(&c.Word, &c.Easiness, &c.Interval, &c.Repetitions, &due, &last, &c.Lapses, &c.Streak)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.DueAt = time.Unix(due, 0)
	c.LastReview = time.Unix(last, 0)
	return c, nil
}

// DueCardsForPlan 只返回某个复习计划所绑定词库里的到期记忆卡。
// 同一个单词属于多个已绑定词库时只返回一次。
func (s *Store) DueCardsForPlan(planID int64) ([]*sm2.Card, error) {
	now := time.Now().Unix()
	rows, err := s.db.Query(
		`SELECT c.word, c.easiness, c.interval, c.repetitions, c.due_at, c.last_review, c.lapses, c.streak
		   FROM cards c
		  WHERE c.due_at <= ?
		    AND EXISTS (
		        SELECT 1
		          FROM plan_libraries pl
		          JOIN library_words lw ON lw.library_id = pl.library_id
		         WHERE pl.plan_id = ? AND lw.word = c.word
		    )
		  ORDER BY c.due_at ASC, c.word ASC
		  LIMIT 50`, now, planID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*sm2.Card, 0)
	for rows.Next() {
		c := &sm2.Card{}
		var due, last int64
		if err := rows.Scan(&c.Word, &c.Easiness, &c.Interval, &c.Repetitions, &due, &last, &c.Lapses, &c.Streak); err != nil {
			return nil, err
		}
		c.DueAt = time.Unix(due, 0)
		c.LastReview = time.Unix(last, 0)
		out = append(out, c)
	}
	return out, rows.Err()
}

// NextCardForPlan 返回某个复习计划所绑定词库里最近将要到期的记忆卡（不限制是否已到期）。
func (s *Store) NextCardForPlan(planID int64) (*sm2.Card, error) {
	c := &sm2.Card{}
	var due, last int64
	err := s.db.QueryRow(
		`SELECT c.word, c.easiness, c.interval, c.repetitions, c.due_at, c.last_review, c.lapses, c.streak
		   FROM cards c
		  WHERE EXISTS (
		        SELECT 1
		          FROM plan_libraries pl
		          JOIN library_words lw ON lw.library_id = pl.library_id
		         WHERE pl.plan_id = ? AND lw.word = c.word
		    )
		  ORDER BY c.due_at ASC, c.word ASC
		  LIMIT 1`, planID).
		Scan(&c.Word, &c.Easiness, &c.Interval, &c.Repetitions, &due, &last, &c.Lapses, &c.Streak)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.DueAt = time.Unix(due, 0)
	c.LastReview = time.Unix(last, 0)
	return c, nil
}

// Stats 返回学习统计（给前端展示）。
type Stats struct {
	TotalWords int `json:"totalWords"`
	DueWords   int `json:"dueWords"`
	Mastered   int `json:"mastered"` // 牢固度>=80
}

// GetStats 统计学习情况。
func (s *Store) GetStats() (Stats, error) {
	var st Stats
	s.db.QueryRow(`SELECT COUNT(*) FROM cards`).Scan(&st.TotalWords)
	now := time.Now().Unix()
	s.db.QueryRow(`SELECT COUNT(*) FROM cards WHERE due_at<=?`, now).Scan(&st.DueWords)
	// 牢固度用 repetitions 近似：连续答对>=5 视为基本掌握
	s.db.QueryRow(`SELECT COUNT(*) FROM cards WHERE repetitions>=5`).Scan(&st.Mastered)
	return st, nil
}

func (s *Store) Close() error { return s.db.Close() }

// --- 内部工具：accepted 列表与字符串的互转（用 | 分隔存储）---

func joinAccepted(a []string) string {
	out := ""
	for i, s := range a {
		if i > 0 {
			out += "|"
		}
		out += s
	}
	return out
}

func splitAccepted(s string) []string {
	if s == "" {
		return []string{}
	}
	parts := []string{}
	cur := ""
	for _, r := range s {
		if r == '|' {
			if cur != "" {
				parts = append(parts, cur)
				cur = ""
			}
		} else {
			cur += string(r)
		}
	}
	if cur != "" {
		parts = append(parts, cur)
	}
	return parts
}
