package storage

import (
	"database/sql"
	"time"

	"pet-vocab/internal/sm2"
)

// --- 记忆卡操作 ---

const cardColumns = `word,easiness,interval,repetitions,due_at,last_review,lapses,streak`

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

func scanCard(sc rowScanner) (*sm2.Card, error) {
	c := &sm2.Card{}
	var due, last int64
	if err := sc.Scan(&c.Word, &c.Easiness, &c.Interval, &c.Repetitions, &due, &last, &c.Lapses, &c.Streak); err != nil {
		return nil, err
	}
	c.DueAt = time.Unix(due, 0)
	c.LastReview = time.Unix(last, 0)
	return c, nil
}

// GetCard 取记忆卡，不存在返回 nil。
func (s *Store) GetCard(word string) (*sm2.Card, error) {
	c, err := scanCard(s.db.QueryRow(`SELECT `+cardColumns+` FROM cards WHERE word=?`, word))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return c, err
}

// DueCardsForPlan 只返回某个复习计划所绑定词库里的到期记忆卡。
// 同一个单词属于多个已绑定词库时只返回一次。
func (s *Store) DueCardsForPlan(planID int64) ([]*sm2.Card, error) {
	now := time.Now().Unix()
	rows, err := s.db.Query(
		`SELECT c.word,c.easiness,c.interval,c.repetitions,c.due_at,c.last_review,c.lapses,c.streak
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
		c, err := scanCard(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// NextCardForPlan 返回某个复习计划所绑定词库里最近将要到期的记忆卡（不限制是否已到期）。
func (s *Store) NextCardForPlan(planID int64) (*sm2.Card, error) {
	c, err := scanCard(s.db.QueryRow(
		`SELECT c.word,c.easiness,c.interval,c.repetitions,c.due_at,c.last_review,c.lapses,c.streak
		   FROM cards c
		  WHERE EXISTS (
		        SELECT 1
		          FROM plan_libraries pl
		          JOIN library_words lw ON lw.library_id = pl.library_id
		         WHERE pl.plan_id = ? AND lw.word = c.word
		    )
		  ORDER BY c.due_at ASC, c.word ASC
		  LIMIT 1`, planID))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return c, err
}
