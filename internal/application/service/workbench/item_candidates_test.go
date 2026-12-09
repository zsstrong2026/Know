package workbench

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// memCandidateRepo 只实现候选池用例需要的仓储方法；其余方法由内嵌接口兜底。
type memCandidateRepo struct {
	interfaces.WorkbenchRepository
	items      map[string]*types.WorkbenchItem
	candidates []*types.WorkbenchItemCandidate
}

func newMemCandidateRepo() *memCandidateRepo {
	return &memCandidateRepo{
		items:      map[string]*types.WorkbenchItem{},
		candidates: []*types.WorkbenchItemCandidate{},
	}
}

func (m *memCandidateRepo) GetItemMeta(
	_ context.Context, tenantID uint64, ownerID, id string,
) (*types.WorkbenchItem, error) {
	item, ok := m.items[id]
	if !ok || item.TenantID != tenantID || item.OwnerID != ownerID {
		return nil, gorm.ErrRecordNotFound
	}
	return item, nil
}

func (m *memCandidateRepo) GetCandidateByFingerprint(
	_ context.Context, tenantID uint64, ownerID, sourceType, sourceID, fingerprint string,
) (*types.WorkbenchItemCandidate, error) {
	for _, row := range m.candidates {
		if row.TenantID == tenantID && row.OwnerID == ownerID &&
			row.SourceType == sourceType && row.SourceID == sourceID &&
			row.Fingerprint == fingerprint {
			return row, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (m *memCandidateRepo) CreateCandidate(
	_ context.Context, candidate *types.WorkbenchItemCandidate,
) error {
	m.candidates = append(m.candidates, candidate)
	return nil
}

func (m *memCandidateRepo) UpdateCandidatePending(
	_ context.Context, candidate *types.WorkbenchItemCandidate,
) error {
	for _, row := range m.candidates {
		if row.ID == candidate.ID && row.Status == types.WorkbenchCandidatePending {
			row.Title = candidate.Title
			row.DueDate = candidate.DueDate
			row.Evidence = candidate.Evidence
			row.SourceVersion = candidate.SourceVersion
			row.UpdatedAt = candidate.UpdatedAt
		}
	}
	return nil
}

func (m *memCandidateRepo) ListCandidates(
	_ context.Context, tenantID uint64, ownerID, status string, limit int,
) ([]*types.WorkbenchItemCandidate, error) {
	out := make([]*types.WorkbenchItemCandidate, 0)
	for _, row := range m.candidates {
		if row.TenantID == tenantID && row.OwnerID == ownerID && row.Status == status {
			out = append(out, row)
		}
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *memCandidateRepo) CountCandidates(
	_ context.Context, tenantID uint64, ownerID, status string,
) (int64, error) {
	var count int64
	for _, row := range m.candidates {
		if row.TenantID == tenantID && row.OwnerID == ownerID && row.Status == status {
			count++
		}
	}
	return count, nil
}

func (m *memCandidateRepo) MarkCandidateConsumed(
	_ context.Context, tenantID uint64, ownerID, id, rowID, title, due string, at time.Time,
) (bool, error) {
	for _, row := range m.candidates {
		if row.ID == id && row.TenantID == tenantID && row.OwnerID == ownerID &&
			row.Status == types.WorkbenchCandidatePending {
			row.Status = types.WorkbenchCandidateConsumed
			row.ConsumedRowID = rowID
			row.Title = title
			row.DueDate = due
			row.ConsumedAt = &at
			return true, nil
		}
	}
	return false, nil
}

func (m *memCandidateRepo) MarkCandidatesDismissed(
	_ context.Context, tenantID uint64, ownerID string, ids []string, at time.Time,
) (int64, error) {
	var updated int64
	targets := toSet(ids)
	for _, row := range m.candidates {
		if targets[row.ID] && row.TenantID == tenantID && row.OwnerID == ownerID &&
			row.Status == types.WorkbenchCandidatePending {
			row.Status = types.WorkbenchCandidateDismissed
			row.DismissedAt = &at
			updated++
		}
	}
	return updated, nil
}

func (m *memCandidateRepo) ReopenCandidates(
	_ context.Context, tenantID uint64, ownerID string, ids []string,
) (int64, error) {
	var updated int64
	targets := toSet(ids)
	for _, row := range m.candidates {
		if targets[row.ID] && row.TenantID == tenantID && row.OwnerID == ownerID &&
			row.Status == types.WorkbenchCandidateConsumed {
			row.Status = types.WorkbenchCandidatePending
			row.ConsumedRowID = ""
			row.ConsumedAt = nil
			updated++
		}
	}
	return updated, nil
}

func (m *memCandidateRepo) DeletePendingBySource(
	_ context.Context, tenantID uint64, ownerID, sourceType, sourceID string,
) (int64, error) {
	kept := make([]*types.WorkbenchItemCandidate, 0, len(m.candidates))
	var removed int64
	for _, row := range m.candidates {
		if row.TenantID == tenantID && row.OwnerID == ownerID &&
			row.SourceType == sourceType && row.SourceID == sourceID &&
			row.Status == types.WorkbenchCandidatePending {
			removed++
			continue
		}
		kept = append(kept, row)
	}
	m.candidates = kept
	return removed, nil
}

func toSet(values []string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, value := range values {
		out[value] = true
	}
	return out
}

// candidateCtx 构造候选池用例需要的调用者上下文。
func candidateCtx(ownerID string) context.Context {
	return types.WithCaller(context.Background(), types.Caller{
		TenantID: 1,
		UserID:   ownerID,
		Role:     types.TenantRoleOwner,
	})
}

func candidateTestService(repo *memCandidateRepo) *Service {
	repo.items["item-1"] = &types.WorkbenchItem{
		ID: "item-1", TenantID: 1, OwnerID: "owner-1", Title: "周会记录",
	}
	return NewService(repo)
}

func TestSaveItemCandidatesDedupesAndSkipsDismissed(t *testing.T) {
	repo := newMemCandidateRepo()
	s := candidateTestService(repo)
	ctx := candidateCtx("owner-1")

	// 同批重复 + 空标题：只保留一条，其余跳过。
	result, err := s.SaveItemCandidates(ctx, &types.WorkbenchItemCandidateSaveRequest{
		SourceType:  types.WorkbenchCandidateSourceItem,
		SourceID:    "item-1",
		SourceTitle: "周会记录",
		Items: []types.WorkbenchItemCandidateInput{
			{Title: "整理会议纪要", Due: "2026-12-10"},
			{Title: "整理会议纪要。", Due: "2026-12-10"},
			{Title: ""},
		},
	})
	require.NoError(t, err)
	require.Equal(t, 1, result.Inserted)
	require.Equal(t, 2, result.Skipped)
	require.EqualValues(t, 1, result.PendingCount)

	// 再次归档内容未变：更新而不是新增。
	result, err = s.SaveItemCandidates(ctx, &types.WorkbenchItemCandidateSaveRequest{
		SourceType: types.WorkbenchCandidateSourceItem,
		SourceID:   "item-1",
		Items: []types.WorkbenchItemCandidateInput{
			{Title: "整理会议纪要", Due: "2026-12-10", Evidence: "会后整理"},
		},
	})
	require.NoError(t, err)
	require.Equal(t, 1, result.Updated)
	require.EqualValues(t, 1, result.PendingCount)
	require.Equal(t, "会后整理", repo.candidates[0].Evidence)

	// 忽略后重新归档：不再生成，也不重新打开。
	candidateID := repo.candidates[0].ID
	_, err = s.DismissItemCandidates(ctx, []string{candidateID})
	require.NoError(t, err)
	result, err = s.SaveItemCandidates(ctx, &types.WorkbenchItemCandidateSaveRequest{
		SourceType: types.WorkbenchCandidateSourceItem,
		SourceID:   "item-1",
		Items: []types.WorkbenchItemCandidateInput{
			{Title: "整理会议纪要", Due: "2026-12-10"},
		},
	})
	require.NoError(t, err)
	require.Equal(t, 1, result.Skipped)
	require.EqualValues(t, 0, result.PendingCount)
	require.Equal(t, types.WorkbenchCandidateDismissed, repo.candidates[0].Status)
}

func TestSaveItemCandidatesRejectsForeignItem(t *testing.T) {
	repo := newMemCandidateRepo()
	s := candidateTestService(repo)
	ctx := candidateCtx("owner-2")

	_, err := s.SaveItemCandidates(ctx, &types.WorkbenchItemCandidateSaveRequest{
		SourceType: types.WorkbenchCandidateSourceItem,
		SourceID:   "item-1",
		Items:      []types.WorkbenchItemCandidateInput{{Title: "越权"}},
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "not found")
	require.Empty(t, repo.candidates)
}

func TestConsumeDismissReopenCandidates(t *testing.T) {
	repo := newMemCandidateRepo()
	s := candidateTestService(repo)
	ctx := candidateCtx("owner-1")

	_, err := s.SaveItemCandidates(ctx, &types.WorkbenchItemCandidateSaveRequest{
		SourceType: types.WorkbenchCandidateSourceItem,
		SourceID:   "item-1",
		Items:      []types.WorkbenchItemCandidateInput{{Title: "写周报", Due: "2026-12-12"}},
	})
	require.NoError(t, err)
	candidateID := repo.candidates[0].ID

	consumed, err := s.ConsumeItemCandidates(ctx, []types.WorkbenchItemCandidateConsumeItem{
		{ID: candidateID, RowID: "row-1", Title: "写周报（本周）", Due: "2026-12-12"},
	})
	require.NoError(t, err)
	require.Equal(t, 1, consumed)
	require.Equal(t, types.WorkbenchCandidateConsumed, repo.candidates[0].Status)
	require.Equal(t, "row-1", repo.candidates[0].ConsumedRowID)
	require.Equal(t, "写周报（本周）", repo.candidates[0].Title)

	// 重复 consume 不再计数。
	consumed, err = s.ConsumeItemCandidates(ctx, []types.WorkbenchItemCandidateConsumeItem{
		{ID: candidateID, RowID: "row-1"},
	})
	require.NoError(t, err)
	require.Equal(t, 0, consumed)

	reopened, err := s.ReopenItemCandidates(ctx, []string{candidateID})
	require.NoError(t, err)
	require.EqualValues(t, 1, reopened)
	require.Equal(t, types.WorkbenchCandidatePending, repo.candidates[0].Status)
	require.Empty(t, repo.candidates[0].ConsumedRowID)

	count, err := s.CountItemCandidates(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1, count)

	dismissed, err := s.DismissItemCandidates(ctx, []string{candidateID})
	require.NoError(t, err)
	require.EqualValues(t, 1, dismissed)
	count, err = s.CountItemCandidates(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 0, count)
}
