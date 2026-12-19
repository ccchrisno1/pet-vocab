package storage

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"pet-vocab/internal/scheduler"
)

// DefaultReviewPlanName 是内置默认复习计划的名称（与“关于”里的艾宾浩斯遗忘曲线对应）。
const DefaultReviewPlanName = "艾宾浩斯复习计划"

// planLibrariesBackfillKey 记录是否已经把旧版本的复习计划补绑词库。
// 只在升级后的第一次启动做一次，之后允许某个计划因词库被删除而暂时没有绑定。
const planLibrariesBackfillKey = "plan_libraries_backfill_v1"

// ReviewPlan 是一套可命名、可切换的复习计划，可以绑定一个或多个单词库。
type ReviewPlan struct {
	ID         int64            `json:"id"`
	Name       string           `json:"name"`
	Config     scheduler.Config `json:"config"`
	IsDefault  bool             `json:"isDefault"`
	IsActive   bool             `json:"isActive"`
	LibraryIDs []int64          `json:"libraryIds"`
}

// PlanProgress 是一套复习计划当前的复习进度。
// 同一个单词如果属于多个已绑定词库，只计算一次。
type PlanProgress struct {
	PlanID        int64 `json:"planId"`
	TotalWords    int   `json:"totalWords"`
	DueWords      int   `json:"dueWords"`
	ReviewedWords int   `json:"reviewedWords"` // 至少复习过一次（连续答对次数 > 0）
	MasteredWords int   `json:"masteredWords"` // 连续答对 >= 5 次
}

// ReviewPlanDetail 是复习计划详情页所需的数据。
type ReviewPlanDetail struct {
	Plan     ReviewPlan   `json:"plan"`
	Progress PlanProgress `json:"progress"`
}

type rowScanner interface {
	Scan(dest ...interface{}) error
}

func scanReviewPlan(sc rowScanner) (*ReviewPlan, error) {
	var p ReviewPlan
	var raw string
	var isDefault, isActive int
	if err := sc.Scan(&p.ID, &p.Name, &raw, &isDefault, &isActive); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(raw), &p.Config); err != nil {
		return nil, fmt.Errorf("解析复习计划 %q 的配置失败: %w", p.Name, err)
	}
	p.IsDefault = isDefault != 0
	p.IsActive = isActive != 0
	p.LibraryIDs = []int64{}
	return &p, nil
}

// planLibraryIDs 返回复习计划绑定的词库 id。
func (s *Store) planLibraryIDs(planID int64) ([]int64, error) {
	rows, err := s.db.Query(`SELECT library_id FROM plan_libraries WHERE plan_id=? ORDER BY library_id ASC`, planID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ListReviewPlans 返回所有复习计划（含绑定的词库），按显示顺序排列。
func (s *Store) ListReviewPlans() ([]ReviewPlan, error) {
	rows, err := s.db.Query(
		`SELECT id, name, config, is_default, is_active
		   FROM review_plans ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		return nil, err
	}

	out := make([]ReviewPlan, 0)
	for rows.Next() {
		p, err := scanReviewPlan(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, *p)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	for i := range out {
		ids, err := s.planLibraryIDs(out[i].ID)
		if err != nil {
			return nil, err
		}
		out[i].LibraryIDs = ids
	}
	return out, nil
}

// GetReviewPlan 按 id 取复习计划，不存在时返回 nil。
func (s *Store) GetReviewPlan(id int64) (*ReviewPlan, error) {
	row := s.db.QueryRow(
		`SELECT id, name, config, is_default, is_active FROM review_plans WHERE id=?`, id)
	p, err := scanReviewPlan(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	ids, err := s.planLibraryIDs(id)
	if err != nil {
		return nil, err
	}
	p.LibraryIDs = ids
	return p, nil
}

func uniqueLibraryIDs(ids []int64) []int64 {
	seen := make(map[int64]bool, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// replacePlanLibrariesTx 在事务里把某个复习计划的绑定词库整体替换为 ids。
func replacePlanLibrariesTx(tx *sql.Tx, planID int64, ids []int64) error {
	for _, libID := range ids {
		var exists int
		err := tx.QueryRow(`SELECT 1 FROM libraries WHERE id=?`, libID).Scan(&exists)
		if err == sql.ErrNoRows {
			return fmt.Errorf("词库不存在（id=%d）", libID)
		}
		if err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM plan_libraries WHERE plan_id=?`, planID); err != nil {
		return err
	}
	for _, libID := range ids {
		if _, err := tx.Exec(`INSERT INTO plan_libraries(plan_id, library_id) VALUES(?, ?)`, planID, libID); err != nil {
			return err
		}
	}
	return nil
}

// CreateReviewPlan 新建一个复习计划（默认 inactive，由调用方决定是否激活）。
// libraryIDs 是该计划要复习的词库 id 列表，可以传一个或多个。
func (s *Store) CreateReviewPlan(name string, cfg scheduler.Config, isDefault bool, libraryIDs []int64) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, fmt.Errorf("复习计划名称不能为空")
	}

	var exists int
	err := s.db.QueryRow(`SELECT 1 FROM review_plans WHERE name=?`, name).Scan(&exists)
	if err == nil {
		return 0, fmt.Errorf("已存在同名复习计划：%s", name)
	}
	if err != sql.ErrNoRows {
		return 0, err
	}

	raw, err := json.Marshal(cfg)
	if err != nil {
		return 0, err
	}
	var sortOrder int
	if err := s.db.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) + 10 FROM review_plans`).Scan(&sortOrder); err != nil {
		return 0, err
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	res, err := tx.Exec(
		`INSERT INTO review_plans(name, config, is_default, is_active, sort_order) VALUES(?, ?, ?, 0, ?)`,
		name, string(raw), boolInt(isDefault), sortOrder)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err := replacePlanLibrariesTx(tx, id, uniqueLibraryIDs(libraryIDs)); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

// UpdateReviewPlan 更新某个复习计划的配置和绑定词库（名称不变）。
func (s *Store) UpdateReviewPlan(id int64, cfg scheduler.Config, libraryIDs []int64) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	res, err := tx.Exec(`UPDATE review_plans SET config=? WHERE id=?`, string(raw), id)
	if err != nil {
		return err
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return fmt.Errorf("复习计划不存在")
	}
	if err := replacePlanLibrariesTx(tx, id, uniqueLibraryIDs(libraryIDs)); err != nil {
		return err
	}
	return tx.Commit()
}

// SetReviewPlanLibraries 只替换某个复习计划绑定的词库（用于升级时给旧计划补全绑定）。
func (s *Store) SetReviewPlanLibraries(planID int64, libraryIDs []int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRow(`SELECT 1 FROM review_plans WHERE id=?`, planID).Scan(&exists); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("复习计划不存在")
		}
		return err
	}
	if err := replacePlanLibrariesTx(tx, planID, uniqueLibraryIDs(libraryIDs)); err != nil {
		return err
	}
	return tx.Commit()
}

// SetActiveReviewPlan 把指定计划设为唯一使用中的计划。
func (s *Store) SetActiveReviewPlan(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRow(`SELECT 1 FROM review_plans WHERE id=?`, id).Scan(&exists); err != nil {
		if err == sql.ErrNoRows {
			return fmt.Errorf("复习计划不存在")
		}
		return err
	}
	if _, err := tx.Exec(`UPDATE review_plans SET is_active = CASE WHEN id=? THEN 1 ELSE 0 END`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// DeleteReviewPlan 删除一个自定义复习计划（默认计划不允许删除）。
func (s *Store) DeleteReviewPlan(id int64) error {
	p, err := s.GetReviewPlan(id)
	if err != nil {
		return err
	}
	if p == nil {
		return fmt.Errorf("复习计划不存在")
	}
	if p.IsDefault {
		return fmt.Errorf("默认复习计划不能删除")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM plan_libraries WHERE plan_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM review_plans WHERE id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// EnsureDefaultReviewPlan 首次运行时创建一个默认计划（绑定当前所有词库）并激活；
// 若已有计划但没有激活项，则激活第一个。升级后首次启动还会给没有任何词库绑定的旧计划补绑全部词库。
func (s *Store) EnsureDefaultReviewPlan(cfg scheduler.Config) error {
	plans, err := s.ListReviewPlans()
	if err != nil {
		return err
	}
	if len(plans) == 0 {
		libs, err := s.ListLibraries()
		if err != nil {
			return err
		}
		ids := make([]int64, 0, len(libs))
		for _, lib := range libs {
			ids = append(ids, lib.ID)
		}
		id, err := s.CreateReviewPlan(DefaultReviewPlanName, cfg, true, ids)
		if err != nil {
			return err
		}
		if err := s.SetActiveReviewPlan(id); err != nil {
			return err
		}
		return s.SetSetting(planLibrariesBackfillKey, "1")
	}

	hasActive := false
	for _, p := range plans {
		if p.IsActive {
			hasActive = true
			break
		}
	}
	if !hasActive {
		if err := s.SetActiveReviewPlan(plans[0].ID); err != nil {
			return err
		}
	}

	backfilled, err := s.GetSetting(planLibrariesBackfillKey)
	if err != nil {
		return err
	}
	if backfilled == "1" {
		return nil
	}
	libs, err := s.ListLibraries()
	if err != nil {
		return err
	}
	allIDs := make([]int64, 0, len(libs))
	for _, lib := range libs {
		allIDs = append(allIDs, lib.ID)
	}
	for _, p := range plans {
		if len(p.LibraryIDs) == 0 {
			if err := s.SetReviewPlanLibraries(p.ID, allIDs); err != nil {
				return err
			}
		}
	}
	return s.SetSetting(planLibrariesBackfillKey, "1")
}

// GetReviewPlanProgress 返回某个复习计划当前绑定的所有词库（去重）的复习进度。
func (s *Store) GetReviewPlanProgress(planID int64) (*PlanProgress, error) {
	p, err := s.GetReviewPlan(planID)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, fmt.Errorf("复习计划不存在")
	}
	now := time.Now().Unix()
	progress := &PlanProgress{PlanID: planID}
	err = s.db.QueryRow(
		`SELECT
		        COUNT(DISTINCT lw.word),
		        COUNT(DISTINCT CASE WHEN c.due_at IS NOT NULL AND c.due_at <= ? THEN lw.word END),
		        COUNT(DISTINCT CASE WHEN COALESCE(c.repetitions, 0) > 0 THEN lw.word END),
		        COUNT(DISTINCT CASE WHEN COALESCE(c.repetitions, 0) >= 5 THEN lw.word END)
		   FROM plan_libraries pl
		   JOIN library_words lw ON lw.library_id = pl.library_id
		   LEFT JOIN cards c ON c.word = lw.word
		  WHERE pl.plan_id = ?`, now, planID).
		Scan(&progress.TotalWords, &progress.DueWords, &progress.ReviewedWords, &progress.MasteredWords)
	if err != nil {
		return nil, err
	}
	return progress, nil
}
