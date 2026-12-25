package storage

import (
	"fmt"
	"strings"
	"time"

	"pet-vocab/internal/ebbinghaus"
)

// WordPage 是设置页单词列表的分页结果。
type WordPage struct {
	Items      []WordItem `json:"items"`
	Total      int        `json:"total"`
	Page       int        `json:"page"`
	PageSize   int        `json:"pageSize"`
	TotalPages int        `json:"totalPages"`
}

// NormalizeWordPageSize 只允许 50 / 100 / 500 三档每页数量，默认 50。
func NormalizeWordPageSize(pageSize int) int {
	switch pageSize {
	case 50, 100, 500:
		return pageSize
	default:
		return 50
	}
}

// MasteryLabel 返回掌握程度的展示枚举。
func MasteryLabel(mastery int) string {
	switch {
	case mastery <= 0:
		return "未开始"
	case mastery < 40:
		return "初步掌握"
	case mastery < 80:
		return "学习中"
	case mastery < 100:
		return "熟悉"
	default:
		return "已掌握"
	}
}

// ListWordsPage 返回全局单词列表（不再区分词库），支持搜索、掌握程度筛选和分页。
// 列表按下一次复习时间正序排列。
// masteryFilter 取值：all、zero（0%）、low（1-39%）、mid（40-79%）、high（80-99%）、full（100%）。
func (s *Store) ListWordsPage(search, masteryFilter string, page, pageSize int) (WordPage, error) {
	pageSize = NormalizeWordPageSize(pageSize)
	if page < 1 {
		page = 1
	}

	where := make([]string, 0, 2)
	args := make([]interface{}, 0, 6)
	if q := strings.TrimSpace(search); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		where = append(where, "(LOWER(d.word) LIKE ? OR LOWER(d.accepted) LIKE ? OR LOWER(d.pos) LIKE ? OR LOWER(d.detail) LIKE ?)")
		args = append(args, like, like, like, like)
	}
	switch masteryFilter {
	case "zero":
		where = append(where, "COALESCE(c.mastery, 0) = 0")
	case "low":
		where = append(where, "COALESCE(c.mastery, 0) BETWEEN 1 AND 39")
	case "mid":
		where = append(where, "COALESCE(c.mastery, 0) BETWEEN 40 AND 79")
	case "high":
		where = append(where, "COALESCE(c.mastery, 0) BETWEEN 80 AND 99")
	case "full":
		where = append(where, "COALESCE(c.mastery, 0) = 100")
	}
	whereSQL := "1=1"
	if len(where) > 0 {
		whereSQL = strings.Join(where, " AND ")
	}

	var total int
	if err := s.db.QueryRow(
		`SELECT COUNT(*) FROM dictionary d LEFT JOIN cards c ON c.word = d.word WHERE `+whereSQL,
		args...).Scan(&total); err != nil {
		return WordPage{}, err
	}
	totalPages := (total + pageSize - 1) / pageSize
	if totalPages < 1 {
		totalPages = 1
	}
	if page > totalPages {
		page = totalPages
	}
	offset := (page - 1) * pageSize

	queryArgs := append(append([]interface{}{}, args...), pageSize, offset)
	rows, err := s.db.Query(
		`SELECT d.word, d.phonetic, d.accepted, d.pos, d.detail, d.translation, d.definition, d.forms, d.tags,
		        COALESCE(c.due_at, 0), COALESCE(c.mastery, 0), COALESCE(c.stage, 0)
		   FROM dictionary d
		   LEFT JOIN cards c ON c.word = d.word
		  WHERE `+whereSQL+`
		  ORDER BY COALESCE(c.due_at, 0) ASC, d.word COLLATE NOCASE ASC, d.word ASC
		  LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return WordPage{}, err
	}
	defer rows.Close()

	items := make([]WordItem, 0, pageSize)
	for rows.Next() {
		var item WordItem
		var accepted string
		if err := rows.Scan(&item.Word, &item.Phonetic, &accepted, &item.Pos, &item.Detail,
			&item.Translation, &item.Definition, &item.Forms, &item.Tags,
			&item.DueAt, &item.Mastery, &item.Stage); err != nil {
			return WordPage{}, err
		}
		item.Accepted = splitAccepted(accepted)
		item.MasteryLabel = MasteryLabel(item.Mastery)
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return WordPage{}, err
	}
	return WordPage{Items: items, Total: total, Page: page, PageSize: pageSize, TotalPages: totalPages}, nil
}

// ResetWordsForRelearning 把一个或多个单词的掌握程度清零，重新从第一阶段（20 分钟后）开始复习。
func (s *Store) ResetWordsForRelearning(words []string, now time.Time) (int, error) {
	if len(words) == 0 {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	seen := make(map[string]bool, len(words))
	dueAt := now.Add(ebbinghaus.IntervalAt(0)).Unix()
	affected := 0
	for _, raw := range words {
		word := strings.TrimSpace(raw)
		if word == "" || seen[word] {
			continue
		}
		seen[word] = true
		res, err := tx.Exec(
			`UPDATE cards SET mastery=0, stage=0, due_at=?, last_review=0, lapses=0 WHERE word=?`,
			dueAt, word)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			affected += int(n)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("保存重新学习状态失败: %w", err)
	}
	return affected, nil
}
