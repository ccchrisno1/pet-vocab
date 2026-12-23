package storage

import (
	"database/sql"
	"math"
	"time"

	"pet-vocab/internal/ebbinghaus"
)

// --- 记忆卡操作 ---

const cardColumns = `word,mastery,stage,due_at,last_review,lapses`

// CardStats 是复习计划页展示的整体进度。
type CardStats struct {
	TotalWords     int   `json:"totalWords"`
	DueWords       int   `json:"dueWords"`
	MasteredWords  int   `json:"masteredWords"`
	NextReviewAt   int64 `json:"nextReviewAt"`
	AverageMastery int   `json:"averageMastery"`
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

// NextDueReviewGroup 返回当前最早到期的一组卡片。
// 以最早到期的卡片为基准，把下次复习时间落在 [anchor, anchor+window] 内的卡片
// 归为同一组（包含稍微提前到期的卡片），避免只按 due_at 精确相等而把一组拆散。
func (s *Store) NextDueReviewGroup(now time.Time, window time.Duration, limit int) ([]*ebbinghaus.Card, error) {
	due, err := s.queryCards(`SELECT `+cardColumns+` FROM cards WHERE due_at <= ? ORDER BY due_at ASC, word ASC`, now.Unix())
	if err != nil || len(due) == 0 {
		return nil, err
	}
	cutoff := due[0].DueAt.Add(window)
	group, err := s.queryCards(`SELECT `+cardColumns+` FROM cards WHERE due_at <= ? ORDER BY due_at ASC, word ASC`, cutoff.Unix())
	if err != nil {
		return nil, err
	}
	return sliceReviewGroup(group, cutoff, limit), nil
}

// NextUpcomingReviewGroup 返回最近将要到期的一组卡片，用于用户手动提前复习。
func (s *Store) NextUpcomingReviewGroup(window time.Duration, limit int) ([]*ebbinghaus.Card, error) {
	all, err := s.queryCards(`SELECT ` + cardColumns + ` FROM cards ORDER BY due_at ASC, word ASC`)
	if err != nil || len(all) == 0 {
		return nil, err
	}
	cutoff := all[0].DueAt.Add(window)
	return sliceReviewGroup(all, cutoff, limit), nil
}

func sliceReviewGroup(cards []*ebbinghaus.Card, cutoff time.Time, limit int) []*ebbinghaus.Card {
	out := make([]*ebbinghaus.Card, 0, len(cards))
	for _, c := range cards {
		if c.DueAt.After(cutoff) {
			break
		}
		out = append(out, c)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// GetCardStats 返回复习总览：总词数、待复习词数、平均掌握程度。
func (s *Store) GetCardStats(now time.Time) (CardStats, error) {
	var stats CardStats
	var avg sql.NullFloat64
	err := s.db.QueryRow(
		`SELECT COUNT(*),
		        COALESCE(SUM(CASE WHEN due_at <= ? THEN 1 ELSE 0 END), 0),
		        COALESCE(SUM(CASE WHEN mastery >= 100 THEN 1 ELSE 0 END), 0),
		        COALESCE(MIN(due_at), 0),
		        AVG(mastery)
		   FROM cards`, now.Unix()).
		Scan(&stats.TotalWords, &stats.DueWords, &stats.MasteredWords, &stats.NextReviewAt, &avg)
	if err != nil {
		return stats, err
	}
	if avg.Valid {
		stats.AverageMastery = int(math.Round(avg.Float64))
	}
	return stats, nil
}
