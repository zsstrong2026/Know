package im

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

type fakeBindingRepo struct {
	bindings map[string]*types.IMUserBinding // key: tenant|platform|im
	codes    map[string]*types.IMBindingCode // key: hash
	byUser   map[string][]*types.IMBindingCode
	// createCodeErrs queues errors that CreateCode returns before succeeding,
	// letting tests simulate a unique-index collision on (tenant_id, code_hash).
	createCodeErrs []error
	// createBindingCalls counts CreateBinding invocations so tests can assert a
	// lost redemption race never writes a row.
	createBindingCalls int
}

func newFakeRepo() *fakeBindingRepo {
	return &fakeBindingRepo{
		bindings: map[string]*types.IMUserBinding{},
		codes:    map[string]*types.IMBindingCode{},
		byUser:   map[string][]*types.IMBindingCode{},
	}
}
func (f *fakeBindingRepo) key(t uint64, p, im string) string { return p + "|" + im }
func (f *fakeBindingRepo) FindActiveBinding(_ context.Context, t uint64, p, im string) (*types.IMUserBinding, error) {
	b := f.bindings[f.key(t, p, im)]
	if b == nil || b.Status != types.IMBindingStatusActive {
		return nil, nil
	}
	return b, nil
}
func (f *fakeBindingRepo) CreateBinding(_ context.Context, b *types.IMUserBinding) error {
	f.createBindingCalls++
	f.bindings[f.key(b.TenantID, b.Platform, b.IMUserID)] = b
	return nil
}
func (f *fakeBindingRepo) RevokeBinding(_ context.Context, id, reason string, at time.Time) error {
	for _, b := range f.bindings {
		if b.ID == id {
			b.Status, b.RevokeReason = types.IMBindingStatusRevoked, reason
			b.RevokedAt = &at
		}
	}
	return nil
}
func (f *fakeBindingRepo) RevokeByUser(_ context.Context, t uint64, u, reason string, at time.Time) (int64, error) {
	var n int64
	for _, b := range f.bindings {
		if b.TenantID == t && b.UserID == u && b.Status == types.IMBindingStatusActive {
			b.Status, b.RevokeReason = types.IMBindingStatusRevoked, reason
			b.RevokedAt = &at
			n++
		}
	}
	return n, nil
}
func (f *fakeBindingRepo) ListActiveByUser(_ context.Context, t uint64, u string) ([]*types.IMUserBinding, error) {
	var out []*types.IMUserBinding
	for _, b := range f.bindings {
		if b.TenantID == t && b.UserID == u && b.Status == types.IMBindingStatusActive {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].BoundAt.After(out[j].BoundAt) })
	return out, nil
}

// FindActiveBindingByUser picks the account's newest live binding, matching the
// repository's reverse lookup used by outbound pushes.
func (f *fakeBindingRepo) FindActiveBindingByUser(_ context.Context, t uint64, u string) (*types.IMUserBinding, error) {
	var best *types.IMUserBinding
	for _, b := range f.bindings {
		if b.TenantID != t || b.UserID != u || b.Status != types.IMBindingStatusActive {
			continue
		}
		if best == nil || b.BoundAt.After(best.BoundAt) {
			best = b
		}
	}
	return best, nil
}

func (f *fakeBindingRepo) CreateCode(_ context.Context, c *types.IMBindingCode) error {
	if len(f.createCodeErrs) > 0 {
		err := f.createCodeErrs[0]
		f.createCodeErrs = f.createCodeErrs[1:]
		if err != nil {
			return err
		}
	}
	f.codes[c.CodeHash] = c
	f.byUser[c.UserID] = append(f.byUser[c.UserID], c)
	return nil
}
func (f *fakeBindingRepo) FindCodeByHash(_ context.Context, t uint64, h string) (*types.IMBindingCode, error) {
	c := f.codes[h]
	if c == nil || c.TenantID != t {
		return nil, nil
	}
	return c, nil
}
func (f *fakeBindingRepo) IncrementAttempts(_ context.Context, id string) error {
	for _, c := range f.codes {
		if c.ID == id {
			c.Attempts++
		}
	}
	return nil
}

// ConsumeCode mirrors the repository contract: it flips consumed_at only for a
// still-unconsumed row and reports whether this call won the race.
func (f *fakeBindingRepo) ConsumeCode(_ context.Context, id string, at time.Time) (bool, error) {
	for _, c := range f.codes {
		if c.ID == id {
			if c.ConsumedAt != nil {
				return false, nil
			}
			t := at
			c.ConsumedAt = &t
			return true, nil
		}
	}
	return false, nil
}
func (f *fakeBindingRepo) InvalidateCodesForUser(_ context.Context, t uint64, u string) error {
	for h, c := range f.codes {
		if c.TenantID == t && c.UserID == u && c.ConsumedAt == nil {
			delete(f.codes, h)
		}
	}
	return nil
}

func (f *fakeBindingRepo) PurgeExpiredCodes(_ context.Context, before time.Time) (int64, error) {
	var n int64
	for h, c := range f.codes {
		if c.ExpiresAt.Before(before) {
			delete(f.codes, h)
			n++
		}
	}
	return n, nil
}

// The embedded interfaces satisfy the remaining methods of the full service
// interfaces; the tests only ever exercise GetMembership/GetUserByID.
type fakeMembers struct {
	interfaces.TenantMemberService
	role   types.TenantRole
	active bool
}

func (m fakeMembers) GetMembership(_ context.Context, userID string, tenantID uint64) (*types.TenantMember, error) {
	if !m.active {
		return nil, nil
	}
	return &types.TenantMember{UserID: userID, TenantID: tenantID, Role: m.role, Status: types.TenantMemberStatusActive}, nil
}

type fakeUsers struct {
	interfaces.UserService
	name string
}

func (u fakeUsers) GetUserByID(_ context.Context, id string) (*types.User, error) {
	return &types.User{ID: id, Username: u.name}, nil
}

func newBinding(t *testing.T, active bool) (*BindingService, *fakeBindingRepo) {
	t.Helper()
	repo := newFakeRepo()
	svc := NewBindingService(repo, fakeMembers{role: types.TenantRoleContributor, active: active}, fakeUsers{name: "Alice"},
		BindingConfig{CodeTTL: 10 * time.Minute, MaxAttempts: 5, CodeDigits: 6})
	return svc, repo
}

func TestBindingGenerateThenConsume(t *testing.T) {
	svc, _ := newBinding(t, true)
	code, _, err := svc.GenerateCode(context.Background(), 1, "user-a")
	require.NoError(t, err)
	require.Len(t, code, 6)
	res, err := svc.Consume(context.Background(), 1, "wechat", "wx-1", "ch-1", code)
	require.NoError(t, err)
	require.True(t, res.Bound)
	require.Equal(t, "user-a", res.UserID)
}

func TestBindingConsumeWrongCode(t *testing.T) {
	svc, _ := newBinding(t, true)
	_, _, _ = svc.GenerateCode(context.Background(), 1, "user-a")
	res, err := svc.Consume(context.Background(), 1, "wechat", "wx-1", "ch-1", "000000")
	require.NoError(t, err)
	require.False(t, res.Bound)
	require.Equal(t, ConsumeInvalid, res.Reason)
}

func TestBindingConsumeIsOneShot(t *testing.T) {
	svc, _ := newBinding(t, true)
	code, _, _ := svc.GenerateCode(context.Background(), 1, "user-a")
	_, _ = svc.Consume(context.Background(), 1, "wechat", "wx-1", "ch-1", code)
	res, _ := svc.Consume(context.Background(), 1, "wechat", "wx-2", "ch-1", code)
	require.False(t, res.Bound)
	require.Equal(t, ConsumeConsumed, res.Reason)
}

func TestActiveBindingRevokesOnMembershipLoss(t *testing.T) {
	svc, repo := newBinding(t, true)
	code, _, _ := svc.GenerateCode(context.Background(), 1, "user-a")
	_, _ = svc.Consume(context.Background(), 1, "wechat", "wx-1", "ch-1", code)
	// 成员失效后用同 repo 新建一个 active=false 的服务
	svc2 := NewBindingService(repo, fakeMembers{active: false}, fakeUsers{name: "Alice"},
		BindingConfig{CodeTTL: 10 * time.Minute, MaxAttempts: 5, CodeDigits: 6})
	b, err := svc2.ActiveBinding(context.Background(), 1, "wechat", "wx-1")
	require.NoError(t, err)
	require.Nil(t, b)

	// The stale row must actually be revoked (not merely hidden): the fake
	// keeps the *IMUserBinding pointer keyed by platform|imUserID.
	stale := repo.bindings["wechat|wx-1"]
	require.NotNil(t, stale)
	require.Equal(t, types.IMBindingStatusRevoked, stale.Status)
	require.Equal(t, types.IMBindingRevokeMembership, stale.RevokeReason)
}

func TestBindingCodeStoresOnlyHash(t *testing.T) {
	svc, repo := newBinding(t, true)
	code, _, err := svc.GenerateCode(context.Background(), 1, "user-a")
	require.NoError(t, err)
	require.Len(t, code, 6)

	require.Len(t, repo.codes, 1)
	var stored *types.IMBindingCode
	for _, c := range repo.codes {
		stored = c
	}
	require.NotNil(t, stored)

	// Persisted row must carry a 64-char lowercase hex digest of the code.
	require.Len(t, stored.CodeHash, 64)
	for i := 0; i < len(stored.CodeHash); i++ {
		ch := stored.CodeHash[i]
		require.True(t, (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f'), "non-hex char %q in CodeHash", ch)
	}
	require.NotEqual(t, code, stored.CodeHash)

	// Plaintext must not leak into any of the struct's string fields
	// (ID, CodeHash, UserID) — the whole string surface of IMBindingCode.
	require.NotEqual(t, code, stored.ID)
	require.NotEqual(t, code, stored.UserID)
	require.NotContains(t, stored.ID, code)
	require.NotContains(t, stored.CodeHash, code)
	require.NotContains(t, stored.UserID, code)
}

func TestBindingCodeNotResolvableAcrossTenants(t *testing.T) {
	svc, _ := newBinding(t, true)
	code, _, err := svc.GenerateCode(context.Background(), 1, "user-a")
	require.NoError(t, err)

	// Same plaintext under another tenant must miss: the digest is salted
	// with the tenant ID, so tenant 2 finds no live row for tenant 1's code.
	res, err := svc.Consume(context.Background(), 2, "wechat", "wx-1", "ch-2", code)
	require.NoError(t, err)
	require.False(t, res.Bound)
	require.Equal(t, ConsumeInvalid, res.Reason)

	// Control: the code is still valid inside its issuing tenant.
	ok, err := svc.Consume(context.Background(), 1, "wechat", "wx-1", "ch-1", code)
	require.NoError(t, err)
	require.True(t, ok.Bound)
	require.Equal(t, "user-a", ok.UserID)
}

func TestBindingListActiveByUser(t *testing.T) {
	svc, repo := newBinding(t, true)
	require.Empty(t, mustListActive(t, svc, 1, "user-a"))

	older := time.Now().Add(-time.Hour)
	repo.bindings["wechat|wx-1"] = &types.IMUserBinding{
		ID: "b1", TenantID: 1, Platform: "wechat", IMUserID: "wx-1", UserID: "user-a",
		Status: types.IMBindingStatusActive, BoundAt: older,
	}
	repo.bindings["feishu|fs-1"] = &types.IMUserBinding{
		ID: "b2", TenantID: 1, Platform: "feishu", IMUserID: "fs-1", UserID: "user-a",
		Status: types.IMBindingStatusActive, BoundAt: time.Now(),
	}
	// Noise that must not show up: another user, another tenant, revoked.
	repo.bindings["wechat|wx-2"] = &types.IMUserBinding{
		ID: "b3", TenantID: 1, Platform: "wechat", IMUserID: "wx-2", UserID: "user-b",
		Status: types.IMBindingStatusActive, BoundAt: time.Now(),
	}
	repo.bindings["wechat|wx-3"] = &types.IMUserBinding{
		ID: "b4", TenantID: 2, Platform: "wechat", IMUserID: "wx-3", UserID: "user-a",
		Status: types.IMBindingStatusActive, BoundAt: time.Now(),
	}
	repo.bindings["wechat|wx-4"] = &types.IMUserBinding{
		ID: "b5", TenantID: 1, Platform: "wechat", IMUserID: "wx-4", UserID: "user-a",
		Status: types.IMBindingStatusRevoked, BoundAt: time.Now(),
	}

	got := mustListActive(t, svc, 1, "user-a")
	require.Len(t, got, 2)
	// Newest first.
	require.Equal(t, "feishu", got[0].Platform)
	require.Equal(t, "wechat", got[1].Platform)

	// Revoking one drops it from the status view.
	require.NoError(t, svc.repo.RevokeBinding(context.Background(), "b2", types.IMBindingRevokeManual, time.Now()))
	got = mustListActive(t, svc, 1, "user-a")
	require.Len(t, got, 1)
	require.Equal(t, "b1", got[0].ID)
}

func mustListActive(t *testing.T, svc *BindingService, tenantID uint64, userID string) []*types.IMUserBinding {
	t.Helper()
	got, err := svc.ListActive(context.Background(), tenantID, userID)
	require.NoError(t, err)
	return got
}

func TestBindingRegenerateInvalidatesFirstCode(t *testing.T) {
	svc, _ := newBinding(t, true)
	first, _, err := svc.GenerateCode(context.Background(), 1, "user-a")
	require.NoError(t, err)
	second, _, err := svc.GenerateCode(context.Background(), 1, "user-a")
	require.NoError(t, err)
	// Astronomically unlikely, but keep the test deterministic.
	for second == first {
		second, _, err = svc.GenerateCode(context.Background(), 1, "user-a")
		require.NoError(t, err)
	}

	// GenerateCode invalidates outstanding codes for the user, so the first
	// code's row is gone: a hash lookup misses and the reason is ConsumeInvalid.
	res, err := svc.Consume(context.Background(), 1, "wechat", "wx-1", "ch-1", first)
	require.NoError(t, err)
	require.False(t, res.Bound)
	require.Equal(t, ConsumeInvalid, res.Reason)

	// Only the latest code binds.
	ok, err := svc.Consume(context.Background(), 1, "wechat", "wx-1", "ch-1", second)
	require.NoError(t, err)
	require.True(t, ok.Bound)
	require.Equal(t, "user-a", ok.UserID)
}

// TestConsumeIsAtomicOneTime checks the authoritative gate: when the code row is
// still unconsumed from the reader's point of view but the atomic consume loses
// the race, no second binding may be written.
func TestConsumeIsAtomicOneTime(t *testing.T) {
	svc, repo := newBinding(t, true)
	ctx := context.Background()
	code, _, err := svc.GenerateCode(ctx, 1, "user-a")
	require.NoError(t, err)

	// Simulate a concurrent winner: stamp the row through the repo without
	// going through Consume, so the fast-path seen by Consume already reads
	// consumed. The second Consume must still refuse to bind.
	var stored *types.IMBindingCode
	for _, c := range repo.codes {
		stored = c
	}
	require.NotNil(t, stored)
	won, err := repo.ConsumeCode(ctx, stored.ID, time.Now())
	require.NoError(t, err)
	require.True(t, won, "first atomic consume of a fresh code must win")
	again, err := repo.ConsumeCode(ctx, stored.ID, time.Now())
	require.NoError(t, err)
	require.False(t, again, "second atomic consume must lose")

	res, err := svc.Consume(ctx, 1, "wechat", "wx-1", "ch-1", code)
	require.NoError(t, err)
	require.False(t, res.Bound)
	require.Equal(t, ConsumeConsumed, res.Reason)
	require.Zero(t, repo.createBindingCalls, "a lost race must not create a binding")
}

// TestConsumeSecondCallIsConsumed redeems the same code twice end to end and
// asserts the second call reports ConsumeConsumed and leaves one binding.
func TestConsumeSecondCallIsConsumed(t *testing.T) {
	svc, repo := newBinding(t, true)
	ctx := context.Background()
	code, _, err := svc.GenerateCode(ctx, 1, "user-a")
	require.NoError(t, err)

	first, err := svc.Consume(ctx, 1, "wechat", "wx-1", "ch-1", code)
	require.NoError(t, err)
	require.True(t, first.Bound)

	second, err := svc.Consume(ctx, 1, "wechat", "wx-2", "ch-1", code)
	require.NoError(t, err)
	require.False(t, second.Bound)
	require.Equal(t, ConsumeConsumed, second.Reason)

	require.Equal(t, 1, repo.createBindingCalls, "one code must yield exactly one binding")
	require.Len(t, repo.bindings, 1)
	_, rogue := repo.bindings["wechat|wx-2"]
	require.False(t, rogue, "second IM user must not receive a binding")
}

// TestGenerateCodeRetriesOnDuplicate simulates a unique-index collision on
// (tenant_id, code_hash): the first CreateCode fails, the retry succeeds, and
// GenerateCode still returns a 6-digit code.
func TestBindingGenerateCodeRetriesOnDuplicate(t *testing.T) {
	svc, repo := newBinding(t, true)
	ctx := context.Background()
	repo.createCodeErrs = []error{
		errors.New("UNIQUE constraint failed: im_binding_codes.tenant_id, im_binding_codes.code_hash"),
	}

	code, _, err := svc.GenerateCode(ctx, 1, "user-a")
	require.NoError(t, err)
	require.Len(t, code, 6)
	require.Len(t, repo.codes, 1, "the retried code must be persisted exactly once")

	res, err := svc.Consume(ctx, 1, "wechat", "wx-1", "ch-1", code)
	require.NoError(t, err)
	require.True(t, res.Bound)
}

// TestGenerateCodeGivesUpAfterRepeatedDuplicates guards the bounded retry loop.
func TestBindingGenerateCodeGivesUpAfterRepeatedDuplicates(t *testing.T) {
	svc, repo := newBinding(t, true)
	repo.createCodeErrs = []error{
		errors.New("UNIQUE constraint failed: im_binding_codes.tenant_id, im_binding_codes.code_hash"),
		errors.New("duplicate key value violates unique constraint"),
		errors.New("UNIQUE constraint failed"),
		errors.New("UNIQUE constraint failed"),
		errors.New("UNIQUE constraint failed"),
	}
	_, _, err := svc.GenerateCode(context.Background(), 1, "user-a")
	require.ErrorContains(t, err, "unique code")
	require.Empty(t, repo.codes)
}

// TestGenerateCodePropagatesRealErrors ensures non-collision failures are not
// swallowed by the retry loop.
func TestBindingGenerateCodePropagatesRealErrors(t *testing.T) {
	svc, repo := newBinding(t, true)
	repo.createCodeErrs = []error{errors.New("connection reset by peer")}
	_, _, err := svc.GenerateCode(context.Background(), 1, "user-a")
	require.ErrorContains(t, err, "connection reset")
	require.Empty(t, repo.codes)
}
