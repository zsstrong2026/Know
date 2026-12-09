package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// isSummaryNotFound 把 GORM 的“记录不存在”等价为 (nil, nil)。
func isSummaryNotFound(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound)
}

// 墨匣「总结」仓储：方案与记录都按 tenant_id + owner_id 隔离；
// 记录是不可变快照，列表查询刻意不取 content（单条可达数十 KB）。

const workbenchSummaryRunSummaryColumns = `id, tenant_id, owner_id, plan_id, plan_name, title,
	status, message, error, date_field, range_start, range_end, timezone,
	docs_total, docs_used, model_id, created_at, finished_at`

// summaryPlanMutableFields 是 UpdateSummaryPlan 的白名单。
var summaryPlanMutableFields = map[string]bool{
	"name":            true,
	"template_source": true,
	"template_id":     true,
	"template_name":   true,
	"template_text":   true,
	"date_field":      true,
	"default_range":   true,
	"tag_mode":        true,
	"tag_ids":         true,
	"instruction":     true,
	"output_language": true,
	"model_id":        true,
	"updated_at":      true,
}

// ListSummaryPlans 按更新时间倒序取方案，最多 50 条。
func (r *workbenchRepository) ListSummaryPlans(
	ctx context.Context, tenantID uint64, ownerID string,
) ([]*types.WorkbenchSummaryPlan, error) {
	rows := make([]*types.WorkbenchSummaryPlan, 0, types.WorkbenchSummaryMaxPlans)
	err := r.db.WithContext(ctx).
		Table("workbench_summary_plans").
		Where("tenant_id = ? AND owner_id = ?", tenantID, ownerID).
		Order("updated_at DESC").
		Limit(types.WorkbenchSummaryMaxPlans).
		Find(&rows).Error
	return rows, err
}

// CountSummaryPlans 配额兜底。
func (r *workbenchRepository) CountSummaryPlans(
	ctx context.Context, tenantID uint64, ownerID string,
) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).
		Table("workbench_summary_plans").
		Where("tenant_id = ? AND owner_id = ?", tenantID, ownerID).
		Count(&count).Error
	return count, err
}

// GetSummaryPlan 取方案；不存在或越权返回 (nil, nil)，由服务层统一报 404。
func (r *workbenchRepository) GetSummaryPlan(
	ctx context.Context, tenantID uint64, ownerID, id string,
) (*types.WorkbenchSummaryPlan, error) {
	var plan types.WorkbenchSummaryPlan
	err := r.db.WithContext(ctx).
		Table("workbench_summary_plans").
		Where("id = ? AND tenant_id = ? AND owner_id = ?", id, tenantID, ownerID).
		Take(&plan).Error
	if isSummaryNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &plan, nil
}

// CreateSummaryPlan 插入一行方案。
func (r *workbenchRepository) CreateSummaryPlan(
	ctx context.Context, plan *types.WorkbenchSummaryPlan,
) error {
	var templateID any
	if plan.TemplateID != nil {
		templateID = *plan.TemplateID
	}
	return r.db.WithContext(ctx).Table("workbench_summary_plans").Create(map[string]any{
		"id":              plan.ID,
		"tenant_id":       plan.TenantID,
		"owner_id":        plan.OwnerID,
		"name":            plan.Name,
		"template_source": plan.TemplateSource,
		"template_id":     templateID,
		"template_name":   plan.TemplateName,
		"template_text":   plan.TemplateText,
		"date_field":      plan.DateField,
		"default_range":   plan.DefaultRange,
		"tag_mode":        plan.TagMode,
		"tag_ids":         plan.TagIDsJSON,
		"instruction":     plan.Instruction,
		"output_language": plan.OutputLanguage,
		"model_id":        plan.ModelID,
		"created_at":      plan.CreatedAt,
		"updated_at":      plan.UpdatedAt,
	}).Error
}

// UpdateSummaryPlan 只写白名单列，返回更新后的整行。
func (r *workbenchRepository) UpdateSummaryPlan(
	ctx context.Context, tenantID uint64, ownerID, id string, fields map[string]any,
) (*types.WorkbenchSummaryPlan, error) {
	updates := make(map[string]any, len(fields)+1)
	for key, value := range fields {
		if summaryPlanMutableFields[key] {
			updates[key] = value
		}
	}
	if len(updates) == 0 {
		return r.GetSummaryPlan(ctx, tenantID, ownerID, id)
	}
	updates["updated_at"] = time.Now().UTC()
	result := r.db.WithContext(ctx).
		Table("workbench_summary_plans").
		Where("id = ? AND tenant_id = ? AND owner_id = ?", id, tenantID, ownerID).
		Updates(updates)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, nil
	}
	return r.GetSummaryPlan(ctx, tenantID, ownerID, id)
}

// DeleteSummaryPlan 硬删方案；历史记录保留 plan_id 仅作溯源。
func (r *workbenchRepository) DeleteSummaryPlan(
	ctx context.Context, tenantID uint64, ownerID, id string,
) (int64, error) {
	result := r.db.WithContext(ctx).
		Table("workbench_summary_plans").
		Where("id = ? AND tenant_id = ? AND owner_id = ?", id, tenantID, ownerID).
		Delete(nil)
	return result.RowsAffected, result.Error
}

// ListSummaryRuns 取历史记录（不含正文），按创建时间倒序。
func (r *workbenchRepository) ListSummaryRuns(
	ctx context.Context, tenantID uint64, ownerID string, limit int,
) ([]*types.WorkbenchSummaryRun, error) {
	if limit <= 0 || limit > types.WorkbenchSummaryHistoryLimit {
		limit = types.WorkbenchSummaryHistoryLimit
	}
	rows := make([]*types.WorkbenchSummaryRun, 0, limit)
	err := r.db.WithContext(ctx).
		Table("workbench_summary_runs").
		Select(workbenchSummaryRunSummaryColumns).
		Where("tenant_id = ? AND owner_id = ?", tenantID, ownerID).
		Order("created_at DESC").
		Limit(limit).
		Find(&rows).Error
	return rows, err
}

// GetSummaryRun 取单条记录（含正文）。
func (r *workbenchRepository) GetSummaryRun(
	ctx context.Context, tenantID uint64, ownerID, id string,
) (*types.WorkbenchSummaryRun, error) {
	var run types.WorkbenchSummaryRun
	err := r.db.WithContext(ctx).
		Table("workbench_summary_runs").
		Where("id = ? AND tenant_id = ? AND owner_id = ?", id, tenantID, ownerID).
		Take(&run).Error
	if isSummaryNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &run, nil
}

// CreateSummaryRun 插入记录；content 先写空串，生成过程中增量回写。
func (r *workbenchRepository) CreateSummaryRun(
	ctx context.Context, run *types.WorkbenchSummaryRun,
) error {
	var planID any
	if run.PlanID != nil {
		planID = *run.PlanID
	}
	return r.db.WithContext(ctx).Table("workbench_summary_runs").Create(map[string]any{
		"id":          run.ID,
		"tenant_id":   run.TenantID,
		"owner_id":    run.OwnerID,
		"plan_id":     planID,
		"plan_name":   run.PlanName,
		"title":       run.Title,
		"status":      run.Status,
		"content":     run.Content,
		"message":     run.Message,
		"error":       run.Error,
		"date_field":  run.DateField,
		"range_start": run.RangeStart,
		"range_end":   run.RangeEnd,
		"timezone":    run.Timezone,
		"docs_total":  run.DocsTotal,
		"docs_used":   run.DocsUsed,
		"model_id":    run.ModelID,
		"created_at":  run.CreatedAt,
	}).Error
}

// UpdateSummaryRunFields 生成过程中更新状态、进度与部分正文。
func (r *workbenchRepository) UpdateSummaryRunFields(
	ctx context.Context, tenantID uint64, ownerID, id string, fields map[string]any,
) error {
	return r.db.WithContext(ctx).
		Table("workbench_summary_runs").
		Where("id = ? AND tenant_id = ? AND owner_id = ?", id, tenantID, ownerID).
		Updates(fields).Error
}

// TrimSummaryRuns 只保留最近 keep 条，超出部分删除（按创建时间倒序）。
func (r *workbenchRepository) TrimSummaryRuns(
	ctx context.Context, tenantID uint64, ownerID string, keep int,
) error {
	if keep <= 0 {
		keep = types.WorkbenchSummaryHistoryLimit
	}
	sub := r.db.WithContext(ctx).
		Table("workbench_summary_runs").
		Select("id").
		Where("tenant_id = ? AND owner_id = ?", tenantID, ownerID).
		Order("created_at DESC").
		Limit(keep)
	return r.db.WithContext(ctx).
		Table("workbench_summary_runs").
		Where("tenant_id = ? AND owner_id = ?", tenantID, ownerID).
		Where("id NOT IN (?)", sub).
		Delete(nil).Error
}

// summarySourceColumns 是参与总结的文档投影；text 用别名避免与其它列重名。
const summarySourceColumns = `workbench_items.id AS id, workbench_items.title AS title,
	workbench_items.text_content AS text, workbench_items.updated_at AS updated_at,
	workbench_items.created_at AS created_at`

// ListSummarySourceItems 按时间区间、标签条件筛选画布文档。
//
// includeSummaryTag=false 时排除带「总结」标签的产物，避免“总结的总结”；
// 用户在范围确认页手动补选时走 GetSummarySourceItems，不受该排除影响。
func (r *workbenchRepository) ListSummarySourceItems(
	ctx context.Context, tenantID uint64, ownerID, dateField string, from, to time.Time,
	tagIDs []string, tagMode string, includeSummaryTag bool, limit int,
) ([]*types.WorkbenchSummarySource, error) {
	column := "workbench_items.updated_at"
	if dateField == types.WorkbenchSummaryDateFieldCreated {
		column = "workbench_items.created_at"
	}
	q := r.db.WithContext(ctx).
		Table("workbench_items").
		Select(summarySourceColumns).
		Where(`workbench_items.tenant_id = ? AND workbench_items.owner_id = ?
			AND workbench_items.kind = ? AND workbench_items.deleted_at IS NULL`,
			tenantID, ownerID, types.WorkbenchKindCanvas).
		Where(fmt.Sprintf("%s >= ? AND %s < ?", column, column), from, to)

	if len(tagIDs) > 0 && tagMode == types.WorkbenchSummaryTagModeAll {
		for _, tagID := range tagIDs {
			q = q.Where(`EXISTS (SELECT 1 FROM workbench_item_tags l
				JOIN workbench_tags t ON t.id = l.tag_id AND t.tenant_id = l.tenant_id
					AND t.owner_id = l.owner_id AND t.deleted_at IS NULL
				WHERE l.item_id = workbench_items.id AND l.tenant_id = ?
					AND l.owner_id = ? AND l.tag_id = ?)`, tenantID, ownerID, tagID)
		}
	} else if len(tagIDs) > 0 {
		q = q.Where(`EXISTS (SELECT 1 FROM workbench_item_tags l
			JOIN workbench_tags t ON t.id = l.tag_id AND t.tenant_id = l.tenant_id
				AND t.owner_id = l.owner_id AND t.deleted_at IS NULL
			WHERE l.item_id = workbench_items.id AND l.tenant_id = ?
				AND l.owner_id = ? AND l.tag_id IN ?)`, tenantID, ownerID, tagIDs)
	}
	if !includeSummaryTag {
		q = q.Where(`NOT EXISTS (SELECT 1 FROM workbench_item_tags l
			JOIN workbench_tags t ON t.id = l.tag_id AND t.tenant_id = l.tenant_id
				AND t.owner_id = l.owner_id AND t.deleted_at IS NULL
			WHERE l.item_id = workbench_items.id AND l.tenant_id = ?
				AND l.owner_id = ? AND t.name = ?)`,
			tenantID, ownerID, types.WorkbenchSummaryTagName)
	}
	if limit > 0 {
		q = q.Limit(limit)
	}
	rows := make([]*types.WorkbenchSummarySource, 0)
	if err := q.Order(fmt.Sprintf("%s ASC", column)).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if err := r.fillSummarySourceTags(ctx, tenantID, ownerID, rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// CountSummarySourceItems 只计数，用于预览页展示“被「总结」标签排除”的数量。
func (r *workbenchRepository) CountSummarySourceItems(
	ctx context.Context, tenantID uint64, ownerID, dateField string, from, to time.Time,
	tagIDs []string, tagMode string, includeSummaryTag bool,
) (int64, error) {
	column := "workbench_items.updated_at"
	if dateField == types.WorkbenchSummaryDateFieldCreated {
		column = "workbench_items.created_at"
	}
	q := r.db.WithContext(ctx).
		Table("workbench_items").
		Where(`workbench_items.tenant_id = ? AND workbench_items.owner_id = ?
			AND workbench_items.kind = ? AND workbench_items.deleted_at IS NULL`,
			tenantID, ownerID, types.WorkbenchKindCanvas).
		Where(fmt.Sprintf("%s >= ? AND %s < ?", column, column), from, to)
	if len(tagIDs) > 0 && tagMode == types.WorkbenchSummaryTagModeAll {
		for _, tagID := range tagIDs {
			q = q.Where(`EXISTS (SELECT 1 FROM workbench_item_tags l
				WHERE l.item_id = workbench_items.id AND l.tenant_id = ?
					AND l.owner_id = ? AND l.tag_id = ?)`, tenantID, ownerID, tagID)
		}
	} else if len(tagIDs) > 0 {
		q = q.Where(`EXISTS (SELECT 1 FROM workbench_item_tags l
			WHERE l.item_id = workbench_items.id AND l.tenant_id = ?
				AND l.owner_id = ? AND l.tag_id IN ?)`, tenantID, ownerID, tagIDs)
	}
	if !includeSummaryTag {
		q = q.Where(`NOT EXISTS (SELECT 1 FROM workbench_item_tags l
			JOIN workbench_tags t ON t.id = l.tag_id AND t.tenant_id = l.tenant_id
				AND t.owner_id = l.owner_id AND t.deleted_at IS NULL
			WHERE l.item_id = workbench_items.id AND l.tenant_id = ?
				AND l.owner_id = ? AND t.name = ?)`,
			tenantID, ownerID, types.WorkbenchSummaryTagName)
	}
	var count int64
	err := q.Count(&count).Error
	return count, err
}

// GetSummarySourceItems 按 id 取文档（用户手动补选），不做时间/标签过滤。
func (r *workbenchRepository) GetSummarySourceItems(
	ctx context.Context, tenantID uint64, ownerID string, ids []string,
) ([]*types.WorkbenchSummarySource, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows := make([]*types.WorkbenchSummarySource, 0, len(ids))
	err := r.db.WithContext(ctx).
		Table("workbench_items").
		Select(summarySourceColumns).
		Where(`workbench_items.tenant_id = ? AND workbench_items.owner_id = ?
			AND workbench_items.kind = ? AND workbench_items.deleted_at IS NULL
			AND workbench_items.id IN ?`,
			tenantID, ownerID, types.WorkbenchKindCanvas, ids).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if err := r.fillSummarySourceTags(ctx, tenantID, ownerID, rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// fillSummarySourceTags 批量补标签名，避免预览列表 N+1。
func (r *workbenchRepository) fillSummarySourceTags(
	ctx context.Context, tenantID uint64, ownerID string, rows []*types.WorkbenchSummarySource,
) error {
	if len(rows) == 0 {
		return nil
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	tags, err := r.ListTagsByItems(ctx, tenantID, ownerID, ids)
	if err != nil {
		return err
	}
	for _, row := range rows {
		// 先初始化为空数组：无标签文档的 JSON 字段不应是 null。
		row.TagNames = []string{}
		for _, tag := range tags[row.ID] {
			row.TagNames = append(row.TagNames, tag.Name)
		}
	}
	return nil
}
