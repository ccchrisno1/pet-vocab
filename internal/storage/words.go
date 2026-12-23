package storage

import (
	"database/sql"
	"fmt"
	"strings"

	"pet-vocab/internal/ebbinghaus"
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
		c := ebbinghaus.NewCard(e.Word)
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

// UpdateWord 编辑全局单词列表中的一个单词（不再依赖词库）。
// 重命名时保留掌握程度和复习阶段；不允许重命名为一个已经存在的单词。
func (s *Store) UpdateWord(oldWord string, entry WordEntry) error {
	oldWord = strings.TrimSpace(oldWord)
	newWord := strings.TrimSpace(entry.Word)
	if oldWord == "" {
		return fmt.Errorf("原单词不能为空")
	}
	if newWord == "" {
		return fmt.Errorf("单词不能为空")
	}
	accepted := joinAccepted(entry.Accepted)
	if strings.TrimSpace(accepted) == "" {
		return fmt.Errorf("请至少填写一个可接受的中文释义")
	}
	pos := strings.TrimSpace(entry.Pos)
	detail := strings.TrimSpace(entry.Detail)

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if newWord != oldWord {
		var dup int
		err = tx.QueryRow(`SELECT 1 FROM dictionary WHERE word=?`, newWord).Scan(&dup)
		if err == nil {
			return fmt.Errorf("已存在同名单词：%s", newWord)
		}
		if err != sql.ErrNoRows {
			return err
		}
		err = tx.QueryRow(`SELECT 1 FROM cards WHERE word=?`, newWord).Scan(&dup)
		if err == nil {
			return fmt.Errorf("已存在同名单词：%s", newWord)
		}
		if err != sql.ErrNoRows {
			return err
		}
		res, err := tx.Exec(
			`UPDATE dictionary SET word=?, accepted=?, pos=?, detail=? WHERE word=?`,
			newWord, accepted, pos, detail, oldWord)
		if err != nil {
			return err
		}
		if affected, _ := res.RowsAffected(); affected == 0 {
			return fmt.Errorf("单词不存在：%s", oldWord)
		}
		if _, err := tx.Exec(`UPDATE cards SET word=? WHERE word=?`, newWord, oldWord); err != nil {
			return err
		}
		// 旧版本的词库归属信息也同步改名，避免留下孤儿数据。
		if _, err := tx.Exec(`UPDATE library_words SET word=? WHERE word=?`, newWord, oldWord); err != nil {
			return err
		}
		return tx.Commit()
	}

	res, err := tx.Exec(
		`UPDATE dictionary SET accepted=?, pos=?, detail=? WHERE word=?`,
		accepted, pos, detail, oldWord)
	if err != nil {
		return err
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return fmt.Errorf("单词不存在：%s", oldWord)
	}
	return tx.Commit()
}

// DeleteWord 从全局单词列表删除一个单词及其记忆卡。
func (s *Store) DeleteWord(word string) error {
	word = strings.TrimSpace(word)
	if word == "" {
		return fmt.Errorf("单词不能为空")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM dictionary WHERE word=?`, word); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM cards WHERE word=?`, word); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM library_words WHERE word=?`, word); err != nil {
		return err
	}
	return tx.Commit()
}

// WordItem 是词库列表项：词库信息 + 记忆卡状态（设置页展示用）。
type WordItem struct {
	Word     string   `json:"word"`
	Accepted []string `json:"accepted"`
	Pos      string   `json:"pos"`
	Detail   string   `json:"detail"`
	DueAt    int64    `json:"dueAt"`   // 下次到期时间（Unix 秒），0 表示没有记忆卡
	Mastery  int      `json:"mastery"` // 掌握程度 0-100
	Stage    int      `json:"stage"`   // 艾宾浩斯阶段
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
