package main

import (
	"fmt"
	"strings"

	"pet-vocab/internal/logging"
	"pet-vocab/internal/scheduler"
	"pet-vocab/internal/storage"
)

// activeReviewPlan 返回当前使用中的复习计划；没有时返回 nil。
func (a *App) activeReviewPlan() (*storage.ReviewPlan, error) {
	plans, err := a.store.ListReviewPlans()
	if err != nil {
		return nil, err
	}
	for i := range plans {
		if plans[i].IsActive {
			p := plans[i]
			return &p, nil
		}
	}
	return nil, nil
}

// --- 复习计划管理 ---

func (a *App) reviewPlanOrError(id int64) (*storage.ReviewPlan, error) {
	if a.store == nil {
		return nil, fmt.Errorf("数据库尚未就绪")
	}
	plan, err := a.store.GetReviewPlan(id)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return nil, fmt.Errorf("复习计划不存在")
	}
	return plan, nil
}

// ListReviewPlans 返回所有复习计划（含内置默认计划和用户自定义计划）。
func (a *App) ListReviewPlans() ([]storage.ReviewPlan, error) {
	if a.store == nil {
		return []storage.ReviewPlan{}, nil
	}
	return a.store.ListReviewPlans()
}

// validatePlanLibraryIDs 去重并校验复习计划至少绑定了一个词库。
func validatePlanLibraryIDs(libraryIDs []int64) ([]int64, error) {
	seen := make(map[int64]bool, len(libraryIDs))
	out := make([]int64, 0, len(libraryIDs))
	for _, id := range libraryIDs {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("请至少选择一个要复习的词库")
	}
	return out, nil
}

// CreateReviewPlan 新建一个自定义复习计划，返回其 id（创建后默认未激活）。
// libraryIDs 是要绑定的词库 id 列表，可以绑定一个或多个。
func (a *App) CreateReviewPlan(name string, cfg scheduler.Config, libraryIDs []int64) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, fmt.Errorf("复习计划名称不能为空")
	}
	if err := validateConfig(cfg); err != nil {
		return 0, err
	}
	ids, err := validatePlanLibraryIDs(libraryIDs)
	if err != nil {
		return 0, err
	}
	id, err := a.store.CreateReviewPlan(name, cfg, false, ids)
	if err != nil {
		logging.Warnf("新建复习计划 %q 失败: %v", name, err)
		return 0, err
	}
	logging.Infof("已新建复习计划: %s (id=%d)", name, id)
	return id, nil
}

// UpdateReviewPlan 修改某个复习计划的配置和绑定词库；如果它是当前使用中的计划，同时热更新调度配置。
func (a *App) UpdateReviewPlan(id int64, cfg scheduler.Config, libraryIDs []int64) error {
	if err := validateConfig(cfg); err != nil {
		return err
	}
	ids, err := validatePlanLibraryIDs(libraryIDs)
	if err != nil {
		return err
	}
	plan, err := a.reviewPlanOrError(id)
	if err != nil {
		return err
	}
	if err := a.store.UpdateReviewPlan(id, cfg, ids); err != nil {
		return err
	}
	logging.Infof("已更新复习计划 %q 的配置（绑定 %d 个词库）", plan.Name, len(ids))
	if plan.IsActive {
		return a.SetConfig(cfg)
	}
	return nil
}

// GetReviewPlanDetail 返回复习计划详情（含绑定词库的当前复习进度）。
func (a *App) GetReviewPlanDetail(id int64) (*storage.ReviewPlanDetail, error) {
	plan, err := a.reviewPlanOrError(id)
	if err != nil {
		return nil, err
	}
	progress, err := a.store.GetReviewPlanProgress(id)
	if err != nil {
		return nil, err
	}
	return &storage.ReviewPlanDetail{Plan: *plan, Progress: *progress}, nil
}

// ActivateReviewPlan 切换到指定复习计划，并把它的配置写给桌宠进程热更新。
func (a *App) ActivateReviewPlan(id int64) error {
	plan, err := a.reviewPlanOrError(id)
	if err != nil {
		return err
	}
	if err := a.store.SetActiveReviewPlan(id); err != nil {
		return err
	}
	logging.Infof("已切换到复习计划: %s", plan.Name)
	return a.SetConfig(plan.Config)
}

// DeleteReviewPlan 删除自定义复习计划；若删除的是当前计划，则自动切回列表里的第一个计划。
func (a *App) DeleteReviewPlan(id int64) error {
	plan, err := a.reviewPlanOrError(id)
	if err != nil {
		return err
	}
	if err := a.store.DeleteReviewPlan(id); err != nil {
		return err
	}
	logging.Infof("已删除复习计划: %s", plan.Name)
	if plan.IsActive {
		plans, err := a.store.ListReviewPlans()
		if err != nil {
			return err
		}
		if len(plans) > 0 {
			if err := a.store.SetActiveReviewPlan(plans[0].ID); err != nil {
				return err
			}
			return a.SetConfig(plans[0].Config)
		}
	}
	return nil
}
