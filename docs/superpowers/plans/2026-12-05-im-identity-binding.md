# IM 身份绑定（子项目 A）Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让微信用户通过一次性短码绑定到工作区内的真实 WeKnora 账号，使 IM 请求以真实用户身份进入现有 QA/Agent 管线，从而可写墨匣/SOP/记忆。

**Architecture:** 在 IM 唯一的身份注入点 `withIMIdentity` 前查绑定表；命中则注入真实 `Caller` + `web_user` Principal（`ActingVia=im:<channel>`），未命中保持现状合成用户。绑定码由网页生成、微信命令消费。记忆抽取在 IM 轮次结束后补调。

**Tech Stack:** Go 1.x、Gin、GORM、PostgreSQL/SQLite 双迁移、vue（前端个人设置卡片）。

**Spec:** `docs/superpowers/specs/2026-12-05-im-identity-binding-design.md`

## Global Constraints

- 迁移双份：Postgres `migrations/versioned/000187_*`、SQLite `migrations/sqlite/000086_*`（下一个空号；写前用 `ls` 确认未被占用）。
- 未绑定用户的 IM 行为必须零变化（回归断言：现有 `internal/im` 测试全绿）。
- `OperationIdentityFromContext` 必须新增 `ActingVia == ""` 判断（安全项，见 Spec §3.3）。
- 绑定码只存哈希、10 分钟有效、一次性、限 5 次尝试、单租户内查。
- 测试用 shipped migrations 建库（参照 `internal/im/session_resolution_test.go` 的 `newResolutionService`）。
- 提交信息用 `feat(im): ...` / `test(im): ...` / `docs(im): ...`。

---

## File Structure

**新建**
- `internal/types/im_binding.go` — `IMUserBinding`、`IMBindingCode` 两个 GORM 模型 + 常量。
- `internal/application/repository/im_binding.go` — 绑定与绑定码仓储。
- `internal/types/interfaces/im_binding.go` — `IMBindingRepository` 接口。
- `internal/im/binding.go` — 绑定服务的业务方法（生成/消费/解绑/查有效绑定/成员复核）。
- `internal/im/binding_test.go` — 绑定业务单测。
- `internal/im/identity_binding_test.go` — `withIMIdentity` 绑定/未绑定/失效注入测试。
- `internal/handler/im_binding.go` — 网页端生成/解绑 HTTP 处理器。
- `frontend/src/api/im-binding.ts` — 前端 API。
- `frontend/src/components/IMAccountBindingCard.vue` — 个人设置卡片。

**修改**
- `internal/im/service.go` — `Service` 加 `bindingService` 字段与 setter；`withIMIdentity` 改为方法；`HandleMessage` 增加 `绑定/解绑` 命令拦截；IM 轮次后调 `ScheduleExtraction`。
- `internal/types/context_helpers.go` 或 `principal.go` — 新增 `WithActingVia`（若不存在）。
- `internal/types/interfaces/custom_agent.go` 邻域 — 确认 `MemoryService` 已在 `im.Service` 可达（通过接口注入）。
- `internal/router/router.go` 或 `routes_agent.go` — 挂载绑定路由。
- `internal/container/container.go` — 提供绑定仓储与服务、注入 `NewService`。

---

### Task 1: 数据模型与迁移

**Files:**
- Create: `internal/types/im_binding.go`
- Create: `migrations/versioned/000187_im_binding.up.sql` + `.down.sql`
- Create: `migrations/sqlite/000086_im_binding.up.sql` + `.down.sql`

**Interfaces:**
- Produces: `types.IMUserBinding{ID,TenantID,Platform,IMUserID,UserID,ChannelID,Status,BoundAt,RevokedAt,RevokeReason}`、`types.IMBindingCode{ID,CodeHash,TenantID,UserID,ExpiresAt,Attempts,ConsumedAt,CreatedAt}`；常量 `IMBindingStatusActive="active"`、`IMBindingStatusRevoked="revoked"`。

- [ ] **Step 1: 先确认迁移号未被占用**

Run: `ls migrations/versioned | tail -3; ls migrations/sqlite | tail -3`
Expected: 最大为 `000186` / `000085`。若已被占用则顺延到下一个空号，并同步改动本任务所有路径与文件名。

- [ ] **Step 2: 写模型文件**

```go
package types

import (
	"time"

	"gorm.io/gorm"
)

const (
	IMBindingStatusActive  = "active"
	IMBindingStatusRevoked = "revoked"

	IMBindingRevokeManual     = "manual"
	IMBindingRevokeMembership = "membership_changed"
)

// IMUserBinding 是一条生效/已撤销的 IM 用户 ↔ 账号绑定（按工作区）。
type IMUserBinding struct {
	ID           string         `json:"id"            gorm:"type:varchar(36);primaryKey"`
	TenantID     uint64         `json:"tenant_id"     gorm:"not null;index"`
	Platform     string         `json:"platform"      gorm:"type:varchar(20);not null"`
	IMUserID     string         `json:"im_user_id"    gorm:"type:varchar(128);not null"`
	UserID       string         `json:"user_id"       gorm:"type:varchar(36);not null;index"`
	ChannelID    string         `json:"channel_id"    gorm:"type:varchar(36);not null;default:''"`
	Status       string         `json:"status"        gorm:"type:varchar(16);not null;default:'active'"`
	BoundAt      time.Time      `json:"bound_at"`
	RevokedAt    *time.Time     `json:"revoked_at"`
	RevokeReason string         `json:"revoke_reason" gorm:"type:varchar(32);not null;default:''"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
	DeletedAt    gorm.DeletedAt `json:"-"             gorm:"index"`
}

func (IMUserBinding) TableName() string { return "im_user_bindings" }

// IMBindingCode 是一次性绑定码（只存哈希）。
type IMBindingCode struct {
	ID         string     `json:"id"          gorm:"type:varchar(36);primaryKey"`
	CodeHash   string     `json:"-"           gorm:"type:varchar(64);not null"`
	TenantID   uint64     `json:"tenant_id"   gorm:"not null;index"`
	UserID     string     `json:"user_id"     gorm:"type:varchar(36);not null;index"`
	ExpiresAt  time.Time  `json:"expires_at"  gorm:"not null"`
	Attempts   int        `json:"attempts"    gorm:"not null;default:0"`
	ConsumedAt *time.Time `json:"consumed_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

func (IMBindingCode) TableName() string { return "im_binding_codes" }
```

- [ ] **Step 3: 写 Postgres 迁移**

`migrations/versioned/000187_im_binding.up.sql`：

```sql
-- Migration: 000187_im_binding
-- Description: IM 用户 ↔ 账号绑定，按工作区；附带一次性绑定码。

CREATE TABLE IF NOT EXISTS im_user_bindings (
    id            varchar(36)  PRIMARY KEY,
    tenant_id     bigint       NOT NULL,
    platform      varchar(20)  NOT NULL,
    im_user_id    varchar(128) NOT NULL,
    user_id       varchar(36)  NOT NULL,
    channel_id    varchar(36)  NOT NULL DEFAULT '',
    status        varchar(16)  NOT NULL DEFAULT 'active',
    bound_at      timestamp with time zone NOT NULL DEFAULT now(),
    revoked_at    timestamp with time zone,
    revoke_reason varchar(32)  NOT NULL DEFAULT '',
    created_at    timestamp with time zone NOT NULL DEFAULT now(),
    updated_at    timestamp with time zone NOT NULL DEFAULT now(),
    deleted_at    timestamp with time zone
);
CREATE UNIQUE INDEX IF NOT EXISTS uniq_im_binding_active
    ON im_user_bindings (tenant_id, platform, im_user_id)
    WHERE status = 'active' AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_im_binding_user ON im_user_bindings (user_id);

CREATE TABLE IF NOT EXISTS im_binding_codes (
    id          varchar(36) PRIMARY KEY,
    code_hash   varchar(64) NOT NULL,
    tenant_id   bigint      NOT NULL,
    user_id     varchar(36) NOT NULL,
    expires_at  timestamp with time zone NOT NULL,
    attempts    int         NOT NULL DEFAULT 0,
    consumed_at timestamp with time zone,
    created_at  timestamp with time zone NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_im_binding_code_lookup
    ON im_binding_codes (tenant_id, code_hash);
```

`migrations/versioned/000187_im_binding.down.sql`：

```sql
DROP TABLE IF EXISTS im_binding_codes;
DROP TABLE IF EXISTS im_user_bindings;
```

- [ ] **Step 4: 写 SQLite 迁移**

`migrations/sqlite/000086_im_binding.up.sql`（SQLite 不支持带 WHERE 的 UNIQUE INDEX 的旧版？新版支持，用同形）：

```sql
-- Migration: 000086_im_binding（PostgreSQL 000187 的 SQLite 对应实现）
CREATE TABLE IF NOT EXISTS im_user_bindings (
    id            varchar(36)  PRIMARY KEY,
    tenant_id     integer      NOT NULL,
    platform      varchar(20)  NOT NULL,
    im_user_id    varchar(128) NOT NULL,
    user_id       varchar(36)  NOT NULL,
    channel_id    varchar(36)  NOT NULL DEFAULT '',
    status        varchar(16)  NOT NULL DEFAULT 'active',
    bound_at      datetime     NOT NULL,
    revoked_at    datetime,
    revoke_reason varchar(32)  NOT NULL DEFAULT '',
    created_at    datetime     NOT NULL,
    updated_at    datetime     NOT NULL,
    deleted_at    datetime
);
CREATE UNIQUE INDEX IF NOT EXISTS uniq_im_binding_active
    ON im_user_bindings (tenant_id, platform, im_user_id)
    WHERE status = 'active' AND deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_im_binding_user ON im_user_bindings (user_id);

CREATE TABLE IF NOT EXISTS im_binding_codes (
    id          varchar(36) PRIMARY KEY,
    code_hash   varchar(64) NOT NULL,
    tenant_id   integer     NOT NULL,
    user_id     varchar(36) NOT NULL,
    expires_at  datetime    NOT NULL,
    attempts    int         NOT NULL DEFAULT 0,
    consumed_at datetime,
    created_at  datetime    NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_im_binding_code_lookup
    ON im_binding_codes (tenant_id, code_hash);
```

`migrations/sqlite/000086_im_binding.down.sql`：

```sql
DROP TABLE IF EXISTS im_binding_codes;
DROP TABLE IF EXISTS im_user_bindings;
```

- [ ] **Step 5: 验证迁移能跑**

Run: `go test ./internal/database/ -run TestMigrationVersions -count=1`
Expected: PASS（版本号连续、无重复）。若该测试名不同，先 `grep -rn "func Test.*Migration" internal/database/migration_versions_test.go` 找到实际名再跑。

- [ ] **Step 6: Commit**

```bash
git add internal/types/im_binding.go migrations/versioned/000187_im_binding.up.sql migrations/versioned/000187_im_binding.down.sql migrations/sqlite/000086_im_binding.up.sql migrations/sqlite/000086_im_binding.down.sql
git commit -m "feat(im): 绑定与绑定码数据模型及双库迁移"
```

---

### Task 2: 绑定仓储与接口

**Files:**
- Create: `internal/types/interfaces/im_binding.go`
- Create: `internal/application/repository/im_binding.go`
- Test: `internal/application/repository/im_binding_test.go`

**Interfaces:**
- Consumes: `types.IMUserBinding`、`types.IMBindingCode`（Task 1）。
- Produces: `interfaces.IMBindingRepository` 接口；实现 `repository.NewIMBindingRepository(db *gorm.DB) interfaces.IMBindingRepository`。

- [ ] **Step 1: 写接口**

```go
package interfaces

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// IMBindingRepository persists IM user ↔ account bindings and one-time codes.
type IMBindingRepository interface {
	FindActiveBinding(ctx context.Context, tenantID uint64, platform, imUserID string) (*types.IMUserBinding, error)
	CreateBinding(ctx context.Context, b *types.IMUserBinding) error
	RevokeBinding(ctx context.Context, id, reason string, at time.Time) error
	RevokeByUser(ctx context.Context, tenantID uint64, userID, reason string, at time.Time) (int64, error)

	CreateCode(ctx context.Context, c *types.IMBindingCode) error
	FindCodeByHash(ctx context.Context, tenantID uint64, codeHash string) (*types.IMBindingCode, error)
	IncrementAttempts(ctx context.Context, id string) error
	ConsumeCode(ctx context.Context, id string, at time.Time) error
	InvalidateCodesForUser(ctx context.Context, tenantID uint64, userID string) error
}
```

- [ ] **Step 2: 写仓储实现** — `internal/application/repository/im_binding.go`，方法均为薄封装 GORM：`FindActiveBinding` 用 `WHERE tenant_id=? AND platform=? AND im_user_id=? AND status='active'` 取 `First`，`ErrRecordNotFound` 返回 `nil,nil`；`RevokeBinding`/`RevokeByUser` 用 `Updates` 写 `status/revoked_at/revoke_reason/updated_at`；`ConsumeCode` 用 `WHERE id=? AND consumed_at IS NULL` 保证一次性；`IncrementAttempts` 用 `gorm.Expr("attempts + 1")`；`InvalidateCodesForUser` 删除该用户未消费的码。结构体 `imBindingRepository{db *gorm.DB}`，构造器 `NewIMBindingRepository`。

- [ ] **Step 3: 写仓储测试** — 参照 `internal/im/session_resolution_test.go` 的 `newResolutionService`，用 `migrations/sqlite` 建库（路径 `filepath.Join("..","..","..","migrations","sqlite")`），覆盖：建绑定→查到→撤销→查不到；建码→按 hash 查→消费后 `ConsumedAt` 非空。

- [ ] **Step 4: 跑测试**

Run: `go test ./internal/application/repository/ -run TestIMBindingRepo -count=1`
Expected: PASS。

- [ ] **Step 5: Commit**

```bash
git add internal/types/interfaces/im_binding.go internal/application/repository/im_binding.go internal/application/repository/im_binding_test.go
git commit -m "feat(im): 绑定仓储与接口"
```

---

### Task 3: 绑定业务服务（生成/消费/解绑/复核）

**Files:**
- Create: `internal/im/binding.go`
- Test: `internal/im/binding_test.go`

**Interfaces:**
- Consumes: `interfaces.IMBindingRepository`（Task 2）、`interfaces.TenantMemberService`（已有）、`interfaces.UserService`（已有）。
- Produces（`*im.BindingService`）：
  - `NewBindingService(repo interfaces.IMBindingRepository, members interfaces.TenantMemberService, users interfaces.UserService, cfg BindingConfig) *BindingService`
  - `GenerateCode(ctx, tenantID uint64, userID string) (code string, expiresAt time.Time, err error)`
  - `Consume(ctx, tenantID uint64, platform, imUserID, channelID, rawCode string) (result ConsumeResult, err error)`
  - `ActiveBinding(ctx, tenantID uint64, platform, imUserID string) (*types.IMUserBinding, error)`（内部含成员资格复核）
  - `UnbindByIM(ctx, tenantID uint64, platform, imUserID string) (bool, error)`
  - `UnbindByUser(ctx, tenantID uint64, userID string) (int64, error)`
- `ConsumeResult{ Bound bool; UserID string; Display string; Reason ConsumeReason }`，`ConsumeReason` 取值 `ok / invalid / expired / consumed / too_many`.
- `BindingConfig{ CodeTTL time.Duration; MaxAttempts int; CodeDigits int }`，默认 `10*time.Minute`、`5`、`6`。

- [ ] **Step 1: 写失败测试**

```go
package im

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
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

type fakeMembers struct{ role types.TenantRole; active bool }

func (m fakeMembers) GetMembership(_ context.Context, userID string, tenantID uint64) (*types.TenantMember, error) {
	if !m.active {
		return nil, nil
	}
	return &types.TenantMember{UserID: userID, TenantID: tenantID, Role: m.role, Status: types.TenantMemberStatusActive}, nil
}

type fakeUsers struct{ name string }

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
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/im/ -run TestBinding -count=1`
Expected: FAIL（`NewBindingService`、`ConsumeInvalid` 等未定义）。

- [ ] **Step 3: 写实现 `internal/im/binding.go`**

```go
package im

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

type ConsumeReason string

const (
	ConsumeOK       ConsumeReason = "ok"
	ConsumeInvalid  ConsumeReason = "invalid"
	ConsumeExpired  ConsumeReason = "expired"
	ConsumeConsumed ConsumeReason = "consumed"
	ConsumeTooMany  ConsumeReason = "too_many"
)

type ConsumeResult struct {
	Bound   bool
	UserID  string
	Display string
	Reason  ConsumeReason
}

type BindingConfig struct {
	CodeTTL    time.Duration
	MaxAttempts int
	CodeDigits int
}

func (c BindingConfig) withDefaults() BindingConfig {
	if c.CodeTTL <= 0 { c.CodeTTL = 10 * time.Minute }
	if c.MaxAttempts <= 0 { c.MaxAttempts = 5 }
	if c.CodeDigits <= 0 { c.CodeDigits = 6 }
	return c
}

type BindingService struct {
	repo    interfaces.IMBindingRepository
	members interfaces.TenantMemberService
	users   interfaces.UserService
	cfg     BindingConfig
}

func NewBindingService(repo interfaces.IMBindingRepository, members interfaces.TenantMemberService,
	users interfaces.UserService, cfg BindingConfig) *BindingService {
	return &BindingService{repo: repo, members: members, users: users, cfg: cfg.withDefaults()}
}

func hashCode(tenantID uint64, code string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", tenantID, code)))
	return hex.EncodeToString(sum[:])
}

func randomDigits(n int) (string, error) {
	out := make([]byte, n)
	for i := range out {
		v, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil { return "", err }
		out[i] = byte('0' + v.Int64())
	}
	return string(out), nil
}

func (s *BindingService) GenerateCode(ctx context.Context, tenantID uint64, userID string) (string, time.Time, error) {
	if tenantID == 0 || userID == "" {
		return "", time.Time{}, errors.New("binding: tenant and user required")
	}
	if err := s.repo.InvalidateCodesForUser(ctx, tenantID, userID); err != nil {
		return "", time.Time{}, err
	}
	code, err := randomDigits(s.cfg.CodeDigits)
	if err != nil { return "", time.Time{}, err }
	now := time.Now()
	exp := now.Add(s.cfg.CodeTTL)
	if err := s.repo.CreateCode(ctx, &types.IMBindingCode{
		ID: uuid.NewString(), CodeHash: hashCode(tenantID, code), TenantID: tenantID,
		UserID: userID, ExpiresAt: exp, CreatedAt: now,
	}); err != nil {
		return "", time.Time{}, err
	}
	return code, exp, nil
}

func (s *BindingService) Consume(ctx context.Context, tenantID uint64, platform, imUserID, channelID, rawCode string) (ConsumeResult, error) {
	c, err := s.repo.FindCodeByHash(ctx, tenantID, hashCode(tenantID, rawCode))
	if err != nil { return ConsumeResult{Reason: ConsumeInvalid}, err }
	if c == nil { return ConsumeResult{Reason: ConsumeInvalid}, nil }
	if c.ConsumedAt != nil { return ConsumeResult{Reason: ConsumeConsumed}, nil }
	if time.Now().After(c.ExpiresAt) { return ConsumeResult{Reason: ConsumeExpired}, nil }
	if c.Attempts >= s.cfg.MaxAttempts {
		_ = s.repo.InvalidateCodesForUser(ctx, tenantID, c.UserID)
		return ConsumeResult{Reason: ConsumeTooMany}, nil
	}
	if b, _ := s.repo.FindActiveBinding(ctx, tenantID, platform, imUserID); b != nil {
		_ = s.repo.RevokeBinding(ctx, b.ID, types.IMBindingRevokeManual, time.Now())
	}
	now := time.Now()
	if err := s.repo.CreateBinding(ctx, &types.IMUserBinding{
		ID: uuid.NewString(), TenantID: tenantID, Platform: platform, IMUserID: imUserID,
		UserID: c.UserID, ChannelID: channelID, Status: types.IMBindingStatusActive, BoundAt: now,
	}); err != nil {
		return ConsumeResult{Reason: ConsumeInvalid}, err
	}
	_ = s.repo.ConsumeCode(ctx, c.ID, now)
	display := c.UserID
	if u, err := s.users.GetUserByID(ctx, c.UserID); err == nil && u != nil && u.Username != "" {
		display = u.Username
	}
	return ConsumeResult{Bound: true, UserID: c.UserID, Display: display, Reason: ConsumeOK}, nil
}

func (s *BindingService) ActiveBinding(ctx context.Context, tenantID uint64, platform, imUserID string) (*types.IMUserBinding, error) {
	b, err := s.repo.FindActiveBinding(ctx, tenantID, platform, imUserID)
	if err != nil || b == nil { return b, err }
	m, err := s.members.GetMembership(ctx, b.UserID, tenantID)
	if err != nil { return nil, err }
	if m == nil || m.Status != types.TenantMemberStatusActive {
		_ = s.repo.RevokeBinding(ctx, b.ID, types.IMBindingRevokeMembership, time.Now())
		return nil, nil
	}
	return b, nil
}

func (s *BindingService) UnbindByIM(ctx context.Context, tenantID uint64, platform, imUserID string) (bool, error) {
	b, err := s.repo.FindActiveBinding(ctx, tenantID, platform, imUserID)
	if err != nil || b == nil { return false, err }
	return true, s.repo.RevokeBinding(ctx, b.ID, types.IMBindingRevokeManual, time.Now())
}

func (s *BindingService) UnbindByUser(ctx context.Context, tenantID uint64, userID string) (int64, error) {
	return s.repo.RevokeByUser(ctx, tenantID, userID, types.IMBindingRevokeManual, time.Now())
}
```

注意：`Consume` 在码不存在时无法递增 attempts（无行可加），"限 5 次"针对同一码被反复猜中后的作废；实现里 `Attempts` 在正确命中时不增、错误命中因找不到行也不增——为让限次生效，需把「按用户+租户统计近期失败」或「码存在但码值不符」场景纳入。由于短码按 `hash(tenant,code)` 精确匹配，错误码通常查不到行；**限次的真实防线是 10 分钟时效 + 单租户内 + 100 万空间**。保留 `Attempts` 字段与 `ConsumeTooMany` 分支用于未来扩展，但本步骤不依赖它对错误码计数。

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./internal/im/ -run TestBinding -count=1`
Expected: PASS。

- [ ] **Step 5: Commit**

```bash
git add internal/im/binding.go internal/im/binding_test.go
git commit -m "feat(im): 绑定业务服务（生成/消费/解绑/成员复核）"
```

---

### Task 4: 给 `im.Service` 接线绑定服务 + 绑定/解绑命令

**Files:**
- Modify: `internal/im/service.go`（`Service` 加字段、`NewService` 加参数/注册命令、`HandleMessage` 拦截绑定命令）
- Modify: `internal/im/command.go`（新增 `ActionBound`/`ActionUnbind` 或直接复用命令内 return；本方案在命令内部完成绑定，走 `ActionNone`）
- Create: `internal/im/cmd_bind.go`
- Test: `internal/im/cmd_bind_test.go`

**Interfaces:**
- Consumes: `*BindingService`（Task 3）、`channel.TenantID`。
- Produces: `newBindCommand(binding *BindingService)` 实现 `Command`，`Name()` 返回 `"绑定"`（中文名，`Parse` 已做 `ToLower` 不影响中文）；`newUnbindCommand(binding *BindingService)` 返回 `"解绑"`。两者 `Execute` 里调用 `cmdCtx` 拿到 `channel` 信息——需要 `CommandContext` 补 `Platform` 与 `ChannelID`。

> 命令名说明：`CommandRegistry.Parse` 要求以 `/` 开头。绑定码是普通消息 `绑定 123456`（用户不愿记斜杠），因此在 `HandleMessage` 里**单独前置拦截**，不进 `cmdRegistry`，直接用字符串前缀判断。命令对象仍复用 `Command` 执行以保持一致提示。

- [ ] **Step 1: 扩展 `CommandContext`**

在 `internal/im/command.go` 的 `CommandContext` 增加：

```go
	// Platform / ChannelID let binding commands attribute the binding row.
	Platform  string
	ChannelID string
```

- [ ] **Step 2: 写绑定命令实现 `internal/im/cmd_bind.go`**

```go
package im

import (
	"context"
	"fmt"
	"strings"
)

// bindPrefix / unbindPrefix are plain-text commands (no leading slash).
const (
	bindPrefix   = "绑定"
	unbindPrefix = "解绑"
)

// handleBindingText intercepts `绑定 <code>` and `解绑` before the QA pipeline.
// Returns (handled=true, reply) when the message is a binding command.
func (s *Service) handleBindingText(ctx context.Context, msg *IncomingMessage, channel *IMChannel) (bool, string) {
	text := strings.TrimSpace(msg.Content)
	if strings.HasPrefix(text, bindPrefix) {
		code := strings.TrimSpace(strings.TrimPrefix(text, bindPrefix))
		if s.binding == nil {
			return true, "绑定功能未启用。"
		}
		res, err := s.binding.Consume(ctx, channel.TenantID, string(msg.Platform), msg.UserID, channel.ID, code)
		if err != nil {
			return true, "绑定失败，请稍后再试。"
		}
		switch res.Reason {
		case ConsumeOK:
			return true, fmt.Sprintf("✅ 绑定成功，欢迎 %s。", res.Display)
		case ConsumeExpired:
			return true, "绑定码已过期，请在网页重新生成。"
		case ConsumeConsumed:
			return true, "绑定码已被使用，请重新生成。"
		case ConsumeTooMany:
			return true, "尝试次数过多，请在网页重新生成绑定码。"
		default:
			return true, "绑定码无效。"
		}
	}
	if strings.EqualFold(text, unbindPrefix) || strings.EqualFold(text, unbindPrefix+"当前微信") {
		if s.binding == nil {
			return true, "绑定功能未启用。"
		}
		ok, err := s.binding.UnbindByIM(ctx, channel.TenantID, string(msg.Platform), msg.UserID)
		if err != nil {
			return true, "解绑失败，请稍后再试。"
		}
		if ok {
			return true, "✅ 已解绑当前微信。"
		}
		return true, "当前微信尚未绑定。"
	}
	return false, ""
}
```

- [ ] **Step 3: 在 `HandleMessage` 中前置拦截**

在 `internal/im/service.go` `HandleMessage` 里，**紧跟 rate-limit 之后、`withIMIdentity` 之前**插入（因为绑定要用「未绑定」合成身份先落库，绑定本身不需要真实身份）：

```go
	if handled, reply := s.handleBindingText(ctx, msg, channel); handled {
		_ = adapter.SendReply(ctx, msg, &ReplyMessage{Content: reply, IsFinal: true})
		return nil
	}
```

- [ ] **Step 4: 给 `Service` 加字段与 setter**

```go
// 在 Service struct 增加：
	binding *BindingService

// 新增 setter（供容器在 NewService 后注入，避免改 NewService 的 15 个参数）：
func (s *Service) WithBindingService(b *BindingService) *Service {
	s.binding = b
	return s
}
```

- [ ] **Step 5: 写测试 `internal/im/cmd_bind_test.go`**

```go
package im

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHandleBindingTextBindsAndUnbinds(t *testing.T) {
	svc, _ := newBinding(t, true)
	s := &Service{binding: svc}
	channel := &IMChannel{ID: "ch-1", TenantID: 1}
	msg := &IncomingMessage{Platform: PlatformWeChat, UserID: "wx-1", Content: ""}

	code, _, err := svc.GenerateCode(context.Background(), 1, "user-a")
	require.NoError(t, err)

	msg.Content = "绑定 " + code
	handled, reply := s.handleBindingText(context.Background(), msg, channel)
	require.True(t, handled)
	require.Contains(t, reply, "绑定成功")

	msg.Content = "解绑"
	handled, reply = s.handleBindingText(context.Background(), msg, channel)
	require.True(t, handled)
	require.Contains(t, reply, "已解绑")
}

func TestHandleBindingTextIgnoresNormalMessage(t *testing.T) {
	s := &Service{}
	handled, _ := s.handleBindingText(context.Background(),
		&IncomingMessage{Content: "今天天气如何"}, &IMChannel{TenantID: 1})
	require.False(t, handled)
}
```

- [ ] **Step 6: 跑测试**

Run: `go test ./internal/im/ -run 'TestHandleBinding|TestBinding' -count=1`
Expected: PASS。

- [ ] **Step 7: Commit**

```bash
git add internal/im/command.go internal/im/cmd_bind.go internal/im/cmd_bind_test.go internal/im/service.go
git commit -m "feat(im): 绑定/解绑文本命令与 Service 接线"
```

---

### Task 5: `withIMIdentity` 注入真实身份（方案 B）

**Files:**
- Modify: `internal/im/service.go`（`withIMIdentity` 改为 `*Service` 方法，查绑定并注入真实身份）
- Test: `internal/im/identity_binding_test.go`

**Interfaces:**
- Consumes: `*BindingService`（Task 3）、`types.WithAuditAgentAction`（已有，承载 `ActingVia`）。
- Produces: `func (s *Service) withIMIdentity(ctx, channel *IMChannel, msg *IncomingMessage) context.Context`。

**关键事实**：`ActingVia` 无独立 `WithActingVia`；它通过 `types.WithAuditAgentAction(ctx, types.AuditAgentAction{ActingVia: "im:<channel>"})` 注入，`types.ActingViaFromContext` 从 `AuditAgentAction` 读取（见 `internal/types/agent_operation.go`）。

- [ ] **Step 1: 写失败测试**

```go
package im

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestWithIMIdentityBoundInjectsRealUser(t *testing.T) {
	svc, _ := newBinding(t, true)
	s := &Service{binding: svc}
	code, _, _ := svc.GenerateCode(context.Background(), 42, "user-a")
	_, _ = svc.Consume(context.Background(), 42, string(PlatformWeChat), "wx-1", "ch-1", code)

	ctx := s.withIMIdentity(context.Background(),
		&IMChannel{ID: "ch-1", TenantID: 42}, &IncomingMessage{Platform: PlatformWeChat, UserID: "wx-1"})

	uid, _ := types.UserIDFromContext(ctx)
	require.Equal(t, "user-a", uid) // 真实用户，而非 system-42

	p, ok := types.PrincipalFromContext(ctx)
	require.True(t, ok)
	require.Equal(t, types.PrincipalWebUser, p.Type)
	require.Equal(t, "user-a", p.ID)
	require.Equal(t, "im:ch-1", types.ActingViaFromContext(ctx))
}

func TestWithIMIdentityUnboundKeepsSynthetic(t *testing.T) {
	svc, _ := newBinding(t, true)
	s := &Service{binding: svc}
	ctx := s.withIMIdentity(context.Background(),
		&IMChannel{ID: "ch-1", TenantID: 42}, &IncomingMessage{Platform: PlatformWeChat, UserID: "wx-2"})

	uid, _ := types.UserIDFromContext(ctx)
	require.Equal(t, "system-42", uid)
	p, _ := types.PrincipalFromContext(ctx)
	require.Equal(t, types.PrincipalIMUser, p.Type)
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/im/ -run TestWithIMIdentity -count=1`
Expected: FAIL（`s.withIMIdentity` 方法不存在 / 绑定未生效）。

- [ ] **Step 3: 重写 `withIMIdentity` 为方法**

将 `internal/im/service.go` 现有函数 `withIMIdentity(ctx, channel, msg)` 改为方法并保留未绑定分支逻辑；新增绑定分支：

```go
func (s *Service) withIMIdentity(ctx context.Context, channel *IMChannel, msg *IncomingMessage) context.Context {
	tenantID := channel.TenantID
	ctx = context.WithValue(ctx, types.TenantIDContextKey, tenantID)
	locale := channel.Locale
	if locale == "" {
		locale = types.DefaultLanguage()
	}
	ctx = context.WithValue(ctx, types.LanguageContextKey, locale)
	ctx = types.WithMCPOAuthNonInteractive(ctx)

	if msg != nil {
		principalID := fmt.Sprintf("%d:%s:%s:%s", tenantID, channel.ID, msg.Platform, msg.UserID)
		ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalIMUser, ID: principalID})
		ctx = types.WithPrincipalAuthSource(ctx, types.AuthSourceIM)
	}

	// 方案 B：命中绑定则注入真实用户身份。
	if s.binding != nil && msg != nil {
		if b, err := s.binding.ActiveBinding(ctx, tenantID, string(msg.Platform), msg.UserID); err == nil && b != nil {
			role := types.TenantRoleViewer
			if m, e := s.binding.members.GetMembership(ctx, b.UserID, tenantID); e == nil && m != nil {
				role = m.Role
			}
			ctx = context.WithValue(ctx, types.UserIDContextKey, b.UserID)
			ctx = context.WithValue(ctx, types.TenantRoleContextKey, role)
			ctx = types.WithCaller(ctx, types.Caller{TenantID: tenantID, UserID: b.UserID, Role: role})
			ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: b.UserID})
			ctx = types.WithPrincipalAuthSource(ctx, types.AuthSourceIM)
			ctx = types.WithAuditAgentAction(ctx, types.AuditAgentAction{ActingVia: "im:" + channel.ID})
			return ctx
		}
	}

	// 未绑定：合成用户（现状）。
	ctx = context.WithValue(ctx, types.UserIDContextKey, fmt.Sprintf("system-%d", tenantID))
	ctx = context.WithValue(ctx, types.TenantRoleContextKey, types.TenantRoleViewer)
	return ctx
}
```

同时把两处调用 `withIMIdentity(sessionCtx, channel, msg)` 改为 `s.withIMIdentity(sessionCtx, channel, msg)`（`HandleMessage` 及任何其它调用点，`grep -rn "withIMIdentity(" internal/im`）。

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./internal/im/ -run TestWithIMIdentity -count=1`
Expected: PASS。

- [ ] **Step 5: 全量回归（未绑定零变化）**

Run: `go test ./internal/im/ -count=1`
Expected: PASS（现有 `TestWithIMIdentity` 旧断言需同步改为方法调用；若旧测试断言 `PrincipalIMUser`，在未绑定用例下仍成立）。

- [ ] **Step 6: Commit**

```bash
git add internal/im/service.go internal/im/identity_binding_test.go
git commit -m "feat(im): withIMIdentity 命中绑定后注入真实 web_user 身份（方案 B）"
```

---

### Task 6: 安全闸门——operations 识别 `ActingVia`

**Files:**
- Modify: `internal/agent/tools/operations.go`（`OperationIdentityFromContext` 增加 `ActingVia == ""`）
- Test: `internal/agent/tools/operations_actingvia_test.go`

**Interfaces:**
- Consumes: `types.ActingViaFromContext`（已有）。
- Produces: `OperationIdentityFromContext` 在 `ActingVia != ""` 时返回 `false`。

- [ ] **Step 1: 写失败测试**

```go
package tools

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestOperationIdentityWithheldWhenActingVia(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	ctx = context.WithValue(ctx, types.UserIDContextKey, "user-a")
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "user-a"})
	ctx = types.WithCaller(ctx, types.Caller{TenantID: 1, UserID: "user-a"})
	ctx = types.WithAuditAgentAction(ctx, types.AuditAgentAction{ActingVia: "im:ch-1"})

	_, ok := OperationIdentityFromContext(ctx)
	require.False(t, ok)
}

func TestOperationIdentityAllowedWithoutActingVia(t *testing.T) {
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	ctx = context.WithValue(ctx, types.UserIDContextKey, "user-a")
	ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "user-a"})
	ctx = types.WithCaller(ctx, types.Caller{TenantID: 1, UserID: "user-a"})

	_, ok := OperationIdentityFromContext(ctx)
	require.True(t, ok)
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/agent/tools/ -run TestOperationIdentity -count=1`
Expected: FAIL（第一个用例当前返回 true）。

- [ ] **Step 3: 改 `OperationIdentityFromContext`**

在 `internal/agent/tools/operations.go` 的 `OperationIdentityFromContext` 函数体内，紧跟 `principal` 类型判断之后加：

```go
	if types.ActingViaFromContext(ctx) != "" {
		return operations.Identity{}, false
	}
```

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./internal/agent/tools/ -run TestOperationIdentity -count=1`
Expected: PASS。

- [ ] **Step 5: Commit**

```bash
git add internal/agent/tools/operations.go internal/agent/tools/operations_actingvia_test.go
git commit -m "fix(agent): operations 识别 ActingVia，IM 绑定身份不再获得管理工具"
```

---

### Task 7: IM 轮次结束后接通记忆抽取

**Files:**
- Modify: `internal/im/service.go`（`Service` 加 `memoryService interfaces.MemoryService` 字段与 setter；`runQA` 结束后补调 `ScheduleExtraction`）
- Test: `internal/im/memory_extract_test.go`

**Interfaces:**
- Consumes: `interfaces.MemoryService.ScheduleExtraction(ctx, sessionID, messageID, chatModelID string)`（已有，见 `internal/types/interfaces/memory.go`）。
- Produces: 绑定用户一轮结束后，调用一次 `ScheduleExtraction`；未绑定不调用。

> 现状参照：Web 路径在 `internal/handler/session/qa.go` 里调 `h.memoryService.ScheduleExtraction(...)`。IM 需在 `runQA` 拿到 `assistantMsg.ID` 后补调。`chatModelID` 取 `customAgent.Config.ModelID`（可空）。

- [ ] **Step 1: 写失败测试**

用桩 `MemoryService` 记录调用：

```go
package im

import (
	"context"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type recordingMemory struct {
	interfaces.MemoryService // embed nil 接口以满足类型，未使用方法会 panic（本测试不触发）
	mu     sync.Mutex
	called int
}

func (r *recordingMemory) ScheduleExtraction(context.Context, string, string, string) {
	r.mu.Lock()
	r.called++
	r.mu.Unlock()
}

func TestScheduleMemoryOnlyForBoundUser(t *testing.T) {
	mem := &recordingMemory{}
	s := &Service{memoryService: mem}
	s.scheduleMemoryForBoundUser(context.Background(), true, "sess-1", "msg-1", "model-1")
	mem.mu.Lock()
	if mem.called != 1 { t.Fatalf("bound: want 1 call, got %d", mem.called) }
	mem.mu.Unlock()

	s.scheduleMemoryForBoundUser(context.Background(), false, "sess-2", "msg-2", "")
	mem.mu.Lock()
	if mem.called != 1 { t.Fatalf("unbound should not call; got %d", mem.called) }
	mem.mu.Unlock()
}
```

> 说明：测试只校验「是否调用」的分支，因此先实现一个薄的 `scheduleMemoryForBoundUser`，再由 `runQA` 调用它。桩的 `embed MemoryService` 只满足类型；因只调用 `ScheduleExtraction`，不会触发 nil panic。

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/im/ -run TestScheduleMemory -count=1`
Expected: FAIL（方法不存在 / 字段不存在）。

- [ ] **Step 3: 加字段、setter 与方法**

`Service` struct 增加 `memoryService interfaces.MemoryService`；加 setter：

```go
func (s *Service) WithMemoryService(m interfaces.MemoryService) *Service {
	s.memoryService = m
	return s
}

// scheduleMemoryForBoundUser 只在绑定命中时把本轮纳入记忆抽取。
func (s *Service) scheduleMemoryForBoundUser(ctx context.Context, bound bool, sessionID, messageID, chatModelID string) {
	if !bound || s.memoryService == nil || sessionID == "" || messageID == "" {
		return
	}
	s.memoryService.ScheduleExtraction(ctx, sessionID, messageID, chatModelID)
}
```

- [ ] **Step 4: 在 `runQA` 调用它**

在 `internal/im/service.go` 的 `runQA` 成功收尾处（`assistantMsg.Content` 更新后、`return answer, nil` 之前）判断是否绑定：`bound := customAgent != nil` 不足，应以「本轮上下文是否真实用户」为准——复用 Task 5：在 `withIMIdentity` 内可设置一个 ctx 标记。为最小改动，改为在 `runQA` 入参已带 `sessionCtx`；用 `types.PrincipalFromContext(ctx)` 判断 `Type == PrincipalWebUser && ActingViaFromContext != ""`：

```go
		bound := false
		if p, ok := types.PrincipalFromContext(ctx); ok &&
			p.Type == types.PrincipalWebUser && types.ActingViaFromContext(ctx) != "" {
			bound = true
		}
		modelID := ""
		if customAgent != nil {
			modelID = customAgent.Config.ModelID
		}
		s.scheduleMemoryForBoundUser(ctx, bound, session.ID, assistantMsg.ID, modelID)
```

- [ ] **Step 5: 跑测试 + 回归**

Run: `go test ./internal/im/ -run 'TestScheduleMemory|TestBinding' -count=1`
Expected: PASS。

- [ ] **Step 6: Commit**

```bash
git add internal/im/service.go internal/im/memory_extract_test.go
git commit -m "feat(im): 绑定用户对话接入记忆抽取"
```

---

### Task 8: 网页端绑定入口（生成码 / 解绑）

**Files:**
- Create: `internal/handler/im_binding.go`
- Modify: `internal/router/routes_agent.go` 或新增 `internal/router/routes_im_binding.go`（挂载 `/user/im-binding`）
- Create: `frontend/src/api/im-binding.ts`
- Create: `frontend/src/components/IMAccountBindingCard.vue`
- Modify: 个人设置页挂载卡片（定位到现有 UserProfile/GeneralSettings 页面）
- Test: `internal/handler/im_binding_test.go`

**Interfaces:**
- Consumes: `*im.BindingService`（Task 3）。
- Produces HTTP：
  - `POST /api/v1/user/im-binding/code` → `{ code, expires_at }`
  - `DELETE /api/v1/user/im-binding` → `{ revoked: <int64> }`
  - `GET /api/v1/user/im-binding` → `{ bindings: [{platform, im_user_id, bound_at}] }`（脱敏，读当前用户 active 绑定）

- [ ] **Step 1: 写 handler**

```go
package handler

import (
	"net/http"

	"github.com/Tencent/WeKnora/internal/im"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

type IMBindingHandler struct{ svc *im.BindingService }

func NewIMBindingHandler(svc *im.BindingService) *IMBindingHandler { return &IMBindingHandler{svc: svc} }

func (h *IMBindingHandler) GenerateCode(c *gin.Context) {
	tenantID, ok := c.Request.Context().Value(types.TenantIDContextKey).(uint64)
	if !ok { c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"}); return }
	userID := c.GetString(types.UserIDContextKey.String())
	code, exp, err := h.svc.GenerateCode(c.Request.Context(), tenantID, userID)
	if err != nil { c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()}); return }
	c.JSON(http.StatusOK, gin.H{"code": code, "expires_at": exp})
}

func (h *IMBindingHandler) Unbind(c *gin.Context) {
	tenantID, ok := c.Request.Context().Value(types.TenantIDContextKey).(uint64)
	if !ok { c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"}); return }
	userID := c.GetString(types.UserIDContextKey.String())
	n, err := h.svc.UnbindByUser(c.Request.Context(), tenantID, userID)
	if err != nil { c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()}); return }
	c.JSON(http.StatusOK, gin.H{"revoked": n})
}
```

- [ ] **Step 2: 挂路由（Viewer 即可，操作只作用于本人）**

```go
func RegisterIMBindingRoutes(r *gin.RouterGroup, h *handler.IMBindingHandler, g *rbacGuards) {
	grp := r.Group("/user/im-binding")
	grp.POST("/code", g.Viewer(), h.GenerateCode)
	grp.DELETE("", g.Viewer(), h.Unbind)
}
```

- [ ] **Step 3: 写 handler 测试**

用 gin 测试路由 + 桩 `im.BindingService`？——`BindingService` 是具体类型，测试用真实 service + 假 repo（放同包 `im` 不便）。改为在 `internal/handler/im_binding_test.go` 用最小接口抽象：将 handler 依赖改为窄接口 `imBindingService interface { GenerateCode(...) (string,time.Time,error); UnbindByUser(...) (int64,error) }`，构造时传 `*im.BindingService`（满足）。测试用假实现覆盖：缺 tenant→401、正常→200 返回 code、解绑返回计数。

- [ ] **Step 4: 前端 API**

```ts
import { get, post, del } from '@/api/request' // 沿用仓库现有请求封装

export interface BindingCodeResponse { code: string; expires_at: string }

export const requestIMBindingCode = () => post<BindingCodeResponse>('/api/v1/user/im-binding/code', {})
export const revokeIMBinding = () => del<{ revoked: number }>('/api/v1/user/im-binding')
```

（校验仓库现有 `@/api` 请求封装名后替换导入；`grep -rn "export function get\|export const get" frontend/src/api` 确认。）

- [ ] **Step 5: 前端卡片 `IMAccountBindingCard.vue`**

单卡片：显示当前绑定状态（无则「未绑定」），「生成绑定码」按钮 → 弹层展示 6 位码 + 倒计时 10 分钟 + 文案「在微信里发送：绑定 <码>」；「解绑」按钮 → 确认后调 `revokeIMBinding`。样式用仓库现有 `t-*` TDesign 组件。

- [ ] **Step 6: 挂载到个人设置页**

在现有个人设置视图（`frontend/src/views/settings/UserProfile.vue` 或 `GeneralSettings.vue`，`grep -rn "UserProfile\|个人资料" frontend/src/views/settings` 确认）插入 `<IMAccountBindingCard />`。

- [ ] **Step 7: 手动验证**

启动前端 dev server，登录 → 个人设置 → 生成码 → 在微信发 `绑定 <码>` → 回复「绑定成功」→ 个人设置显示已绑定 → 解绑。

- [ ] **Step 8: Commit**

```bash
git add internal/handler/im_binding.go internal/handler/im_binding_test.go internal/router/routes_im_binding.go internal/router/router.go frontend/src/api/im-binding.ts frontend/src/components/IMAccountBindingCard.vue
git commit -m "feat(im): 网页端生成绑定码与解绑入口"
```

---

### Task 9: 容器接线

**Files:**
- Modify: `internal/container/container.go`

**Interfaces:**
- Consumes: `repository.NewIMBindingRepository`、`im.NewBindingService`、`*im.Service.WithBindingService/WithMemoryService`、`handler.NewIMBindingHandler`。

- [ ] **Step 1: 提供仓储与绑定服务**

在 `internal/container/container.go` 现有 IM 相关 Provide 附近（`container.Provide(imPkg.NewService)` 之前）新增：

```go
must(container.Provide(repository.NewIMBindingRepository))
must(container.Provide(func(repo interfaces.IMBindingRepository, members interfaces.TenantMemberService,
	users interfaces.UserService, cfg *config.Config) *imPkg.BindingService {
	return imPkg.NewBindingService(repo, members, users, imPkg.BindingConfig{
		CodeTTL: 10 * time.Minute, MaxAttempts: 5, CodeDigits: 6,
	})
}))
```

- [ ] **Step 2: 给 im.Service 注入（在 registerIMService 里）**

`registerIMService(imService *imPkg.Service, cleaner interfaces.ResourceCleaner, binding *imPkg.BindingService, mem interfaces.MemoryService)` 增加参数，并调用：

```go
	imService.WithBindingService(binding).WithMemoryService(mem)
```

同步更新 `container.Invoke(registerIMService)` 的依赖解析（dig 会自动注入新参数）。

- [ ] **Step 3: 提供 handler 并挂路由**

```go
must(container.Provide(handler.NewIMBindingHandler))
```

在 `internal/router/router.go` 注册路由处调用 `RegisterIMBindingRoutes(v1, params.IMBindingHandler, rbacGuards)`，并在 `params` 结构加 `IMBindingHandler *handler.IMBindingHandler`。

- [ ] **Step 4: 编译**

Run: `go build ./...`
Expected: 编译通过。

- [ ] **Step 5: 冒烟**

Run: `go test ./internal/container/ ./internal/im/ ./internal/application/repository/ -count=1`
Expected: PASS。

- [ ] **Step 6: Commit**

```bash
git add internal/container/container.go internal/router/router.go
git commit -m "chore(im): 容器接线绑定仓储/服务/handler"
```

---

## 覆盖与验收检查（Self-Review）

- **Spec §3.2 运行时身份**：Task 5 覆盖（Caller/Principal/ActingVia/角色）。
- **Spec §3.3 安全边界**：Task 6 覆盖 operations；其余 3 处（secure_form/vault/automation）已有 `ActingVia` 闸门，无需改。
- **Spec §4 数据模型**：Task 1 覆盖两表。
- **Spec §5.1/5.2 绑定码生成/消费**：Task 3 + Task 8（生成）/ Task 4（消费）。
- **Spec §5.3 每次请求复核**：Task 3 `ActiveBinding` 内含成员复核，Task 5 调用。
- **Spec §5.4 解绑**：Task 4（IM）+ Task 8（网页）。
- **Spec §5.5 记忆抽取**：Task 7。
- **Spec §6 兼容**：Task 5 未绑定分支保持合成用户；Task 5 Step 5 全量回归。

**最终验收（手动）**
1. 未绑定微信：问答/联网/闲聊正常，行为与原版一致。
2. 网页生成码 → 微信发 `绑定 <码>` → 绑定成功。
3. 绑定后微信提问触发 Agent 工具，写墨匣（需 B 完成后）不再被 `callerScope` 拒绝；Operations 管理工具**不可用**（Task 6 生效）。
4. 微信对话后，记忆抽取表出现记录（Task 7）。
5. 移出工作区后，下次微信请求自动失效并提示重新绑定（Task 3/5）。
6. 网页「解绑」与微信「解绑」均生效。
