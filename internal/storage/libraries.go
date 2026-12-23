package storage

import (
	"database/sql"
	"fmt"
	"strings"
)

// Library 是一个单词库（一个命名的单词集合）。
// 单词的释义和记忆卡按“单词”全局共享；同一个单词可以属于多个词库。
type Library struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	IsDefault bool   `json:"isDefault"`
	WordCount int    `json:"wordCount"`
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// ListLibraries 返回所有词库，按显示顺序排列。
func (s *Store) ListLibraries() ([]Library, error) {
	rows, err := s.db.Query(
		`SELECT l.id, l.name, l.is_default,
		        (SELECT COUNT(*) FROM library_words lw WHERE lw.library_id = l.id)
		   FROM libraries l
		  ORDER BY l.sort_order ASC, l.id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]Library, 0)
	for rows.Next() {
		var lib Library
		var isDefault int
		if err := rows.Scan(&lib.ID, &lib.Name, &isDefault, &lib.WordCount); err != nil {
			return nil, err
		}
		lib.IsDefault = isDefault != 0
		out = append(out, lib)
	}
	return out, rows.Err()
}

// GetLibrary 按 id 取词库，不存在时返回 nil。
func (s *Store) GetLibrary(id int64) (*Library, error) {
	var lib Library
	var isDefault int
	err := s.db.QueryRow(
		`SELECT l.id, l.name, l.is_default,
		        (SELECT COUNT(*) FROM library_words lw WHERE lw.library_id = l.id)
		   FROM libraries l WHERE l.id=?`, id).
		Scan(&lib.ID, &lib.Name, &isDefault, &lib.WordCount)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	lib.IsDefault = isDefault != 0
	return &lib, nil
}

// CreateLibrary 新建一个词库并返回 id。sortOrder 为 0 时自动排到末尾。
func (s *Store) CreateLibrary(name string, isDefault bool, sortOrder int) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, fmt.Errorf("词库名称不能为空")
	}

	var exists int
	err := s.db.QueryRow(`SELECT 1 FROM libraries WHERE name=?`, name).Scan(&exists)
	if err == nil {
		return 0, fmt.Errorf("已存在同名词库：%s", name)
	}
	if err != sql.ErrNoRows {
		return 0, err
	}

	if sortOrder == 0 {
		if err := s.db.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) + 10 FROM libraries`).Scan(&sortOrder); err != nil {
			return 0, err
		}
	}
	res, err := s.db.Exec(
		`INSERT INTO libraries(name, is_default, sort_order) VALUES(?, ?, ?)`,
		name, boolInt(isDefault), sortOrder)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// GetOrCreateLibrary 按名称取词库，不存在则创建（用于把 CSV 导入到“我的词库”）。
func (s *Store) GetOrCreateLibrary(name string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, fmt.Errorf("词库名称不能为空")
	}
	var id int64
	err := s.db.QueryRow(`SELECT id FROM libraries WHERE name=?`, name).Scan(&id)
	if err == nil {
		return id, nil
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	return s.CreateLibrary(name, false, 0)
}

// DeleteLibrary 删除一个自定义词库（默认词库不允许删除）。
// 只从该词库移除单词；如果某个单词不再属于任何词库，才连同释义和记忆卡一起删除。
func (s *Store) DeleteLibrary(id int64) error {
	lib, err := s.GetLibrary(id)
	if err != nil {
		return err
	}
	if lib == nil {
		return fmt.Errorf("词库不存在")
	}
	if lib.IsDefault {
		return fmt.Errorf("默认词库不能删除")
	}

	rows, err := s.db.Query(`SELECT word FROM library_words WHERE library_id=?`, id)
	if err != nil {
		return err
	}
	var words []string
	for rows.Next() {
		var w string
		if err := rows.Scan(&w); err != nil {
			rows.Close()
			return err
		}
		words = append(words, w)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM library_words WHERE library_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM libraries WHERE id=?`, id); err != nil {
		return err
	}
	for _, word := range words {
		var remaining int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM library_words WHERE word=?`, word).Scan(&remaining); err != nil {
			return err
		}
		if remaining == 0 {
			if _, err := tx.Exec(`DELETE FROM dictionary WHERE word=?`, word); err != nil {
				return err
			}
			if _, err := tx.Exec(`DELETE FROM cards WHERE word=?`, word); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// AddWordToLibrary 把已有的单词加入词库（单词需已存在于 dictionary）。
func (s *Store) AddWordToLibrary(libraryID int64, word string) error {
	lib, err := s.GetLibrary(libraryID)
	if err != nil {
		return err
	}
	if lib == nil {
		return fmt.Errorf("词库不存在")
	}
	_, err = s.db.Exec(`INSERT OR IGNORE INTO library_words(library_id, word) VALUES(?, ?)`, libraryID, word)
	return err
}

// UpdateWordInLibrary 编辑当前词库里的一个单词：可以修改拼写、释义、词性和详情。
// 单词的释义和记忆卡按单词全局共享，因此重命名也会同步到包含该单词的其他词库，并保留记忆进度。
// 为避免把两个单词的记忆进度混在一起，不允许重命名为一个已经存在的单词。
func (s *Store) UpdateWordInLibrary(libraryID int64, oldWord string, entry WordEntry) error {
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

	var exists int
	err = tx.QueryRow(`SELECT 1 FROM library_words WHERE library_id=? AND word=?`, libraryID, oldWord).Scan(&exists)
	if err == sql.ErrNoRows {
		return fmt.Errorf("该单词不在当前词库中")
	}
	if err != nil {
		return err
	}

	if newWord == oldWord {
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

	// 新拼写已经存在：拒绝重命名，避免覆盖/合并另一个单词的记忆进度。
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

	// 更新 dictionary、cards、library_words 三张表里的 key，保留原有记忆卡进度。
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
	if _, err := tx.Exec(`UPDATE library_words SET word=? WHERE word=?`, newWord, oldWord); err != nil {
		return err
	}
	return tx.Commit()
}

// ListWordsByLibrary 返回指定词库里的单词（附带到期时间），按字母序排列。
func (s *Store) ListWordsByLibrary(libraryID int64) ([]WordItem, error) {
	rows, err := s.db.Query(
		`SELECT d.word, d.phonetic, d.accepted, d.pos, d.detail, d.translation, d.definition, d.forms, d.tags,
		        COALESCE(c.due_at, 0), COALESCE(c.mastery, 0), COALESCE(c.stage, 0)
		   FROM library_words lw
		   JOIN dictionary d ON d.word = lw.word
		   LEFT JOIN cards c ON c.word = d.word
		  WHERE lw.library_id = ?
		  ORDER BY d.word COLLATE NOCASE ASC`, libraryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]WordItem, 0)
	for rows.Next() {
		item := WordItem{}
		var accepted string
		if err := rows.Scan(&item.Word, &item.Phonetic, &accepted, &item.Pos, &item.Detail,
			&item.Translation, &item.Definition, &item.Forms, &item.Tags,
			&item.DueAt, &item.Mastery, &item.Stage); err != nil {
			return nil, err
		}
		item.Accepted = splitAccepted(accepted)
		out = append(out, item)
	}
	return out, rows.Err()
}

// DeleteWordFromLibrary 从指定词库删除一个单词。
// 如果该单词还属于其他词库，则保留它的释义和记忆进度；否则一并删除。
func (s *Store) DeleteWordFromLibrary(libraryID int64, word string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.Exec(`DELETE FROM library_words WHERE library_id=? AND word=?`, libraryID, word)
	if err != nil {
		return err
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return tx.Commit()
	}

	var remaining int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM library_words WHERE word=?`, word).Scan(&remaining); err != nil {
		return err
	}
	if remaining == 0 {
		if _, err := tx.Exec(`DELETE FROM dictionary WHERE word=?`, word); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM cards WHERE word=?`, word); err != nil {
			return err
		}
	}
	return tx.Commit()
}
