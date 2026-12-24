package profile

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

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

// EditValue 用户手改一条 facet；name 仅自定义条目使用（名称），AI 条目传空。
func (s *Service) EditValue(ctx context.Context, id, name, valueJSON string) error {
	tenantID, ownerID, err := scopeFromCtx(ctx)
	if err != nil {
		return err
	}
	f, err := s.ownedFacet(ctx, tenantID, ownerID, id)
	if err != nil {
		return err
	}
	if types.IsCustomFacetKey(f.Key) {
		label, text, err := normalizeCustom(name, decodeJSONText(valueJSON))
		if err != nil {
			return err
		}
		raw, err := json.Marshal(text)
		if err != nil {
			return err
		}
		return s.deps.Repo.UpdateFacetValue(ctx, tenantID, ownerID, id, label, string(raw))
	}
	return s.deps.Repo.UpdateFacetValue(ctx, tenantID, ownerID, id, "", valueJSON)
}

// CreateFacet 新增一条自定义画像（人/事/物），直接生效、不参与 AI 刷新覆盖。
func (s *Service) CreateFacet(ctx context.Context, domain, name, value string) (*FacetView, error) {
	tenantID, ownerID, err := scopeFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	if !types.ProfileDomainValid(domain) {
		return nil, apperrors.NewValidationError("domain is invalid")
	}
	label, text, err := normalizeCustom(name, value)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(text)
	if err != nil {
		return nil, err
	}
	now := s.deps.Clock()
	f := &types.ProfileFacet{
		ID: uuid.NewString(), TenantID: tenantID, OwnerID: ownerID, Domain: domain,
		Key:   types.ProfileCustomKeyPrefix + uuid.NewString(),
		Label: label, Value: types.JSON(raw),
		Confidence: 1, Status: types.ProfileStatusActive,
		Evidence: []types.ProfileEvidence{}, UpdatedFrom: types.ProfileOriginManual,
		ValidFrom: now, CreatedAt: now, UpdatedAt: now,
	}
	if _, err := s.deps.Repo.UpsertFacet(ctx, f); err != nil {
		return nil, err
	}
	return &FacetView{
		ID: f.ID, Key: f.Key, Name: label, Value: f.Value, Custom: true,
		Confidence: f.Confidence, Status: f.Status,
		Evidence: []types.ProfileEvidence{}, UpdatedFrom: f.UpdatedFrom,
	}, nil
}

// normalizeCustom 校验自定义条目的名称与内容：去首尾空白，按字符数计长度。
func normalizeCustom(name, value string) (string, string, error) {
	name, value = strings.TrimSpace(name), strings.TrimSpace(value)
	if name == "" {
		return "", "", apperrors.NewValidationError("name is required")
	}
	if utf8.RuneCountInString(name) > types.ProfileCustomNameMaxRunes {
		return "", "", apperrors.NewValidationError(
			fmt.Sprintf("name exceeds %d characters", types.ProfileCustomNameMaxRunes))
	}
	if value == "" {
		return "", "", apperrors.NewValidationError("value is required")
	}
	if utf8.RuneCountInString(value) > types.ProfileCustomValueMaxRunes {
		return "", "", apperrors.NewValidationError(
			fmt.Sprintf("value exceeds %d characters", types.ProfileCustomValueMaxRunes))
	}
	return name, value, nil
}

// decodeJSONText 把前端传来的 JSON 字符串还原成文本；非 JSON 时按原文处理。
func decodeJSONText(valueJSON string) string {
	var s string
	if err := json.Unmarshal([]byte(valueJSON), &s); err == nil {
		return s
	}
	return valueJSON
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
	return s.deps.Repo.ConfirmFacet(ctx, tenantID, ownerID, id)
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

// EvidenceSource 读取一条证据指向的原文（只读，owner 取自登录身份）。
// 返回值可能为 nil（来源已删除/归档），由前端提示「原文不可用」。
func (s *Service) EvidenceSource(ctx context.Context, typ, id string) (*EvidenceSource, error) {
	tenantID, ownerID, err := scopeFromCtx(ctx)
	if err != nil {
		return nil, err
	}
	if typ == "" || id == "" {
		return nil, apperrors.NewValidationError("type and id are required")
	}
	if s.deps.Sources == nil {
		return nil, nil
	}
	return s.deps.Sources.SourceText(ctx, tenantID, ownerID, typ, id)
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

func (s *Service) forget(ctx context.Context, tenantID uint64, ownerID string, f *types.ProfileFacet) error {
	now := s.deps.Clock()
	if s.deps.Tomb != nil {
		_ = s.deps.Tomb.Remember(ctx, tenantID, ownerID, f.Key, f.EvidenceFingerprint)
	}
	return s.deps.Repo.ArchiveFacet(ctx, tenantID, ownerID, f.ID, now)
}
