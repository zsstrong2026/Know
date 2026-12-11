package profile

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ChatModel 是刷新流程所需的窄模型面（正式实现为 chat.Chat）。
type ChatModel interface {
	Chat(ctx context.Context, messages []chat.Message, opts *chat.ChatOptions) (*types.ChatResponse, error)
}

// TombstoneRecorder 记录被用户遗忘/拒绝的 facet 指纹，避免被重新推导出来。
type TombstoneRecorder interface {
	// Remember 记录一条被遗忘的 facet（按其证据指纹）。
	Remember(ctx context.Context, tenantID uint64, ownerID, facetKey, fingerprint string) error
	// Forgotten 报告某 facet 的某指纹是否已被遗忘。
	Forgotten(ctx context.Context, tenantID uint64, ownerID, facetKey, fingerprint string) (bool, error)
}

// Deps 是画像服务的依赖集合。
type Deps struct {
	Repo    interfaces.UserProfileRepository
	Sources ProactiveSources
	// Model 是固定模型（测试/单租户用）；ModelFor 优先，按租户解析。
	Model    ChatModel
	ModelFor func(tenantID uint64) ChatModel
	Tomb     TombstoneRecorder
	Clock    func() time.Time

	// 可调参数（0 取默认）。
	MinInterval      time.Duration // 两次刷新最小间隔，默认 30m
	BatchLimit       int           // 单轮认领上限，默认 20
	PendingThreshold float64       // 默认 0.75
	DiscardThreshold float64       // 默认 0.40
}

// Service 是画像的增量刷新与读取服务。
type Service struct {
	deps Deps
	mu   sync.Mutex // 进程内防同一 owner 并发刷新
}

// NewService 构造画像服务。
func NewService(deps Deps) *Service {
	if deps.Clock == nil {
		deps.Clock = time.Now
	}
	if deps.MinInterval <= 0 {
		deps.MinInterval = 30 * time.Minute
	}
	if deps.BatchLimit <= 0 {
		deps.BatchLimit = 20
	}
	if deps.PendingThreshold <= 0 {
		deps.PendingThreshold = types.ProfileConfidenceActive
	}
	if deps.DiscardThreshold <= 0 {
		deps.DiscardThreshold = types.ProfileConfidenceDiscard
	}
	return &Service{deps: deps}
}

// MarkDirty 由来源侧调用：只置标记，实际刷新由调度器统一跑。
func (s *Service) MarkDirty(ctx context.Context, tenantID uint64, ownerID, source string) error {
	if s == nil || s.deps.Repo == nil {
		return nil
	}
	return s.deps.Repo.MarkDirty(ctx, tenantID, ownerID, source)
}

// RunRefresh 是 scheduler Job 的入口：认领 dirty 主体 → 逐主体刷新。
func (s *Service) RunRefresh(ctx context.Context, now time.Time) error {
	if s == nil || s.deps.Repo == nil || s.deps.Sources == nil {
		return nil
	}
	if s.deps.Model == nil && s.deps.ModelFor == nil {
		return nil
	}
	claimed, err := s.deps.Repo.ClaimRefresh(ctx, now, 5*time.Minute, s.deps.BatchLimit)
	if err != nil {
		return err
	}
	for _, st := range claimed {
		if _, err := s.refreshOne(ctx, st, now); err != nil {
			logger.Warnf(ctx, "[profile] refresh failed: tenant=%d owner=%s source=%s err=%v",
				st.TenantID, st.OwnerID, st.Source, err)
			// 失败只清 inflight，保留 dirty 供下轮重试。
			_ = s.deps.Repo.ReleaseRefresh(ctx, []string{st.ID}, nil, "")
			continue
		}
		_ = s.deps.Repo.ReleaseRefresh(ctx, []string{st.ID}, &now, st.LastSourceCursor)
	}
	return nil
}

// refreshOne 刷新单个 (owner, source)。返回是否有 facet 被写入。
func (s *Service) refreshOne(
	ctx context.Context, st *types.ProfileRefreshState, now time.Time,
) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// 聚合同步水位：以 last_source_cursor 记录的「上次成功的证据时间」为准。
	// 记忆不按水位裁剪（见 collectEvidence），因此 limit 要覆盖全部生效记忆；
	// 洞察与行为仍只取水位之后的数据。
	win := EvidenceWindow{Since: now.Add(-24 * time.Hour), Limit: 200}
	if st.LastRefreshAt != nil {
		floor := st.LastRefreshAt.Add(-s.deps.MinInterval)
		if floor.Before(win.Since) {
			win.Since = floor
		}
	}

	// 逐 facet 收集证据并按指纹判定：指纹相同（或已有 live 并且没变）则跳过。
	var plans []planItem
	evByKey := map[string][]types.ProfileEvidence{}
	maxEvidenceAt := time.Time{}
	for _, spec := range types.ProfileFacetCatalog {
		ev, err := collectEvidence(ctx, s.deps.Sources, st.TenantID, st.OwnerID, spec, win)
		if err != nil {
			return false, err
		}
		if len(ev) == 0 {
			continue
		}
		for _, e := range ev {
			if e.At.After(maxEvidenceAt) {
				maxEvidenceAt = e.At
			}
		}
		fp := evidenceFingerprint(ev)
		existing, err := s.liveFacet(ctx, st.TenantID, st.OwnerID, spec)
		if err != nil {
			return false, err
		}
		// 已有同指纹的 live facet：无需重算。
		if existing != nil && existing.EvidenceFingerprint == fp {
			continue
		}
		plans = append(plans, planItem{spec: spec, ev: ev, fp: fp})
		evByKey[spec.Key] = ev
	}

	if len(plans) == 0 {
		// 证据无变化：不调模型。把水位推进到本轮最新证据时间，供下轮参考。
		if !maxEvidenceAt.IsZero() {
			st.LastSourceCursor = maxEvidenceAt.Format(time.RFC3339Nano)
		}
		return false, nil
	}

	// 一次模型调用覆盖本批全部待生成 facet。
	refs := buildRefs(plans)
	msgs := buildExtractMessages(specsOf(plans), evByKey, refs)
	mdl := s.deps.Model
	if s.deps.ModelFor != nil {
		if m := s.deps.ModelFor(st.TenantID); m != nil {
			mdl = m
		}
	}
	if mdl == nil {
		return false, errors.New("profile: no chat model available")
	}
	resp, err := mdl.Chat(ctx, msgs, &chat.ChatOptions{Temperature: 0.1})
	if err != nil || resp == nil {
		return false, errors.New("profile extract model call failed")
	}
	drafts, ok := parseFacetDrafts(resp.Content)
	if !ok {
		logger.Warnf(ctx, "[profile] model output not parseable, keep dirty for retry")
		return false, nil
	}

	if !maxEvidenceAt.IsZero() {
		st.LastSourceCursor = maxEvidenceAt.Format(time.RFC3339Nano)
	}
	// 全局证据池：本批次所有候选证据的并集。模型在一批证据上综合提炼，
	// 跨 facet 引用证据是正常的；只要 id 来自本批输入即合法，仍能防编造。
	allEvidence := make([]types.ProfileEvidence, 0, len(refs))
	seenEv := map[string]struct{}{}
	for _, specEv := range evByKey {
		for _, e := range specEv {
			if _, ok := seenEv[e.ID]; ok {
				continue
			}
			seenEv[e.ID] = struct{}{}
			allEvidence = append(allEvidence, e)
		}
	}

	written := false
	for _, d := range filterDrafts(drafts, specsOf(plans)) {
		spec, ok := types.LookupFacetSpec(d.FacetKey)
		if !ok {
			continue
		}
		ev := evByKey[d.FacetKey]
		ids, valid := validateEvidenceIDs(d.EvidenceIDs, allEvidence)
		if !valid {
			logger.Warnf(ctx, "[profile] draft %s references foreign evidence, dropped", d.FacetKey)
			continue
		}
		fp := evidenceFingerprint(ev)

		// 已遗忘的指纹不再复活。
		if s.deps.Tomb != nil {
			forgotten, _ := s.deps.Tomb.Forgotten(ctx, st.TenantID, st.OwnerID, spec.Key, fp)
			if forgotten {
				continue
			}
		}

		status := s.statusFor(d.Confidence)
		if status == "" {
			continue
		}
		value := d.Value
		if len(value) == 0 {
			value = json.RawMessage(`""`)
		}
		f := &types.ProfileFacet{
			TenantID:            st.TenantID,
			OwnerID:             st.OwnerID,
			Domain:              spec.Domain,
			Key:                 spec.Key,
			Value:               types.JSON(value),
			Confidence:          d.Confidence,
			Status:              status,
			Evidence:            evidenceForFacet(ev, allEvidence, ids),
			EvidenceFingerprint: fp,
			UpdatedFrom:         st.Source,
		}
		if _, err := s.deps.Repo.UpsertFacet(ctx, f); err != nil {
			logger.Warnf(ctx, "[profile] upsert facet %s failed: %v", spec.Key, err)
			continue
		}
		written = true
	}
	return written, nil
}

// liveFacet 返回某 facet 当前的非归档行；无则 (nil, nil)。
func (s *Service) liveFacet(
	ctx context.Context, tenantID uint64, ownerID string, spec types.ProfileFacetSpec,
) (*types.ProfileFacet, error) {
	rows, err := s.deps.Repo.ListFacets(ctx, tenantID, ownerID, spec.Domain, "")
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.Key == spec.Key {
			return r, nil
		}
	}
	return nil, nil
}

func (s *Service) statusFor(confidence float64) string {
	switch {
	case confidence >= s.deps.PendingThreshold:
		return types.ProfileStatusActive
	case confidence >= s.deps.DiscardThreshold:
		return types.ProfileStatusPending
	default:
		return ""
	}
}

func specsOf(plans []planItem) []types.ProfileFacetSpec {
	out := make([]types.ProfileFacetSpec, 0, len(plans))
	for _, p := range plans {
		out = append(out, p.spec)
	}
	return out
}

// ProfileRefMax 是一次提示词里证据摘要的总条数上限。
// 单条 facet 已截到 12 条，但多 facet 去重后的并集仍可能远超上下文预算
// （记忆全量参与后尤其明显），这里再按重要性、时间做一次全局截断。
// 截断只影响模型可见范围，不影响落库证据的 id 校验。
const ProfileRefMax = 80

func buildRefs(plans []planItem) []memoryAndInsight {
	// 先按证据去重，再统一排序截断，最后投影成提示词条目。
	seen := map[string]struct{}{}
	pool := make([]types.ProfileEvidence, 0, ProfileRefMax)
	for _, p := range plans {
		for _, e := range p.ev {
			if _, ok := seen[e.ID]; ok {
				continue
			}
			seen[e.ID] = struct{}{}
			pool = append(pool, e)
		}
	}
	sort.SliceStable(pool, func(i, j int) bool {
		if pool[i].Weight != pool[j].Weight {
			return pool[i].Weight > pool[j].Weight
		}
		return pool[i].At.After(pool[j].At)
	})
	if len(pool) > ProfileRefMax {
		pool = pool[:ProfileRefMax]
	}
	out := make([]memoryAndInsight, 0, len(pool))
	for _, e := range pool {
		out = append(out, memoryAndInsight{
			ID:      e.ID,
			Type:    e.Type,
			Summary: evidenceSummary(e),
		})
	}
	return out
}

func evidenceSummary(e types.ProfileEvidence) string {
	// 刷新时排好的摘要优先：记忆带正文、洞察带标题，比裸主题信息量大得多。
	if e.Summary != "" {
		return e.Summary
	}
	switch e.Type {
	case "memory":
		if e.Topic != "" {
			return e.Topic
		}
		return "记忆"
	case "insight":
		if e.Theme != "" {
			return "洞察·" + e.Theme
		}
		return "洞察报告"
	case "behavior":
		if e.Kind != "" {
			return "行为·" + e.Kind
		}
		return "行为"
	default:
		return e.Type
	}
}
