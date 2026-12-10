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
)

// ---- 测试替身 ----

type fakeRepo struct {
	facets  []*types.ProfileFacet
	states  map[string]*types.ProfileRefreshState
	dirty   bool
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
	// 归档同 key 的旧 live 行。
	for _, old := range r.facets {
		if old.TenantID == f.TenantID && old.OwnerID == f.OwnerID && old.Domain == f.Domain &&
			old.Key == f.Key && old.Status != types.ProfileStatusArchived {
			if old.UpdatedFrom == types.ProfileOriginManual {
				f.Value = old.Value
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

func (r *fakeRepo) UpdateFacetValue(_ context.Context, _ uint64, _ string, id, v string) error {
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

type fakeModel struct {
	calls   int
	content string
}

func (m *fakeModel) Chat(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
	m.calls++
	return &types.ChatResponse{Content: m.content}, nil
}

// ---- 用例 ----

// 核心成本断言：已存在且证据指纹未变的 facet，不会被重新写入（不重复生成）。
// 模型是否调用取决于「是否存在任何需重算的 facet」，本用例只断言不重复写。
func TestRefreshDoesNotRewriteUnchangedFacet(t *testing.T) {
	repo := newFakeRepo()
	ev := []types.ProfileEvidence{{Type: "memory", ID: "m1", Topic: "作息", At: time.Now()}}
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
			{ID: "m1", Kind: types.MemoryKindTask, Topic: "作息", UpdatedAt: time.Now()},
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

func (r *fakeRepo) SetFacetStatus(_ context.Context, _ uint64, _ string, id, status string) error {
	for _, f := range r.facets {
		if f.ID == id {
			f.Status = status
			return nil
		}
	}
	return nil
}
