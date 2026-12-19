package storage

import (
	"database/sql"

	"pet-vocab/internal/sm2"
)

const defaultLibrariesSeedKey = "default_libraries_seeded_v1"

type defaultLibraryDef struct {
	Name  string
	Words []WordEntry
}

// defaultLibraries 是首次运行时自动创建的两个默认单词库，每个 10 个单词。
var defaultLibraries = []defaultLibraryDef{
	{
		Name: "日常高频词",
		Words: []WordEntry{
			{Word: "schedule", Accepted: []string{"日程", "时间表", "安排", "计划"}, Pos: "n./v.", Detail: "例：a busy schedule 繁忙的日程；schedule a meeting 安排会议。"},
			{Word: "budget", Accepted: []string{"预算", "经费", "节省开支"}, Pos: "n./v.", Detail: "例：a monthly budget 月度预算；budget carefully 精打细算。"},
			{Word: "commute", Accepted: []string{"通勤", "上下班往返"}, Pos: "v./n.", Detail: "例：commute to work 通勤上班；a long commute 漫长的通勤。"},
			{Word: "receipt", Accepted: []string{"收据", "发票"}, Pos: "n.", Detail: "例：keep the receipt 保留收据。"},
			{Word: "errand", Accepted: []string{"差事", "跑腿", "跑腿办事"}, Pos: "n.", Detail: "例：run errands 跑腿办事。"},
			{Word: "appliance", Accepted: []string{"家用电器", "电器", "器具"}, Pos: "n.", Detail: "例：kitchen appliances 厨房电器。"},
			{Word: "neighborhood", Accepted: []string{"社区", "邻里", "邻近地区"}, Pos: "n.", Detail: "例：a quiet neighborhood 安静的社区。"},
			{Word: "chore", Accepted: []string{"家务活", "杂务", "琐事"}, Pos: "n.", Detail: "例：do chores 做家务。"},
			{Word: "grocery", Accepted: []string{"食品杂货", "杂货"}, Pos: "n.", Detail: "例：buy groceries 买食品杂货。"},
			{Word: "landlord", Accepted: []string{"房东"}, Pos: "n.", Detail: "例：pay rent to the landlord 向房东付房租。"},
		},
	},
	{
		Name: "学术进阶词",
		Words: []WordEntry{
			{Word: "ephemeral", Accepted: []string{"短暂的", "朝生暮死的", "转瞬即逝的"}, Pos: "adj.", Detail: "强调存在时间极短。例：ephemeral beauty 短暂的美。近义 transient/fleeting。"},
			{Word: "meticulous", Accepted: []string{"一丝不苟的", "极其仔细的", "细致的"}, Pos: "adj.", Detail: "形容做事非常注重细节。例：meticulous planning 周密的计划。近义 careful/precise。"},
			{Word: "ambivalent", Accepted: []string{"矛盾的", "矛盾心理的", "摇摆不定的"}, Pos: "adj.", Detail: "指对某人某事同时存在正反两种感受。例：ambivalent attitude 矛盾态度。"},
			{Word: "ubiquitous", Accepted: []string{"普遍存在的", "无处不在的", "随处可见的"}, Pos: "adj.", Detail: "例：ubiquitous smartphones 无处不在的智能手机。近义 omnipresent。"},
			{Word: "plausible", Accepted: []string{"看似合理的", "似乎可信的", "可信的"}, Pos: "adj.", Detail: "例：a plausible explanation 看似合理的解释。近义 believable/reasonable。"},
			{Word: "arbitrary", Accepted: []string{"任意的", "武断的", "随意的"}, Pos: "adj.", Detail: "例：an arbitrary decision 武断的决定。"},
			{Word: "scrutinize", Accepted: []string{"仔细检查", "审查", "审视"}, Pos: "v.", Detail: "例：scrutinize the contract 仔细审查合同。近义 examine closely。"},
			{Word: "corroborate", Accepted: []string{"证实", "佐证", "支持"}, Pos: "v.", Detail: "例：corroborate the evidence 证实证据。近义 confirm/verify。"},
			{Word: "pragmatic", Accepted: []string{"务实的", "实用的", "讲究实际的"}, Pos: "adj.", Detail: "强调从实际出发。例：a pragmatic approach 务实的做法。近义 practical/realistic。"},
			{Word: "coherent", Accepted: []string{"连贯的", "条理清晰的", "一致的"}, Pos: "adj.", Detail: "例：a coherent argument 连贯的论证。"},
		},
	},
}

// SeedDefaultLibraries 幂等地创建两个默认单词库，并把老版本里不在任何词库的单词归入“我的词库”。
// 只在第一次升级/运行时执行一次；之后用户对默认词库的增删不会被覆盖。
func (s *Store) SeedDefaultLibraries() error {
	seeded, err := s.GetSetting(defaultLibrariesSeedKey)
	if err != nil {
		return err
	}
	if seeded == "1" {
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for idx, def := range defaultLibraries {
		var libID int64
		err := tx.QueryRow(`SELECT id FROM libraries WHERE name=?`, def.Name).Scan(&libID)
		if err == sql.ErrNoRows {
			res, err := tx.Exec(`INSERT INTO libraries(name, is_default, sort_order) VALUES(?, 1, ?)`, def.Name, (idx+1)*10)
			if err != nil {
				return err
			}
			libID, err = res.LastInsertId()
			if err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else {
			if _, err := tx.Exec(`UPDATE libraries SET is_default=1 WHERE id=?`, libID); err != nil {
				return err
			}
		}

		for _, w := range def.Words {
			if _, err := tx.Exec(
				`INSERT INTO dictionary(word, accepted, pos, detail) VALUES(?, ?, ?, ?)
				 ON CONFLICT(word) DO NOTHING`,
				w.Word, joinAccepted(w.Accepted), w.Pos, w.Detail); err != nil {
				return err
			}
			card := sm2.NewCard(w.Word)
			if _, err := tx.Exec(
				`INSERT OR IGNORE INTO cards(word, easiness, interval, repetitions, due_at, last_review, lapses, streak)
				 VALUES(?, ?, ?, ?, ?, ?, ?, ?)`,
				card.Word, card.Easiness, card.Interval, card.Repetitions,
				card.DueAt.Unix(), card.LastReview.Unix(), card.Lapses, card.Streak); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO library_words(library_id, word) VALUES(?, ?)`, libID, w.Word); err != nil {
				return err
			}
		}
	}

	// 老版本的用户词库（dictionary 里曾有的单词）没有词库归属，归入“我的词库”。
	var orphanCount int
	if err := tx.QueryRow(
		`SELECT COUNT(*) FROM dictionary d
		  WHERE NOT EXISTS (SELECT 1 FROM library_words lw WHERE lw.word = d.word)`).Scan(&orphanCount); err != nil {
		return err
	}
	if orphanCount > 0 {
		myID, err := txGetOrCreateLibrary(tx, "我的词库")
		if err != nil {
			return err
		}
		if _, err := tx.Exec(
			`INSERT OR IGNORE INTO library_words(library_id, word)
			 SELECT ?, d.word FROM dictionary d
			  WHERE NOT EXISTS (SELECT 1 FROM library_words lw WHERE lw.word = d.word)`, myID); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(
		`INSERT INTO settings(key, value) VALUES(?, '1')
		 ON CONFLICT(key) DO UPDATE SET value='1'`, defaultLibrariesSeedKey); err != nil {
		return err
	}
	return tx.Commit()
}

func txGetOrCreateLibrary(tx *sql.Tx, name string) (int64, error) {
	var id int64
	err := tx.QueryRow(`SELECT id FROM libraries WHERE name=?`, name).Scan(&id)
	if err == nil {
		return id, nil
	}
	if err != sql.ErrNoRows {
		return 0, err
	}
	var sortOrder int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) + 10 FROM libraries`).Scan(&sortOrder); err != nil {
		return 0, err
	}
	res, err := tx.Exec(`INSERT INTO libraries(name, is_default, sort_order) VALUES(?, 0, ?)`, name, sortOrder)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}
