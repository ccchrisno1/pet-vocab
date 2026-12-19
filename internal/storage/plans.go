package storage

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"pet-vocab/internal/scheduler"
)

// DefaultReviewPlanName 是内置默认复习计划的名称（与“关于”里的艾宾浩斯遗忘曲线对应）。
const DefaultReviewPlanName = "艾宾浩斯复习计划"

// ReviewPlan 是一套可命名、可切换的复习计划。
type ReviewPlan struct {
	ID        int64            `json:"id"`
	Name      string           `json:"name"`
	Config    scheduler.Config `json:"config"`
	IsDefault bool             `json:"isDefault"`
	IsActive  bool             `json:"isActive"`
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
	return &p, nil
}

// ListReviewPlans 返回所有复习计划，按显示顺序排列。
func (s *Store) ListReviewPlans() ([]ReviewPlan, error) {
	rows, err := s.db.Query(
		`SELECT id, name, config, is_default, is_active
		   FROM review_plans ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]ReviewPlan, 0)
	for rows.Next() {
		p, err := scanReviewPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// GetReviewPlan 按 id 取复习计划，不存在时返回 nil。
func (s *Store) GetReviewPlan(id int64) (*ReviewPlan, error) {
	row := s.db.QueryRow(
		`SELECT id, name, config, is_default, is_active FROM review_plans WHERE id=?`, id)
	p, err := scanReviewPlan(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return p, err
}

// CreateReviewPlan 新建一个复习计划（默认 inactive，由调用方决定是否激活）。
func (s *Store) CreateReviewPlan(name string, cfg scheduler.Config, isDefault bool) (int64, error) {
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
	res, err := s.db.Exec(
		`INSERT INTO review_plans(name, config, is_default, is_active, sort_order) VALUES(?, ?, ?, 0, ?)`,
		name, string(raw), boolInt(isDefault), sortOrder)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateReviewPlan 更新某个复习计划的配置（名称不变）。
func (s *Store) UpdateReviewPlan(id int64, cfg scheduler.Config) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(`UPDATE review_plans SET config=? WHERE id=?`, string(raw), id)
	if err != nil {
		return err
	}
	if affected, _ := res.RowsAffected(); affected == 0 {
		return fmt.Errorf("复习计划不存在")
	}
	return nil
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
	_, err = s.db.Exec(`DELETE FROM review_plans WHERE id=?`, id)
	return err
}

// EnsureDefaultReviewPlan 首次运行时创建一个默认计划并激活；若已有计划但没有激活项，则激活第一个。
func (s *Store) EnsureDefaultReviewPlan(cfg scheduler.Config) error {
	plans, err := s.ListReviewPlans()
	if err != nil {
		return err
	}
	if len(plans) == 0 {
		id, err := s.CreateReviewPlan(DefaultReviewPlanName, cfg, true)
		if err != nil {
			return err
		}
		return s.SetActiveReviewPlan(id)
	}
	for _, p := range plans {
		if p.IsActive {
			return nil
		}
	}
	return s.SetActiveReviewPlan(plans[0].ID)
}
