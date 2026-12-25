package storage

import (
	"database/sql"
	"time"

	"pet-vocab/internal/ebbinghaus"
)

// --- 记忆卡操作 ---

const cardColumns = `word,mastery,stage,due_at,last_review,lapses`

// CardStats 是复习计划页的总览统计：总词数与已掌握（掌握程度 100%）词数。
type CardStats struct {
	TotalWords    int `json:"totalWords"`
	MasteredWords int `json:"masteredWords"`
}

func (s *Store) hasCard(word string) bool {
	var n int
	s.db.QueryRow(`SELECT 1 FROM cards WHERE word=?`, word).Scan(&n)
	return n == 1
}

// SaveCard 持久化记忆卡。
func (s *Store) SaveCard(c *ebbinghaus.Card) error {
	_, err := s.db.Exec(
		`INSERT INTO cards(word,mastery,stage,due_at,last_review,lapses)
		 VALUES(?,?,?,?,?,?)
		 ON CONFLICT(word) DO UPDATE SET
		   mastery=excluded.mastery, stage=excluded.stage, due_at=excluded.due_at,
		   last_review=excluded.last_review, lapses=excluded.lapses`,
		c.Word, c.Mastery, c.Stage, c.DueAt.Unix(), c.LastReview.Unix(), c.Lapses)
	return err
}

func scanCard(sc rowScanner) (*ebbinghaus.Card, error) {
	c := &ebbinghaus.Card{}
	var due, last int64
	if err := sc.Scan(&c.Word, &c.Mastery, &c.Stage, &due, &last, &c.Lapses); err != nil {
		return nil, err
	}
	c.DueAt = time.Unix(due, 0)
	c.LastReview = time.Unix(last, 0)
	return c, nil
}

func (s *Store) queryCards(query string, args ...interface{}) ([]*ebbinghaus.Card, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*ebbinghaus.Card, 0)
	for rows.Next() {
		c, err := scanCard(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetCard 取记忆卡，不存在返回 nil。
func (s *Store) GetCard(word string) (*ebbinghaus.Card, error) {
	c, err := scanCard(s.db.QueryRow(`SELECT `+cardColumns+` FROM cards WHERE word=?`, word))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return c, err
}

// ReviewGroup 是按原始到期时间划分的一组单词，ScheduledAt 是这一组的统一复习时间。
type ReviewGroup struct {
	Cards       []*ebbinghaus.Card
	ScheduledAt time.Time
}

// ReviewGroups 把所有单词按 dueAt 正序划分成组：
// 每组以第一个（最早到期）单词的 dueAt 为组长，后续到期时间不超过
// 组长时间 + window 的单词都进入这一组，组内单词数量不设上限。
func (s *Store) ReviewGroups(window time.Duration) ([]ReviewGroup, error) {
	all, err := s.queryCards(`SELECT ` + cardColumns + ` FROM cards ORDER BY due_at ASC, word ASC`)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	groups := make([]ReviewGroup, 0)
	for len(all) > 0 {
		anchor := all[0].DueAt
		cutoff := anchor.Add(window)
		n := 1
		for n < len(all) && !all[n].DueAt.After(cutoff) {
			n++
		}
		cards := make([]*ebbinghaus.Card, n)
		copy(cards, all[:n])
		groups = append(groups, ReviewGroup{Cards: cards, ScheduledAt: anchor})
		all = all[n:]
	}
	return groups, nil
}

// GetCardStats 返回总词数和已掌握词数。
func (s *Store) GetCardStats() (CardStats, error) {
	var stats CardStats
	err := s.db.QueryRow(
		`SELECT COUNT(*),
		        COALESCE(SUM(CASE WHEN mastery >= 100 THEN 1 ELSE 0 END), 0)
		   FROM cards`).
		Scan(&stats.TotalWords, &stats.MasteredWords)
	return stats, err
}
