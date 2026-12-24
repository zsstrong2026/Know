package profile

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ---- 测试替身 ----

type fakeRepo struct {
	facets []*types.ProfileFacet
	states map[string]*types.ProfileRefreshState
	dirty  bool
}

func newFakeRepo() *fakeRepo { return &fakeRepo{states: map[string]*types.ProfileRefreshState{}} }

func (r *fakeRepo) ListFacets(_ context.Context, tenantID uint64, ownerID, domain, status string) ([]*types.ProfileFacet, error) {
	var out []*types.ProfileFacet
	for _, f := range r.facets {
		if f.TenantID != tenantID || f.OwnerID != ownerID {
			continue
		}
		if domain != "" && f.Domain != domain {
			continue
		}
		if status == "" && f.Status == types.ProfileStatusArchived {
			continue
		}
		if status != "" && f.Status != status {
			continue
		}
		out = append(out, f)
	}
	return out, nil
}

func (r *fakeRepo) GetFacet(_ context.Context, _ uint64, _ string, id string) (*types.ProfileFacet, error) {
	for _, f := range r.facets {
		if f.ID == id {
			return f, nil
		}
	}
	return nil, nil
}

func (r *fakeRepo) UpsertFacet(_ context.Context, f *types.ProfileFacet) (*types.ProfileFacet, error) {
	// 与仓储一致：手改/已确认或置信度未提升时只合并证据，保留原值与状态。
	for _, old := range r.facets {
		if old.TenantID == f.TenantID && old.OwnerID == f.OwnerID && old.Domain == f.Domain &&
			old.Key == f.Key && old.Status != types.ProfileStatusArchived {
			if old.UpdatedFrom == types.ProfileOriginManual || f.Confidence <= old.Confidence {
				old.Evidence = f.Evidence
				old.EvidenceFingerprint = f.EvidenceFingerprint
				*f = *old
				return old, nil
			}
			old.Status = types.ProfileStatusArchived
			now := time.Now()
			old.InvalidAt = &now
		}
	}
	if f.ID == "" {
		f.ID = "facet-" + f.Key
	}
	cp := *f
	r.facets = append(r.facets, &cp)
	return &cp, nil
}

func (r *fakeRepo) UpdateFacetValue(_ context.Context, _ uint64, _ string, id, label, v string) error {
	for _, f := range r.facets {
		if f.ID == id {
			f.Value = types.JSON(v)
			f.UpdatedFrom = types.ProfileOriginManual
			f.Status = types.ProfileStatusActive
			return nil
		}
	}
	return errors.New("not found")
}

func (r *fakeRepo) ArchiveFacet(_ context.Context, _ uint64, _ string, id string, at time.Time) error {
	for _, f := range r.facets {
		if f.ID == id {
			f.Status = types.ProfileStatusArchived
			f.InvalidAt = &at
		}
	}
	return nil
}

func (r *fakeRepo) GetRefreshState(_ context.Context, _ uint64, _ string, source string) (*types.ProfileRefreshState, error) {
	return r.states[source], nil
}

func (r *fakeRepo) EnsureRefreshState(_ context.Context, t uint64, o, source string) (*types.ProfileRefreshState, error) {
	if s, ok := r.states[source]; ok {
		return s, nil
	}
	s := &types.ProfileRefreshState{ID: source, TenantID: t, OwnerID: o, Source: source, Dirty: r.dirty}
	r.states[source] = s
	return s, nil
}

func (r *fakeRepo) MarkDirty(_ context.Context, _ uint64, _ string, source string) error {
	r.dirty = true
	s, _ := r.EnsureRefreshState(context.Background(), 1, "u1", source)
	s.Dirty = true
	return nil
}

func (r *fakeRepo) ClaimRefresh(_ context.Context, now time.Time, _ time.Duration, _ int) ([]*types.ProfileRefreshState, error) {
	var out []*types.ProfileRefreshState
	for _, s := range r.states {
		if s.Dirty && s.InflightAt == nil {
			s.InflightAt = &now
			out = append(out, s)
		}
	}
	return out, nil
}

func (r *fakeRepo) ReleaseRefresh(_ context.Context, ids []string, refreshAt *time.Time, cursor string) error {
	for _, id := range ids {
		if s, ok := r.states[id]; ok {
			s.InflightAt = nil
			if refreshAt != nil {
				s.Dirty = false
				s.LastRefreshAt = refreshAt
				s.LastSourceCursor = cursor
			}
		}
	}
	return nil
}

type fakeSources struct{ mem []MemoryRef }

func (f fakeSources) MemoryItemsSince(context.Context, uint64, string, time.Time, int) ([]MemoryRef, error) {
	return f.mem, nil
}
func (f fakeSources) InsightReportsSince(context.Context, uint64, string, time.Time, int) ([]InsightRef, error) {
	return nil, nil
}
func (f fakeSources) BehaviorEventsSince(context.Context, uint64, string, time.Time, int) ([]types.ProfileEvidence, error) {
	return nil, nil
}
func (f fakeSources) SourceText(context.Context, uint64, string, string, string) (*EvidenceSource, error) {
	return nil, nil
}

type fakeModel struct {
	calls   int
	content string
	msgs    []chat.Message // 保留最后一次调用的提示词，便于断言证据摘要
}

func (m *fakeModel) Chat(_ context.Context, msgs []chat.Message, _ *chat.ChatOptions) (*types.ChatResponse, error) {
	m.calls++
	m.msgs = msgs
	return &types.ChatResponse{Content: m.content}, nil
}

// ---- 用例 ----

// 核心成本断言：已存在且证据指纹未变的 facet，不会被重新写入（不重复生成）。
// 模型是否调用取决于「是否存在任何需重算的 facet」，本用例只断言不重复写。
func TestRefreshDoesNotRewriteUnchangedFacet(t *testing.T) {
	repo := newFakeRepo()
	// 指纹现在包含证据时间，因此两次构造必须用同一个时间点。
	at := time.Unix(1765000000, 0)
	ev := []types.ProfileEvidence{{Type: "memory", ID: "m1", Topic: "作息", At: at}}
	fp := evidenceFingerprint(ev)
	repo.facets = append(repo.facets, &types.ProfileFacet{
		ID: "f1", TenantID: 1, OwnerID: "u1", Domain: types.ProfileDomainPerson,
		Key: "habit.schedule", Status: types.ProfileStatusActive,
		EvidenceFingerprint: fp, UpdatedFrom: types.ProfileOriginMemory,
	})
	// 模型这次只回 habit.schedule，且指纹未变；若被重算则是浪费。
	m := &fakeModel{content: `[{"facet_key":"habit.schedule","value":"上午","confidence":0.8,"evidence_ids":["m1"]}]`}
	s := NewService(Deps{
		Repo: repo,
		Sources: fakeSources{mem: []MemoryRef{
			{ID: "m1", Kind: types.MemoryKindTask, Topic: "作息", UpdatedAt: at},
		}},
		Model: m,
	})
	before := len(repo.facets)
	_, err := s.refreshOne(context.Background(),
		&types.ProfileRefreshState{TenantID: 1, OwnerID: "u1", Source: types.ProfileOriginMemory, Dirty: true},
		time.Now())
	if err != nil {
		t.Fatal(err)
	}
	// habit.schedule 的指纹与 live 相同 → 不产生新的 habit.schedule 行。
	var scheduleRows int
	for _, f := range repo.facets {
		if f.Key == "habit.schedule" {
			scheduleRows++
		}
	}
	if scheduleRows != 1 {
		t.Fatalf("unchanged facet must not be rewritten; got %d schedule rows (before %d, after %d)",
			scheduleRows, before, len(repo.facets))
	}
}

// 纯成本用例：没有任何证据时，绝不调模型。
func TestRefreshNoEvidenceSkipsModel(t *testing.T) {
	repo := newFakeRepo()
	m := &fakeModel{content: `[]`}
	s := NewService(Deps{Repo: repo, Sources: fakeSources{}, Model: m})
	changed, err := s.refreshOne(context.Background(),
		&types.ProfileRefreshState{TenantID: 1, OwnerID: "u1", Source: types.ProfileOriginMemory, Dirty: true},
		time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if changed || m.calls != 0 {
		t.Fatalf("no evidence → no model call; calls=%d changed=%v", m.calls, changed)
	}
}

func TestRefreshWritesFacetFromModel(t *testing.T) {
	repo := newFakeRepo()
	memAt := time.Now()
	m := &fakeModel{content: `[{"facet_key":"habit.schedule","value":"上午","confidence":0.8,"evidence_ids":["m1"]}]`}
	s := NewService(Deps{
		Repo:    repo,
		Sources: fakeSources{mem: []MemoryRef{{ID: "m1", Kind: types.MemoryKindTask, Topic: "作息", UpdatedAt: memAt}}},
		Model:   m,
	})
	changed, err := s.refreshOne(context.Background(),
		&types.ProfileRefreshState{TenantID: 1, OwnerID: "u1", Source: types.ProfileOriginMemory, Dirty: true},
		time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("expected a facet write")
	}
	if len(repo.facets) != 1 || repo.facets[0].Key != "habit.schedule" || repo.facets[0].Status != types.ProfileStatusActive {
		t.Fatalf("unexpected facets: %+v", repo.facets)
	}
	if m.calls != 1 {
		t.Fatalf("model must be called exactly once, got %d", m.calls)
	}
}

func TestRefreshDropsForeignEvidence(t *testing.T) {
	repo := newFakeRepo()
	m := &fakeModel{content: `[{"facet_key":"habit.schedule","value":"上午","confidence":0.9,"evidence_ids":["ghost"]}]`}
	s := NewService(Deps{
		Repo:    repo,
		Sources: fakeSources{mem: []MemoryRef{{ID: "m1", Kind: types.MemoryKindTask, Topic: "作息", UpdatedAt: time.Now()}}},
		Model:   m,
	})
	if _, err := s.refreshOne(context.Background(),
		&types.ProfileRefreshState{TenantID: 1, OwnerID: "u1", Source: types.ProfileOriginMemory, Dirty: true},
		time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(repo.facets) != 0 {
		t.Fatalf("draft referencing foreign evidence must be dropped: %+v", repo.facets)
	}
}

func TestRefreshDropsCatalogForeignKey(t *testing.T) {
	repo := newFakeRepo()
	m := &fakeModel{content: `[{"facet_key":"trait.iq","value":"高","confidence":0.9,"evidence_ids":["m1"]}]`}
	s := NewService(Deps{
		Repo:    repo,
		Sources: fakeSources{mem: []MemoryRef{{ID: "m1", Kind: types.MemoryKindTask, Topic: "作息", UpdatedAt: time.Now()}}},
		Model:   m,
	})
	if _, err := s.refreshOne(context.Background(),
		&types.ProfileRefreshState{TenantID: 1, OwnerID: "u1", Source: types.ProfileOriginMemory, Dirty: true},
		time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(repo.facets) != 0 {
		t.Fatalf("catalog-foreign key must be dropped: %+v", repo.facets)
	}
}

func TestRefreshKeepsManualValue(t *testing.T) {
	repo := newFakeRepo()
	repo.facets = append(repo.facets, &types.ProfileFacet{
		ID: "manual", TenantID: 1, OwnerID: "u1", Domain: types.ProfileDomainPerson,
		Key: "trait.communication", Value: types.JSON(`"我喜欢展开"`),
		Status: types.ProfileStatusActive, UpdatedFrom: types.ProfileOriginManual,
		EvidenceFingerprint: "old",
	})
	m := &fakeModel{content: `[{"facet_key":"trait.communication","value":"结论先行","confidence":0.9,"evidence_ids":["m1"]}]`}
	s := NewService(Deps{
		Repo:    repo,
		Sources: fakeSources{mem: []MemoryRef{{ID: "m1", Kind: types.MemoryKindPreference, Topic: "风格", UpdatedAt: time.Now()}}},
		Model:   m,
	})
	if _, err := s.refreshOne(context.Background(),
		&types.ProfileRefreshState{TenantID: 1, OwnerID: "u1", Source: types.ProfileOriginMemory, Dirty: true},
		time.Now()); err != nil {
		t.Fatal(err)
	}
	// 最新一条 live facet 的值必须是手改值。
	var live *types.ProfileFacet
	for _, f := range repo.facets {
		if f.Key == "trait.communication" && f.Status != types.ProfileStatusArchived {
			live = f
		}
	}
	if live == nil || string(live.Value) != `"我喜欢展开"` {
		t.Fatalf("manual value must be preserved, got %+v", live)
	}
}

// 回归用例：已沉淀的 active 不得被低置信草稿降级覆盖。
func TestRefreshKeepsActiveFacetOnLowerConfidence(t *testing.T) {
	repo := newFakeRepo()
	repo.facets = append(repo.facets, &types.ProfileFacet{
		ID: "active", TenantID: 1, OwnerID: "u1", Domain: types.ProfileDomainPerson,
		Key: "trait.communication", Value: types.JSON(`"结论先行"`), Confidence: 0.8,
		Status: types.ProfileStatusActive, UpdatedFrom: types.ProfileOriginMemory,
		EvidenceFingerprint: "old",
	})
	// 这轮模型给出的草稿置信度只有 0.45。
	m := &fakeModel{content: `[{"facet_key":"trait.communication","value":"喜欢展开","confidence":0.45,"evidence_ids":["m1"]}]`}
	s := NewService(Deps{
		Repo:    repo,
		Sources: fakeSources{mem: []MemoryRef{{ID: "m1", Kind: types.MemoryKindPreference, Topic: "风格", UpdatedAt: time.Now()}}},
		Model:   m,
	})
	if _, err := s.refreshOne(context.Background(),
		&types.ProfileRefreshState{TenantID: 1, OwnerID: "u1", Source: types.ProfileOriginMemory, Dirty: true},
		time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(repo.facets) != 1 {
		t.Fatalf("lower-confidence draft must merge in place, got %d rows", len(repo.facets))
	}
	live := repo.facets[0]
	if live.Status != types.ProfileStatusActive || live.Confidence != 0.8 || string(live.Value) != `"结论先行"` {
		t.Fatalf("active facet must not be demoted, got status=%s confidence=%v value=%s",
			live.Status, live.Confidence, live.Value)
	}
}

func TestParserRejectsAndAccepts(t *testing.T) {
	if _, ok := parseFacetDrafts("nope"); ok {
		t.Fatal("garbage must be rejected")
	}
	d, ok := parseFacetDrafts("```json\n[]\n```")
	if !ok || d == nil {
		t.Fatal("empty array must parse")
	}
	_ = json.Valid
	_ = strings.TrimSpace
}

func (r *fakeRepo) ConfirmFacet(_ context.Context, _ uint64, _ string, id string) error {
	for _, f := range r.facets {
		if f.ID == id {
			f.Status = types.ProfileStatusActive
			f.UpdatedFrom = types.ProfileOriginManual
			return nil
		}
	}
	return nil
}

// 记忆正文必须进入提示词：只给主题时模型没有可提炼的素材，置信度会永远卡在低区间。
func TestRefreshSendsMemoryContentToModel(t *testing.T) {
	repo := newFakeRepo()
	m := &fakeModel{content: `[]`}
	at := time.Unix(1765000000, 0)
	s := NewService(Deps{
		Repo: repo,
		Sources: fakeSources{mem: []MemoryRef{{
			ID: "m1", Kind: types.MemoryKindPreference, Topic: "汇报偏好",
			Content:   "汇报时先给结论，再展开关键数据，最后补充风险。",
			UpdatedAt: at,
		}}},
		Model: m,
	})
	if _, err := s.refreshOne(context.Background(),
		&types.ProfileRefreshState{TenantID: 1, OwnerID: "u1", Source: types.ProfileOriginMemory, Dirty: true}, at); err != nil {
		t.Fatal(err)
	}
	if m.calls != 1 {
		t.Fatalf("model should be called once, got %d", m.calls)
	}
	var user string
	for _, msg := range m.msgs {
		if msg.Role == "user" {
			user = msg.Content
		}
	}
	if !strings.Contains(user, "先给结论") {
		t.Fatalf("memory content must reach the prompt, got:\n%s", user)
	}
}

// 24h 水位之外的生效记忆也必须参与：否则长期未变的记忆永远沉淀不进画像。
func TestCollectEvidenceKeepsMemoryOutsideWindow(t *testing.T) {
	old := time.Unix(1700000000, 0) // 远早于水位
	src := fakeSources{mem: []MemoryRef{{
		ID: "m1", Kind: types.MemoryKindPreference, Topic: "风格",
		Content: "喜欢简洁", UpdatedAt: old,
	}}}
	spec := types.ProfileFacetSpec{Key: "trait.communication", Domain: types.ProfileDomainPerson}
	ev, err := collectEvidence(context.Background(), src, 1, "u1", spec,
		EvidenceWindow{Since: time.Now(), Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	if len(ev) != 1 || ev[0].ID != "m1" {
		t.Fatalf("old memory should still be collected, got %+v", ev)
	}
	if !strings.Contains(ev[0].Summary, "喜欢简洁") {
		t.Fatalf("summary must carry memory content, got %q", ev[0].Summary)
	}
}

// fakeInsightRepo 只实现洞察来源用到的两个方法，其余方法由内嵌接口兜底。
type fakeInsightRepo struct {
	interfaces.InsightRepository
	themes  []*types.InsightTheme
	reports map[string]*types.InsightReport
}

func (r *fakeInsightRepo) ListThemes(context.Context, uint64, string) ([]*types.InsightTheme, error) {
	return r.themes, nil
}

func (r *fakeInsightRepo) LatestReportByTheme(_ context.Context, _ uint64, _, themeID string) (*types.InsightReport, error) {
	return r.reports[themeID], nil
}

// 洞察报告结论必须随证据进入画像：只给标题时模型没有可提炼的素材。
func TestInsightEvidenceCarriesReportConclusion(t *testing.T) {
	at := time.Now()
	repo := &fakeInsightRepo{
		themes: []*types.InsightTheme{{ID: "th1", Name: "思维模式"}},
		reports: map[string]*types.InsightReport{
			"th1": {
				ID: "rep1", Title: "思维模式 · 洞察报告", CreatedAt: at,
				ContentJSON: types.JSON(`{"conclusion":"先定调再验证，决策偏快"}`),
			},
		},
	}
	src := NewRepoSources(SourcesDeps{Insights: repo})
	refs, err := src.InsightReportsSince(context.Background(), 1, "u1", at.Add(-time.Hour), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].Summary != "先定调再验证，决策偏快" {
		t.Fatalf("insight ref must carry conclusion, got %+v", refs)
	}

	spec := types.ProfileFacetSpec{Key: "trait.decision", Domain: types.ProfileDomainPerson}
	ev, err := collectEvidence(context.Background(), src, 1, "u1", spec,
		EvidenceWindow{Since: at.Add(-time.Hour), Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	if len(ev) != 1 || !strings.Contains(ev[0].Summary, "先定调再验证") {
		t.Fatalf("insight evidence summary must include conclusion, got %+v", ev)
	}
}

// 记忆内容更新（时间变化）必须改变指纹，否则全量参与后画像会永久凝固。
func TestFingerprintChangesWhenMemoryUpdated(t *testing.T) {
	base := types.ProfileEvidence{Type: "memory", ID: "m1", At: time.Unix(1700000000, 0)}
	updated := base
	updated.At = time.Unix(1700003600, 0)
	if evidenceFingerprint([]types.ProfileEvidence{base}) == evidenceFingerprint([]types.ProfileEvidence{updated}) {
		t.Fatal("fingerprint must change when evidence time changes")
	}
}
