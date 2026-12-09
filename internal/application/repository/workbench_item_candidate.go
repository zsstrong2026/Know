package repository

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// 归档识别候选池的仓储实现。
//
// 约定：所有查询都带 tenant_id + owner_id，越权即查不到；
// 状态流转只允许 pending → consumed / dismissed，以及 consumed → pending（撤销）。

func (r *workbenchRepository) GetCandidateByFingerprint(
	ctx context.Context, tenantID uint64, ownerID, sourceType, sourceID, fingerprint string,
) (*types.WorkbenchItemCandidate, error) {
	var row types.WorkbenchItemCandidate
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ? AND source_type = ? AND source_id = ? AND fingerprint = ?",
			tenantID, ownerID, sourceType, sourceID, fingerprint).
		First(&row).Error
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *workbenchRepository) CreateCandidate(
	ctx context.Context, candidate *types.WorkbenchItemCandidate,
) error {
	return r.db.WithContext(ctx).Create(candidate).Error
}

// UpdateCandidatePending 只更新 pending 行：用户已经处理过的候选不再被重新归档覆盖。
func (r *workbenchRepository) UpdateCandidatePending(
	ctx context.Context, candidate *types.WorkbenchItemCandidate,
) error {
	return r.db.WithContext(ctx).
		Model(&types.WorkbenchItemCandidate{}).
		Where("id = ? AND status = ?", candidate.ID, types.WorkbenchCandidatePending).
		Updates(map[string]any{
			"source_version": candidate.SourceVersion,
			"source_title":   candidate.SourceTitle,
			"title":          candidate.Title,
			"due_date":       candidate.DueDate,
			"owner_name":     candidate.OwnerName,
			"priority":       candidate.Priority,
			"relation":       candidate.Relation,
			"relation_href":  candidate.RelationHref,
			"evidence":       candidate.Evidence,
			"confidence":     candidate.Confidence,
			"updated_at":     candidate.UpdatedAt,
		}).Error
}

func (r *workbenchRepository) ListCandidates(
	ctx context.Context, tenantID uint64, ownerID, status string, limit int,
) ([]*types.WorkbenchItemCandidate, error) {
	query := r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ? AND status = ?", tenantID, ownerID, status).
		Order("created_at DESC, id DESC")
	if limit > 0 {
		query = query.Limit(limit)
	}
	rows := make([]*types.WorkbenchItemCandidate, 0)
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *workbenchRepository) CountCandidates(
	ctx context.Context, tenantID uint64, ownerID, status string,
) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).
		Model(&types.WorkbenchItemCandidate{}).
		Where("tenant_id = ? AND owner_id = ? AND status = ?", tenantID, ownerID, status).
		Count(&count).Error
	return count, err
}

func (r *workbenchRepository) MarkCandidateConsumed(
	ctx context.Context, tenantID uint64, ownerID, id, rowID, title, due string, at time.Time,
) (bool, error) {
	result := r.db.WithContext(ctx).
		Model(&types.WorkbenchItemCandidate{}).
		Where("id = ? AND tenant_id = ? AND owner_id = ? AND status = ?",
			id, tenantID, ownerID, types.WorkbenchCandidatePending).
		Updates(map[string]any{
			"status":          types.WorkbenchCandidateConsumed,
			"consumed_row_id": rowID,
			"title":           title,
			"due_date":        due,
			"consumed_at":     at,
			"updated_at":      at,
		})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

func (r *workbenchRepository) MarkCandidatesDismissed(
	ctx context.Context, tenantID uint64, ownerID string, ids []string, at time.Time,
) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	result := r.db.WithContext(ctx).
		Model(&types.WorkbenchItemCandidate{}).
		Where("tenant_id = ? AND owner_id = ? AND status = ? AND id IN ?",
			tenantID, ownerID, types.WorkbenchCandidatePending, ids).
		Updates(map[string]any{
			"status":       types.WorkbenchCandidateDismissed,
			"dismissed_at": at,
			"updated_at":   at,
		})
	return result.RowsAffected, result.Error
}

func (r *workbenchRepository) ReopenCandidates(
	ctx context.Context, tenantID uint64, ownerID string, ids []string,
) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	result := r.db.WithContext(ctx).
		Model(&types.WorkbenchItemCandidate{}).
		Where("tenant_id = ? AND owner_id = ? AND status = ? AND id IN ?",
			tenantID, ownerID, types.WorkbenchCandidateConsumed, ids).
		Updates(map[string]any{
			"status":          types.WorkbenchCandidatePending,
			"consumed_row_id": "",
			"consumed_at":     nil,
			"updated_at":      time.Now().UTC(),
		})
	return result.RowsAffected, result.Error
}

func (r *workbenchRepository) DeletePendingBySource(
	ctx context.Context, tenantID uint64, ownerID, sourceType, sourceID string,
) (int64, error) {
	result := r.db.WithContext(ctx).
		Where("tenant_id = ? AND owner_id = ? AND source_type = ? AND source_id = ? AND status = ?",
			tenantID, ownerID, sourceType, sourceID, types.WorkbenchCandidatePending).
		Delete(&types.WorkbenchItemCandidate{})
	return result.RowsAffected, result.Error
}
