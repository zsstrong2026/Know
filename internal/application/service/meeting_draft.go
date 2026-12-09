package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/service/sop"
	"github.com/Tencent/WeKnora/internal/types"
)

// SOP 事项写入口（由 *sop.ItemService 适配，容器里注入）。
// 只依赖这一个窄接口：会议室不感知 SOP 的仓储与引擎。
type SOPItemWriter interface {
	Create(ctx context.Context, tenantID uint64, userID, projectID string, in sop.CreateItemInput) (*types.SopItem, error)
	Update(ctx context.Context, tenantID uint64, userID, id string, in sop.UpdateItemInput) (*types.SopItem, error)
	Get(ctx context.Context, tenantID uint64, id string) (*types.SopItem, error)
}

// 事项草稿层业务错误（handler 判等映射 400/409）。
var (
	ErrItemDraftUnavailable = errors.New("meeting: item drafts are not available")
	ErrItemDraftNotEditable = errors.New("meeting: only draft items can be edited")
	ErrItemSyncNoDrafts     = errors.New("meeting: no draft items to sync")
	ErrItemSyncNoProject    = errors.New("meeting: project_id is required")
	ErrItemSyncInvalidMode  = errors.New("meeting: invalid sync mode")
	ErrItemBackfillNoSource = errors.New("meeting: this meeting has no source item to backfill")
)

// GenerateItemDrafts 把讨论结果整理为结构化事项草稿。
//
// 重新整理会作废上一批未同步草稿（已同步行保留），并以新 batch_no 落库，
// 保证「同一批次 seq 唯一」与「历史可回溯」。
func (s *meetingService) GenerateItemDrafts(
	ctx context.Context, tenantID uint64, roomID string, userID string,
) ([]*types.MeetingItemDraft, error) {
	room, err := s.roomRepo.GetByID(ctx, roomID, tenantID)
	if err != nil {
		return nil, err
	}
	if err := ensureRoomActive(room); err != nil {
		return nil, err
	}
	if s.drafts == nil {
		return nil, ErrItemDraftUnavailable
	}
	specs, err := s.engine.GenerateItemDrafts(ctx, room)
	if err != nil {
		return nil, err
	}
	if err := s.drafts.DiscardDrafts(ctx, roomID); err != nil {
		return nil, err
	}
	maxBatch, err := s.drafts.MaxBatchNo(ctx, roomID)
	if err != nil {
		return nil, err
	}
	rows := make([]*types.MeetingItemDraft, 0, len(specs))
	for i, spec := range specs {
		rows = append(rows, &types.MeetingItemDraft{
			TenantID: tenantID, MeetingRoomID: roomID,
			BatchNo: maxBatch + 1, Seq: i + 1,
			Title: spec.Title, Description: spec.Description,
			Kind: spec.Kind, Priority: spec.Priority, Owner: spec.Owner,
			Acceptance: spec.Acceptance, ParentSeq: spec.ParentSeq,
			Status: types.MeetingItemDraftStatusDraft,
		})
	}
	if err := s.drafts.CreateBatch(ctx, rows); err != nil {
		return nil, err
	}
	return s.drafts.ListLatestBatch(ctx, roomID)
}

// ListItemDrafts 最新一批草稿（含已同步行，前端据此展示状态与回链）。
func (s *meetingService) ListItemDrafts(
	ctx context.Context, tenantID uint64, roomID string,
) ([]*types.MeetingItemDraft, error) {
	if _, err := s.roomRepo.GetByID(ctx, roomID, tenantID); err != nil {
		return nil, err
	}
	if s.drafts == nil {
		return nil, ErrItemDraftUnavailable
	}
	return s.drafts.ListLatestBatch(ctx, roomID)
}

// UpdateItemDraft 编辑单条草稿；只有 draft 状态可改，已同步行不可再改。
func (s *meetingService) UpdateItemDraft(
	ctx context.Context, tenantID uint64, roomID string, draftID string, in types.MeetingItemDraftUpdate,
) (*types.MeetingItemDraft, error) {
	if _, err := s.roomRepo.GetByID(ctx, roomID, tenantID); err != nil {
		return nil, err
	}
	if s.drafts == nil {
		return nil, ErrItemDraftUnavailable
	}
	d, err := s.drafts.GetByID(ctx, draftID, roomID)
	if err != nil {
		return nil, err
	}
	if d.Status != types.MeetingItemDraftStatusDraft {
		return nil, ErrItemDraftNotEditable
	}
	if in.Title != nil {
		title := strings.TrimSpace(*in.Title)
		if title == "" {
			return nil, errors.New("事项标题不能为空")
		}
		d.Title = title
	}
	if in.Description != nil {
		d.Description = *in.Description
	}
	if in.Kind != nil {
		d.Kind = *in.Kind
	}
	if in.Priority != nil {
		d.Priority = *in.Priority
	}
	if in.Owner != nil {
		d.Owner = *in.Owner
	}
	if in.Acceptance != nil {
		d.Acceptance = *in.Acceptance
	}
	if in.ParentSeq != nil {
		// 只允许挂到本批次更早的顶层项（与事项的两级结构一致）
		if *in.ParentSeq >= d.Seq || *in.ParentSeq < 0 {
			return nil, errors.New("父事项序号不合法")
		}
		d.ParentSeq = *in.ParentSeq
	}
	d.UpdatedAt = time.Now()
	if err := s.drafts.Update(ctx, d); err != nil {
		return nil, err
	}
	return d, nil
}

// SyncItemDrafts 把勾选的草稿同步到 SOP 项目，并按模式回填来源事项。
//
// 幂等：已同步的草稿直接跳过并回传 ID；重复请求不会重复建项。
func (s *meetingService) SyncItemDrafts(
	ctx context.Context, tenantID uint64, roomID string, userID string, in types.MeetingItemSyncInput,
) (*types.MeetingItemSyncResult, error) {
	room, err := s.roomRepo.GetByID(ctx, roomID, tenantID)
	if err != nil {
		return nil, err
	}
	mode := strings.TrimSpace(in.Mode)
	if mode == "" {
		mode = types.MeetingItemSyncModeCreate
	}
	switch mode {
	case types.MeetingItemSyncModeCreate, types.MeetingItemSyncModeBackfill, types.MeetingItemSyncModeBoth:
	default:
		return nil, ErrItemSyncInvalidMode
	}
	if s.items == nil || s.drafts == nil {
		return nil, ErrItemDraftUnavailable
	}
	result := &types.MeetingItemSyncResult{
		Items: []*types.SopItem{}, SkippedDraftIDs: []string{},
	}
	if mode == types.MeetingItemSyncModeBackfill || mode == types.MeetingItemSyncModeBoth {
		itemID, err := s.backfillSourceItem(ctx, tenantID, room, userID)
		if err != nil {
			return nil, err
		}
		result.BackfilledItemID = itemID
	}
	if mode == types.MeetingItemSyncModeCreate || mode == types.MeetingItemSyncModeBoth {
		if strings.TrimSpace(in.ProjectID) == "" {
			return nil, ErrItemSyncNoProject
		}
		if err := s.createItemsFromDrafts(ctx, tenantID, room, userID, in, result); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// createItemsFromDrafts 按 seq 顺序建项：顶层先建，子项引用已建父项 ID。
func (s *meetingService) createItemsFromDrafts(
	ctx context.Context, tenantID uint64, room *types.MeetingRoom, userID string,
	in types.MeetingItemSyncInput, result *types.MeetingItemSyncResult,
) error {
	rows, err := s.drafts.ListLatestBatch(ctx, room.ID)
	if err != nil {
		return err
	}
	// 父项校验：挂到来源事项下时要求同项目、且来源事项本身是顶层，避免三级结构。
	parentItemID := strings.TrimSpace(in.ParentItemID)
	if parentItemID != "" {
		parent, err := s.items.Get(ctx, tenantID, parentItemID)
		if err != nil {
			return err
		}
		if parent.ProjectID != in.ProjectID {
			return errors.New("来源事项与目标项目不一致，无法挂为子事项")
		}
		if parent.ParentID != "" {
			return errors.New("来源事项已是子项，不能再挂子事项")
		}
	}
	wanted := map[string]bool{}
	for _, id := range in.DraftIDs {
		wanted[id] = true
	}
	itemIDBySeq := map[int]string{}
	created := 0
	for _, d := range rows {
		if len(wanted) > 0 && !wanted[d.ID] {
			continue
		}
		// 已同步：保留原回链，重复请求不重复建项
		if d.Status == types.MeetingItemDraftStatusSynced && d.ItemID != "" {
			itemIDBySeq[d.Seq] = d.ItemID
			result.SkippedDraftIDs = append(result.SkippedDraftIDs, d.ID)
			continue
		}
		if d.Status != types.MeetingItemDraftStatusDraft {
			continue
		}
		parentID := ""
		if d.ParentSeq > 0 {
			parentID = itemIDBySeq[d.ParentSeq]
		} else if parentItemID != "" {
			// 顶层草稿挂到来源事项下；草稿之间的父子关系仍由 ParentSeq 决定
			parentID = parentItemID
		}
		it, err := s.items.Create(ctx, tenantID, userID, in.ProjectID, sop.CreateItemInput{
			Title:       d.Title,
			Description: draftDescription(d),
			Kind:        d.Kind,
			Priority:    d.Priority,
			Source:      "meeting",
			Owner:       d.Owner,
			ParentID:    parentID,
		})
		if err != nil {
			return err
		}
		// 回链写进领域字段，事项详情能看出这条事项来自哪场会议
		link := map[string]any{"room_id": room.ID, "title": room.Title}
		if _, err := s.items.Update(ctx, tenantID, userID, it.ID, sop.UpdateItemInput{
			DomainData: &map[string]any{"meeting": link},
		}); err != nil {
			return err
		}
		now := time.Now()
		d.Status = types.MeetingItemDraftStatusSynced
		d.ProjectID = in.ProjectID
		d.ItemID = it.ID
		d.SyncedBy = userID
		d.SyncedAt = &now
		if err := s.drafts.Update(ctx, d); err != nil {
			return err
		}
		itemIDBySeq[d.Seq] = it.ID
		result.Items = append(result.Items, it)
		created++
	}
	if created == 0 && len(result.SkippedDraftIDs) == 0 {
		return ErrItemSyncNoDrafts
	}
	return nil
}

// backfillSourceItem 把讨论结论写回来源事项的 outcome/domain_data（不改标题、状态与描述）。
func (s *meetingService) backfillSourceItem(
	ctx context.Context, tenantID uint64, room *types.MeetingRoom, userID string,
) (string, error) {
	if room.SourceKind != types.MeetingSourceKindSopItem || room.SourceID == "" {
		return "", ErrItemBackfillNoSource
	}
	it, err := s.items.Get(ctx, tenantID, room.SourceID)
	if err != nil {
		return "", err
	}
	summary := s.meetingSummary(ctx, room)
	outcome := it.Outcome
	if outcome == nil {
		outcome = map[string]any{}
	}
	outcome["meeting"] = map[string]any{
		"room_id": room.ID, "title": room.Title,
		"summary": summary, "synced_at": time.Now().Format(time.RFC3339),
	}
	domain := it.DomainData
	if domain == nil {
		domain = map[string]any{}
	}
	domain["meeting"] = map[string]any{"room_id": room.ID, "title": room.Title}
	if _, err := s.items.Update(ctx, tenantID, userID, it.ID, sop.UpdateItemInput{
		Outcome: &outcome, DomainData: &domain,
	}); err != nil {
		return "", err
	}
	return it.ID, nil
}

// meetingSummary 回填正文：优先当前方案，其次用最新一批草稿标题兜底。
func (s *meetingService) meetingSummary(ctx context.Context, room *types.MeetingRoom) string {
	if room.CurrentSolutionMessageID != "" && s.messageRepo != nil {
		if msg, err := s.messageRepo.GetByID(ctx, room.CurrentSolutionMessageID); err == nil && strings.TrimSpace(msg.Content) != "" {
			return msg.Content
		}
	}
	if s.drafts == nil {
		return ""
	}
	rows, err := s.drafts.ListLatestBatch(ctx, room.ID)
	if err != nil {
		return ""
	}
	var b strings.Builder
	for _, d := range rows {
		if d.Status == types.MeetingItemDraftStatusDiscarded {
			continue
		}
		b.WriteString("- " + d.Title + "\n")
	}
	return strings.TrimSpace(b.String())
}

// draftDescription 落库时的描述：正文 + 验收标准（两者都空时回退标题）。
func draftDescription(d *types.MeetingItemDraft) string {
	desc := strings.TrimSpace(d.Description)
	acceptance := strings.TrimSpace(d.Acceptance)
	if acceptance != "" {
		if desc != "" {
			desc += "\n\n"
		}
		desc += "验收标准：\n" + acceptance
	}
	if desc == "" {
		desc = d.Title
	}
	return fmt.Sprintf("%s\n\n（来源：会议讨论，会议 ID：%s）", desc, d.MeetingRoomID)
}
