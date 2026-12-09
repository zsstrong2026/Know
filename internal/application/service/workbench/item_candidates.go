// 归档识别候选池的服务实现。
//
// 与 IM 待办候选分开：这里是「归档后识别出的待办」，用户在事项模块确认后才写事项表。
// 服务端不解析 Y.Doc，只按 (来源, 指纹) 维护候选的待确认状态。
package workbench

import (
	"context"
	"errors"
	"strings"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// 候选列表与批量操作的上限：与识别接口 50 条/次对齐，避免一次确认拖垮前端。
const (
	workbenchCandidateListLimit  = 200
	workbenchCandidateBatchLimit = 200
)

// SaveItemCandidates 归档后把识别结果写入候选池。
//
// 幂等口径：同来源 + 同指纹（标题+截止日）只保留一行；
// pending 行更新内容，已忽略/已确认的行直接跳过，避免用户处理过的事再被翻出来。
func (s *Service) SaveItemCandidates(
	ctx context.Context, req *types.WorkbenchItemCandidateSaveRequest,
) (*types.WorkbenchItemCandidateSaveResult, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, apperrors.NewBadRequestError("request body is required")
	}
	req.Normalize()
	if req.SourceType != types.WorkbenchCandidateSourceItem &&
		req.SourceType != types.WorkbenchCandidateSourceDoc {
		return nil, apperrors.NewBadRequestError("unsupported candidate source type")
	}
	if req.SourceID == "" {
		return nil, apperrors.NewBadRequestError("source_id is required")
	}
	if err := s.assertCandidateSource(ctx, tenantID, ownerID, req.SourceType, req.SourceID); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	result := &types.WorkbenchItemCandidateSaveResult{}
	seen := make(map[string]struct{}, len(req.Items))
	for _, input := range req.Items {
		if input.Title == "" {
			result.Skipped++
			continue
		}
		fingerprint := types.WorkbenchItemCandidateFingerprint(input.Title, input.Due)
		// 同一次识别里重复出现的条目只保留第一条。
		if _, ok := seen[fingerprint]; ok {
			result.Skipped++
			continue
		}
		seen[fingerprint] = struct{}{}

		candidate := &types.WorkbenchItemCandidate{
			TenantID:      tenantID,
			OwnerID:       ownerID,
			SourceType:    req.SourceType,
			SourceID:      req.SourceID,
			SourceVersion: req.SourceVersion,
			SourceTitle:   req.SourceTitle,
			Fingerprint:   fingerprint,
			Title:         input.Title,
			DueDate:       input.Due,
			OwnerName:     input.Owner,
			Priority:      input.Priority,
			Relation:      input.Relation,
			RelationHref:  input.RelationHref,
			Evidence:      input.Evidence,
			Confidence:    input.Confidence,
			Status:        types.WorkbenchCandidatePending,
			CreatedAt:     now,
			UpdatedAt:     now,
		}

		existing, getErr := s.repo.GetCandidateByFingerprint(
			ctx, tenantID, ownerID, req.SourceType, req.SourceID, fingerprint)
		if getErr != nil && !errors.Is(getErr, gorm.ErrRecordNotFound) {
			return nil, getErr
		}
		if getErr == nil && existing != nil {
			// 已忽略/已确认：保持用户决定，不再重新提示。
			if existing.Status != types.WorkbenchCandidatePending {
				result.Skipped++
				continue
			}
			candidate.ID = existing.ID
			if err := s.repo.UpdateCandidatePending(ctx, candidate); err != nil {
				return nil, err
			}
			result.Updated++
			continue
		}

		candidate.ID = uuid.NewString()
		if err := s.repo.CreateCandidate(ctx, candidate); err != nil {
			// 并发归档同一文档时唯一索引会拦住后写者：回查一次按更新处理。
			if raced, raceErr := s.repo.GetCandidateByFingerprint(
				ctx, tenantID, ownerID, req.SourceType, req.SourceID, fingerprint); raceErr == nil && raced != nil {
				if raced.Status != types.WorkbenchCandidatePending {
					result.Skipped++
					continue
				}
				candidate.ID = raced.ID
				if err := s.repo.UpdateCandidatePending(ctx, candidate); err != nil {
					return nil, err
				}
				result.Updated++
				continue
			}
			return nil, err
		}
		result.Inserted++
	}

	pending, err := s.repo.CountCandidates(ctx, tenantID, ownerID, types.WorkbenchCandidatePending)
	if err != nil {
		return nil, err
	}
	result.PendingCount = pending
	return result, nil
}

// assertCandidateSource 校验来源归属：条目必须属于当前用户；
// 章节文档在注入文档归档依赖时同样校验任务归属。
func (s *Service) assertCandidateSource(
	ctx context.Context, tenantID uint64, ownerID, sourceType, sourceID string,
) error {
	if sourceType == types.WorkbenchCandidateSourceItem {
		if _, err := s.repo.GetItemMeta(ctx, tenantID, ownerID, sourceID); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return notFound("workbench item not found")
			}
			return err
		}
		return nil
	}
	if s.docArchive != nil {
		if _, err := s.docArchive.GetTask(ctx, sourceID); err != nil {
			return notFound("document task not found")
		}
	}
	return nil
}

// ListItemCandidates 列出候选；默认只给 pending，列表上限固定，避免一次拉爆前端。
func (s *Service) ListItemCandidates(
	ctx context.Context, status string,
) ([]*types.WorkbenchItemCandidate, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	status = strings.TrimSpace(status)
	if status == "" {
		status = types.WorkbenchCandidatePending
	}
	if status != types.WorkbenchCandidatePending && status != types.WorkbenchCandidateDismissed {
		return nil, apperrors.NewBadRequestError("unsupported candidate status")
	}
	rows, err := s.repo.ListCandidates(ctx, tenantID, ownerID, status, workbenchCandidateListLimit)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = make([]*types.WorkbenchItemCandidate, 0)
	}
	return rows, nil
}

// CountItemCandidates 角标计数：只统计待确认。
func (s *Service) CountItemCandidates(ctx context.Context) (int64, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return 0, err
	}
	return s.repo.CountCandidates(ctx, tenantID, ownerID, types.WorkbenchCandidatePending)
}

// ConsumeItemCandidates 确认落表后的状态回写。
//
// 前端先写事项表再调这里：写表成功但本接口失败时，候选会残留 pending，
// 下次确认会被事项表指纹去重拦住，不会产生重复行。
func (s *Service) ConsumeItemCandidates(
	ctx context.Context, items []types.WorkbenchItemCandidateConsumeItem,
) (int, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return 0, err
	}
	if len(items) == 0 {
		return 0, nil
	}
	if len(items) > workbenchCandidateBatchLimit {
		items = items[:workbenchCandidateBatchLimit]
	}
	now := time.Now().UTC()
	consumed := 0
	for _, item := range items {
		id := strings.TrimSpace(item.ID)
		rowID := strings.TrimSpace(item.RowID)
		if id == "" || rowID == "" {
			continue
		}
		ok, err := s.repo.MarkCandidateConsumed(
			ctx, tenantID, ownerID, id, rowID,
			strings.TrimSpace(item.Title), strings.TrimSpace(item.Due), now)
		if err != nil {
			return consumed, err
		}
		if ok {
			consumed++
		}
	}
	return consumed, nil
}

// DismissItemCandidates 忽略候选：记录 dismissed，后续重新归档不再生成同指纹候选。
func (s *Service) DismissItemCandidates(ctx context.Context, ids []string) (int64, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return 0, err
	}
	ids = normalizeCandidateIDs(ids)
	if len(ids) == 0 {
		return 0, nil
	}
	return s.repo.MarkCandidatesDismissed(ctx, tenantID, ownerID, ids, time.Now().UTC())
}

// ReopenItemCandidates 撤销确认：把 consumed 候选退回 pending，配合前端删行使用。
func (s *Service) ReopenItemCandidates(ctx context.Context, ids []string) (int64, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return 0, err
	}
	ids = normalizeCandidateIDs(ids)
	if len(ids) == 0 {
		return 0, nil
	}
	return s.repo.ReopenCandidates(ctx, tenantID, ownerID, ids)
}

// dropPendingCandidatesForItem 条目删除/进回收站时清理未确认候选。
// 已确认的事项保持不动：它们已经是用户资产，不随来源文档消失。
func (s *Service) dropPendingCandidatesForItem(ctx context.Context, tenantID uint64, ownerID, itemID string) {
	if _, err := s.repo.DeletePendingBySource(
		ctx, tenantID, ownerID, types.WorkbenchCandidateSourceItem, itemID); err != nil {
		// 清理失败不影响删除主流程，下次归档也不会复活已删文档的候选。
		return
	}
}

// normalizeCandidateIDs 去空白、去重并截断批量上限。
func normalizeCandidateIDs(ids []string) []string {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
		if len(out) >= workbenchCandidateBatchLimit {
			break
		}
	}
	return out
}
