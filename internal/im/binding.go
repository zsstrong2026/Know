package im

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

// ConsumeReason classifies the outcome of a binding-code redemption attempt.
type ConsumeReason string

const (
	// ConsumeOK means the code matched and the IM user is now bound.
	ConsumeOK ConsumeReason = "ok"
	// ConsumeInvalid means the code did not resolve to any live row.
	ConsumeInvalid ConsumeReason = "invalid"
	// ConsumeExpired means the code exists but is past its TTL.
	ConsumeExpired ConsumeReason = "expired"
	// ConsumeConsumed means the code was already redeemed (one-shot).
	ConsumeConsumed ConsumeReason = "consumed"
	// ConsumeTooMany means the code exceeded its attempt budget.
	ConsumeTooMany ConsumeReason = "too_many"
)

// ConsumeResult is the outcome of Consume. Bound is true only when the
// binding was created; Reason explains every other outcome.
type ConsumeResult struct {
	Bound   bool
	UserID  string
	Display string
	Reason  ConsumeReason
}

// BindingConfig tunes code generation and redemption. Zero values fall back
// to the safe defaults applied by withDefaults.
type BindingConfig struct {
	CodeTTL     time.Duration
	MaxAttempts int
	CodeDigits  int
}

func (c BindingConfig) withDefaults() BindingConfig {
	if c.CodeTTL <= 0 {
		c.CodeTTL = 10 * time.Minute
	}
	if c.MaxAttempts <= 0 {
		c.MaxAttempts = 5
	}
	if c.CodeDigits <= 0 {
		c.CodeDigits = 6
	}
	return c
}

// BindingService owns the IM identity-binding workflow: issuing one-time
// codes, redeeming them into account bindings, unbinding, and re-checking
// tenant membership on active-binding lookups.
type BindingService struct {
	repo    interfaces.IMBindingRepository
	members interfaces.TenantMemberService
	users   interfaces.UserService
	cfg     BindingConfig
}

// NewBindingService constructs a BindingService, normalising cfg defaults.
func NewBindingService(repo interfaces.IMBindingRepository, members interfaces.TenantMemberService,
	users interfaces.UserService, cfg BindingConfig) *BindingService {
	return &BindingService{repo: repo, members: members, users: users, cfg: cfg.withDefaults()}
}

// hashCode is the only place a plaintext code is transformed. Scoping the
// digest by tenant keeps identical 6-digit codes in different workspaces
// from colliding and blocks cross-tenant code guessing.
func hashCode(tenantID uint64, code string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", tenantID, code)))
	return hex.EncodeToString(sum[:])
}

// IsCodeFormat reports whether text looks like a bare binding code (exactly the
// configured number of decimal digits). The settings page asks users to send
// "绑定 <code>", but many copy only the digits; this lets a bare code redeem too.
func (s *BindingService) IsCodeFormat(text string) bool {
	text = strings.TrimSpace(text)
	if len(text) != s.cfg.CodeDigits {
		return false
	}
	for _, r := range text {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// randomDigits draws n cryptographically random decimal digits.
func randomDigits(n int) (string, error) {
	out := make([]byte, n)
	for i := range out {
		v, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", err
		}
		out[i] = byte('0' + v.Int64())
	}
	return string(out), nil
}

// maxCodeGenerateAttempts bounds how many times GenerateCode re-rolls a code
// after a unique-index collision on (tenant_id, code_hash).
const maxCodeGenerateAttempts = 5

// isDuplicateCodeErr reports whether err is a unique-constraint violation on
// the code lookup index. The message match ("UNIQUE" for SQLite/PostgreSQL
// wrappers, "duplicate" for MySQL-style wording) is deliberately dialect
// neutral: the constraint we care about is the only unique index touched by
// CreateCode, and a false negative merely surfaces as a hard error.
func isDuplicateCodeErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate")
}

// GenerateCode invalidates any outstanding codes for the user, then issues a
// fresh one-shot code. Only the hash is persisted; the plaintext is returned
// to the caller exactly once.
//
// A collision on the (tenant_id, code_hash) unique index is possible even with
// a 6-digit space, because InvalidateCodesForUser only drops this user's live
// codes while other users' rows (and already-consumed history) keep their
// hashes. On collision we simply roll a new code and retry a bounded number of
// times.
func (s *BindingService) GenerateCode(ctx context.Context, tenantID uint64, userID string) (string, time.Time, error) {
	if tenantID == 0 || userID == "" {
		return "", time.Time{}, errors.New("binding: tenant and user required")
	}
	if err := s.repo.InvalidateCodesForUser(ctx, tenantID, userID); err != nil {
		return "", time.Time{}, err
	}
	now := time.Now()
	exp := now.Add(s.cfg.CodeTTL)
	for attempt := 0; attempt < maxCodeGenerateAttempts; attempt++ {
		code, err := randomDigits(s.cfg.CodeDigits)
		if err != nil {
			return "", time.Time{}, err
		}
		err = s.repo.CreateCode(ctx, &types.IMBindingCode{
			ID: uuid.NewString(), CodeHash: hashCode(tenantID, code), TenantID: tenantID,
			UserID: userID, ExpiresAt: exp, CreatedAt: now,
		})
		if err == nil {
			return code, exp, nil
		}
		if !isDuplicateCodeErr(err) {
			return "", time.Time{}, err
		}
	}
	return "", time.Time{}, errors.New("binding: could not allocate a unique code")
}

// Consume redeems rawCode for the given IM user. The one-time guarantee rests
// on ConsumeCode's conditional UPDATE (consumed_at IS NULL) succeeding, which
// happens before any binding is written: under concurrent redemptions exactly
// one caller wins and only that caller creates a binding. Any pre-existing
// active binding for that IM user is revoked first so a code always yields
// exactly one live binding. Note: because lookup is an exact hash match, a
// wrong code finds no row and therefore cannot increment Attempts — the real
// defence is the short TTL plus the large per-tenant code space (see
// ConsumeTooMany).
func (s *BindingService) Consume(ctx context.Context, tenantID uint64, platform, imUserID, channelID, rawCode string) (ConsumeResult, error) {
	c, err := s.repo.FindCodeByHash(ctx, tenantID, hashCode(tenantID, rawCode))
	if err != nil {
		return ConsumeResult{Reason: ConsumeInvalid}, err
	}
	if c == nil {
		return ConsumeResult{Reason: ConsumeInvalid}, nil
	}
	// Fast-path rejections; authoritative one-time gate is the atomic consume
	// below, since these reads are not serialised with concurrent redeems.
	if c.ConsumedAt != nil {
		return ConsumeResult{Reason: ConsumeConsumed}, nil
	}
	if time.Now().After(c.ExpiresAt) {
		return ConsumeResult{Reason: ConsumeExpired}, nil
	}
	if c.Attempts >= s.cfg.MaxAttempts {
		_ = s.repo.InvalidateCodesForUser(ctx, tenantID, c.UserID)
		return ConsumeResult{Reason: ConsumeTooMany}, nil
	}
	now := time.Now()
	won, cerr := s.repo.ConsumeCode(ctx, c.ID, now)
	if cerr != nil {
		return ConsumeResult{Reason: ConsumeInvalid}, cerr
	}
	if !won {
		// Lost the race: another redemption spent this code first.
		return ConsumeResult{Reason: ConsumeConsumed}, nil
	}
	if b, _ := s.repo.FindActiveBinding(ctx, tenantID, platform, imUserID); b != nil {
		_ = s.repo.RevokeBinding(ctx, b.ID, types.IMBindingRevokeManual, now)
	}
	if err := s.repo.CreateBinding(ctx, &types.IMUserBinding{
		ID: uuid.NewString(), TenantID: tenantID, Platform: platform, IMUserID: imUserID,
		UserID: c.UserID, ChannelID: channelID, Status: types.IMBindingStatusActive, BoundAt: now,
	}); err != nil {
		// The code is already spent here, which is acceptable: the user simply
		// regenerates one. Log so the failure is diagnosable.
		logger.Warnf(ctx, "[IM] binding code consumed but binding creation failed: tenant=%d platform=%s code=%s err=%v",
			tenantID, platform, c.ID, err)
		return ConsumeResult{Reason: ConsumeInvalid}, err
	}
	display := c.UserID
	if u, err := s.users.GetUserByID(ctx, c.UserID); err == nil && u != nil && u.Username != "" {
		display = u.Username
	}
	return ConsumeResult{Bound: true, UserID: c.UserID, Display: display, Reason: ConsumeOK}, nil
}

// ActiveBinding returns the live binding for an IM user, but only if the
// bound account still holds an active membership in the tenant. A stale
// binding whose membership vanished is revoked and reported as absent.
func (s *BindingService) ActiveBinding(ctx context.Context, tenantID uint64, platform, imUserID string) (*types.IMUserBinding, error) {
	b, err := s.repo.FindActiveBinding(ctx, tenantID, platform, imUserID)
	if err != nil || b == nil {
		return b, err
	}
	m, err := s.members.GetMembership(ctx, b.UserID, tenantID)
	if err != nil {
		return nil, err
	}
	if m == nil || m.Status != types.TenantMemberStatusActive {
		_ = s.repo.RevokeBinding(ctx, b.ID, types.IMBindingRevokeMembership, time.Now())
		return nil, nil
	}
	return b, nil
}

// UnbindByIM revokes the active binding for a single IM user, reporting
// whether one existed.
func (s *BindingService) UnbindByIM(ctx context.Context, tenantID uint64, platform, imUserID string) (bool, error) {
	b, err := s.repo.FindActiveBinding(ctx, tenantID, platform, imUserID)
	if err != nil || b == nil {
		return false, err
	}
	return true, s.repo.RevokeBinding(ctx, b.ID, types.IMBindingRevokeManual, time.Now())
}

// ListActive returns every active binding the account holds in the tenant,
// newest first. It backs the web-side status view ("已绑定 <platform>").
func (s *BindingService) ListActive(ctx context.Context, tenantID uint64, userID string) ([]*types.IMUserBinding, error) {
	return s.repo.ListActiveByUser(ctx, tenantID, userID)
}

// ListActiveByUser aliases ListActive so the handler's narrow interface can
// use the same name as the repository method; behaviour is identical.
func (s *BindingService) ListActiveByUser(
	ctx context.Context, tenantID uint64, userID string,
) ([]*types.IMUserBinding, error) {
	return s.ListActive(ctx, tenantID, userID)
}

// UnbindByUser revokes every active binding the account holds in the tenant
// and returns how many were closed.
func (s *BindingService) UnbindByUser(ctx context.Context, tenantID uint64, userID string) (int64, error) {
	return s.repo.RevokeByUser(ctx, tenantID, userID, types.IMBindingRevokeManual, time.Now())
}

// PurgeExpiredCodes drops binding codes whose 10-minute window has passed.
// Called from a periodic sweeper so the one-time-code table does not grow
// forever; expired rows are already unusable (Consume rejects them), so this is
// purely housekeeping and safe to lose on failure.
func (s *BindingService) PurgeExpiredCodes(ctx context.Context) (int64, error) {
	if s == nil || s.repo == nil {
		return 0, nil
	}
	return s.repo.PurgeExpiredCodes(ctx, time.Now())
}
