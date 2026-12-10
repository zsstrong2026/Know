package profile

import (
	"context"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

// scopeFromCtx 从 ctx 取 (tenant, owner)，与工作台个人资源同口径。
func scopeFromCtx(ctx context.Context) (uint64, string, error) {
	caller := types.CallerFromContext(ctx)
	if caller.TenantID == 0 || caller.UserID == "" {
		return 0, "", apperrors.NewUnauthorizedError("workspace and user context are required")
	}
	if types.IsSyntheticUserID(caller.UserID) {
		return 0, "", apperrors.NewUnauthorizedError("profile requires a real user")
	}
	return caller.TenantID, caller.UserID, nil
}

// ViewResult 是 GET /profile 的响应体（按域分组）。
type ViewResult struct {
	UpdatedAt    *time.Time     `json:"updated_at"`
	Domains      []DomainFacets `json:"domains"`
	PendingCount int            `json:"pending_count"`
}

// View 返回调用者本人的完整画像。
func (s *Service) View(ctx context.Context) (*ViewResult, error) {
	tenantID, ownerID, err := scopeFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	lk, err := s.Lookup(ctx, tenantID, ownerID, "", "")
	if err != nil {
		return nil, err
	}
	res := &ViewResult{Domains: lk.Domains}
	for _, d := range lk.Domains {
		for _, it := range d.Items {
			if it.Unconfirmed {
				res.PendingCount++
			}
		}
	}
	if st, _ := s.deps.Repo.GetRefreshState(ctx, tenantID, ownerID, types.ProfileOriginMemory); st != nil {
		res.UpdatedAt = st.LastRefreshAt
	}
	return res, nil
}

// Summary 返回概览摘要卡用的每域 Top 3。
func (s *Service) Summary(ctx context.Context) (*ViewResult, error) {
	tenantID, ownerID, err := scopeFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	lk, err := s.Lookup(ctx, tenantID, ownerID, "", "")
	if err != nil {
		return nil, err
	}
	res := &ViewResult{}
	for _, d := range lk.Domains {
		items := d.Items
		if len(items) > 3 {
			items = items[:3]
		}
		res.Domains = append(res.Domains, DomainFacets{Domain: d.Domain, Items: items})
	}
	return res, nil
}

// EditValue 用户手改一条 facet。
func (s *Service) EditValue(ctx context.Context, id, valueJSON string) error {
	tenantID, ownerID, err := scopeFromCtx(ctx)
	if err != nil {
		return err
	}
	if _, err := s.ownedFacet(ctx, tenantID, ownerID, id); err != nil {
		return err
	}
	return s.deps.Repo.UpdateFacetValue(ctx, tenantID, ownerID, id, valueJSON)
}

// Confirm 确认一条 pending facet。
func (s *Service) Confirm(ctx context.Context, id string) error {
	tenantID, ownerID, err := scopeFromCtx(ctx)
	if err != nil {
		return err
	}
	f, err := s.ownedFacet(ctx, tenantID, ownerID, id)
	if err != nil {
		return err
	}
	if f.Status != types.ProfileStatusPending {
		return nil
	}
	return s.setStatus(ctx, tenantID, ownerID, id, types.ProfileStatusActive)
}

// Reject 拒绝一条 pending facet：归档 + 记录遗忘指纹（不复活）。
func (s *Service) Reject(ctx context.Context, id string) error {
	tenantID, ownerID, err := scopeFromCtx(ctx)
	if err != nil {
		return err
	}
	f, err := s.ownedFacet(ctx, tenantID, ownerID, id)
	if err != nil {
		return err
	}
	return s.forget(ctx, tenantID, ownerID, f)
}

// Forget 遗忘一条 active facet。
func (s *Service) Forget(ctx context.Context, id string) error {
	tenantID, ownerID, err := scopeFromCtx(ctx)
	if err != nil {
		return err
	}
	f, err := s.ownedFacet(ctx, tenantID, ownerID, id)
	if err != nil {
		return err
	}
	return s.forget(ctx, tenantID, ownerID, f)
}

// Refresh 手动触发一次刷新：置三源 dirty，异步 Job 会处理。
func (s *Service) Refresh(ctx context.Context) error {
	tenantID, ownerID, err := scopeFromCtx(ctx)
	if err != nil {
		return err
	}
	for _, src := range []string{types.ProfileOriginMemory, types.ProfileOriginInsight, types.ProfileOriginBehavior} {
		_ = s.deps.Repo.MarkDirty(ctx, tenantID, ownerID, src)
	}
	return nil
}

// ---- 内部辅助 ----

func (s *Service) ownedFacet(ctx context.Context, tenantID uint64, ownerID, id string) (*types.ProfileFacet, error) {
	f, err := s.deps.Repo.GetFacet(ctx, tenantID, ownerID, id)
	if err != nil {
		return nil, err
	}
	if f == nil {
		return nil, apperrors.NewNotFoundError("profile facet not found")
	}
	return f, nil
}

func (s *Service) setStatus(ctx context.Context, tenantID uint64, ownerID, id, status string) error {
	return s.deps.Repo.SetFacetStatus(ctx, tenantID, ownerID, id, status)
}

func (s *Service) forget(ctx context.Context, tenantID uint64, ownerID string, f *types.ProfileFacet) error {
	now := s.deps.Clock()
	if s.deps.Tomb != nil {
		_ = s.deps.Tomb.Remember(ctx, tenantID, ownerID, f.Key, f.EvidenceFingerprint)
	}
	return s.deps.Repo.ArchiveFacet(ctx, tenantID, ownerID, f.ID, now)
}
