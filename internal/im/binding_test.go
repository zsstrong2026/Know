package im

import (
	"context"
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
func (f *fakeBindingRepo) CreateCode(_ context.Context, c *types.IMBindingCode) error {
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
func (f *fakeBindingRepo) ConsumeCode(_ context.Context, id string, at time.Time) error {
	for _, c := range f.codes {
		if c.ID == id && c.ConsumedAt == nil {
			t := at
			c.ConsumedAt = &t
		}
	}
	return nil
}
func (f *fakeBindingRepo) InvalidateCodesForUser(_ context.Context, t uint64, u string) error {
	for h, c := range f.codes {
		if c.TenantID == t && c.UserID == u && c.ConsumedAt == nil {
			delete(f.codes, h)
		}
	}
	return nil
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
}
