package storage

import (
	"database/sql"
	"strings"

	"pet-vocab/internal/sm2"
)

// WordEntry 词库条目：单词 + 可接受的标准释义（多个同义词用分隔存）。
type WordEntry struct {
	Word     string   `json:"word"`
	Accepted []string `json:"accepted"` // 可接受的中文释义
	Pos      string   `json:"pos"`      // 词性
	Detail   string   `json:"detail"`   // 详细说明（例句/用法），答错时"看详情"用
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

func joinAccepted(a []string) string {
	return strings.Join(a, "|")
}

func splitAccepted(s string) []string {
	if s == "" {
		return []string{}
	}
	out := make([]string, 0, 4)
	for _, part := range strings.Split(s, "|") {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
