# IM 墨匣助手（子项目 B）Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在微信里识别待办并排入墨匣候选队列、按同步镜像主动提醒、按用户反馈生成待应用的状态变更补丁。

**Architecture:** To-do 是 BlockSuite Y.Doc，服务端不可解析。B 走「服务端排队 + 前端应用」：服务端只存候选/镜像/更新三类结构化数据与合规补丁，前端在墨匣页面拉取并 `applyDatabasePatch`。主动推送经新增的 `im.PushService` 桥（A 验证 iLink 不需要 context_token）。

**Tech Stack:** Go、GORM、Postgres/SQLite 双迁移、asynq（异步识别）、vue（墨匣前端确认/同步/应用）。

**Spec:** `docs/superpowers/specs/2026-12-05-im-workbench-assistant-design.md`

## Global Constraints

- 前置：子项目 A 已上线（IM 绑定真实用户）。
- 迁移双份：Postgres `migrations/versioned/000188_*`、SQLite `migrations/sqlite/000087_*`（写前 `ls` 确认空号）。
- To-do 列 id 稳定契约（`frontend/src/workbench/editor/database-columns.ts`）：`wb-col-title`、`wb-col-status`、`wb-col-date`、`wb-col-priority`、`wb-col-origin`（来源）、`wb-col-origin-doc`。补丁写列一律按这些 id，不写显示名。
- 补丁复用 `types.WorkbenchAIDatabasePatchOp` 与前端 `applyDatabasePatch`（`frontend/src/workbench/editor/database-ai.ts`），应用时 `allowOverwrite=false`。
- 未绑定用户零副作用（识别/提醒/改状态都不触发）。
- 推送失败不影响主流程；`errcode -14` 必须可见（不静默丢）。
- 识别 prompt 遵循「内容即数据」抗注入（参照 `internal/application/service/workbench/ai_items.go`）。

---

## File Structure

**新建**
- `internal/im/push.go` — `PushService`（服务端→IM 推送桥，B/C 共用）。
- `internal/im/push_test.go`
- `internal/types/workbench_todo.go` — 候选/镜像/更新三模型 + 常量。
- `internal/types/interfaces/workbench_todo.go` — 仓储接口。
- `internal/application/repository/workbench_todo.go` — 仓储实现。
- `internal/application/service/workbench/todo_identify.go` — IM 待办识别（产生候选）。
- `internal/application/service/workbench/todo_reminder.go` — 提醒调度。
- `internal/application/service/workbench/todo_feedback.go` — 反馈改状态识别。
- 对应 `_test.go`（上述三个）。
- `internal/handler/workbench_todo.go` — 候选确认/忽略、同步到提醒、拉取并应用更新等 HTTP。
- `internal/router/routes_workbench_todo.go`
- `frontend/src/api/workbench-todo.ts`
- `frontend/src/workbench/todo/candidates-panel.ts`（或 .vue）— 墨匣候选确认 UI。
- `frontend/src/workbench/todo/reminder-sync.ts` — 「同步到提醒」按钮逻辑。

**修改**
- `internal/im/service.go` — 识别第 7 任务（A）已加的轮次钩子旁边追加「待办识别」触发。
- `internal/router/routes_workbench.go` — 挂待办路由。
- `internal/container/container.go` — 提供仓储/服务/handler、接调度。
- `frontend/src/workbench/editor/database-session.ts` / 视图宿主 — 暴露「拉候选/拉更新并应用」入口。

---

### Task 1: 推送桥 `im.PushService`（B、C 共用）

**Files:**
- Create: `internal/im/push.go`
- Test: `internal/im/push_test.go`

**Interfaces:**
- Consumes: `interfaces.IMBindingRepository`（A）、`*im.Service` 的通道/适配器注册表、`Adapter.SendReply`。
- Produces:
  - `type PushService struct{...}`
  - `NewPushService(bindings interfaces.IMBindingRepository, ch channelsLoader, factories map[string]AdapterFactory) *PushService`
  - `PushText(ctx context.Context, tenantID uint64, platform, imUserID, text string) error`
- 复用 `Adapter` 的 `SendReply(ctx, *IncomingMessage, *ReplyMessage)`，构造合成 `IncomingMessage{Platform, UserID, Content:""}`、`Extra` 为空（微信不需 context_token）。

> 通道加载：`*im.Service` 已有 `channels map[string]*channelState` 与按平台取适配器的能力（见 `internal/im/service.go`）。为避免耦合，`PushService` 通过一个窄接口拿「给定 tenant+platform 的一个可用通道及其适配器」：`type channelsLoader interface { ChannelAdapter(ctx, tenantID uint64, platform string) (adapter Adapter, ok bool) }`，由 `im.Service` 实现（新增方法）。
- 错误：`SendReply` 返回含 `-14`/`session timeout` 视为 token 过期，返回 `im.ErrWeChatTokenExpired` 供上层通知管理员。

- [ ] **Step 1: 在 `internal/im/service.go` 增加通道解析方法**

```go
// ChannelAdapter returns a live adapter for one (tenant, platform) channel, if any.
func (s *Service) ChannelAdapter(_ context.Context, tenantID uint64, platform string) (Adapter, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, st := range s.channels {
		if st == nil || st.channel == nil { continue }
		if st.channel.TenantID == tenantID && string(st.channel.Platform) == platform && st.adapter != nil {
			return st.adapter, true
		}
	}
	return nil, false
}
```

（`st.channel`/`st.adapter` 字段名以 `internal/im/service.go` 的 `channelState` 实际定义为准；`grep -n "type channelState" internal/im/service.go` 核对后改用真实字段。）

- [ ] **Step 2: 写失败测试（用桩 adapter 记录发送）**

```go
package im

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type stubAdapter struct{ sent []string }

func (s *stubAdapter) Platform() Platform { return PlatformWeChat }
func (s *stubAdapter) SendReply(_ context.Context, _ *IncomingMessage, r *ReplyMessage) error {
	s.sent = append(s.sent, r.Content)
	return nil
}
func (s *stubAdapter) VerifyCallback(*gin.Context) error                    { return nil }
func (s *stubAdapter) ParseCallback(*gin.Context) (*IncomingMessage, error) { return nil, nil }
func (s *stubAdapter) HandleURLVerification(*gin.Context) bool              { return false }

type stubChannels struct{ a Adapter; ok bool }
func (c stubChannels) ChannelAdapter(context.Context, uint64, string) (Adapter, bool) { return c.a, c.ok }

func TestPushTextSendsToBoundUser(t *testing.T) {
	repo := newFakeRepo()
	_ = repo.CreateBinding(context.Background(), &types.IMUserBinding{
		ID: "b1", TenantID: 1, Platform: "wechat", IMUserID: "wx-1", UserID: "u1",
		Status: types.IMBindingStatusActive,
	})
	a := &stubAdapter{}
	ps := NewPushService(repo, stubChannels{a: a, ok: true})
	require.NoError(t, ps.PushText(context.Background(), 1, "wechat", "wx-1", "hello"))
	require.Equal(t, []string{"hello"}, a.sent)
}

func TestPushTextNoBindingNoSend(t *testing.T) {
	a := &stubAdapter{}
	ps := NewPushService(newFakeRepo(), stubChannels{a: a, ok: true})
	require.NoError(t, ps.PushText(context.Background(), 1, "wechat", "wx-9", "x"))
	require.Empty(t, a.sent)
}
```

> `newFakeRepo` 复用 A 的 Task 3 测试桩（同包 `im`）。

- [ ] **Step 3: 写实现 `internal/im/push.go`**

```go
package im

import (
	"context"
	"errors"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

var ErrWeChatTokenExpired = errors.New("im push: bot token expired")

type channelsLoader interface {
	ChannelAdapter(ctx context.Context, tenantID uint64, platform string) (Adapter, bool)
}

type PushService struct {
	bindings  interfaces.IMBindingRepository
	channels  channelsLoader
}

func NewPushService(b interfaces.IMBindingRepository, ch channelsLoader) *PushService {
	return &PushService{bindings: b, channels: ch}
}

// PushText sends a proactive text to a bound IM user. No-op when unbound.
func (s *PushService) PushText(ctx context.Context, tenantID uint64, platform, imUserID, text string) error {
	b, err := s.bindings.FindActiveBinding(ctx, tenantID, platform, imUserID)
	if err != nil || b == nil {
		return err
	}
	adapter, ok := s.channels.ChannelAdapter(ctx, tenantID, platform)
	if !ok || adapter == nil {
		return nil
	}
	incoming := &IncomingMessage{Platform: Platform(platform), UserID: imUserID}
	if err := adapter.SendReply(ctx, incoming, &ReplyMessage{Content: text, IsFinal: true}); err != nil {
		if strings.Contains(err.Error(), "session timeout") || strings.Contains(err.Error(), "-14") {
			return ErrWeChatTokenExpired
		}
		return err
	}
	return nil
}
```

- [ ] **Step 4: 跑测试**

Run: `go test ./internal/im/ -run TestPushText -count=1`
Expected: PASS。

- [ ] **Step 5: Commit**

```bash
git add internal/im/push.go internal/im/push_test.go internal/im/service.go
git commit -m "feat(im): 服务端→IM 推送桥 PushService"
```

---

### Task 2: 三表模型与迁移（候选 / 镜像 / 更新）

**Files:**
- Create: `internal/types/workbench_todo.go`
- Create: `migrations/versioned/000188_workbench_todo.up.sql` + `.down.sql`
- Create: `migrations/sqlite/000087_workbench_todo.up.sql` + `.down.sql`

**Interfaces:**
- Produces：`types.WorkbenchTodoCandidate`、`types.WorkbenchTodoMirror`、`types.WorkbenchTodoUpdate`，及状态常量 `WorkbenchTodoPending="pending"`、`WorkbenchTodoConsumed="consumed"`、`WorkbenchTodoApplied="applied"`、`WorkbenchTodoDismissed="dismissed"`。

- [ ] **Step 1: 确认迁移号空位**

Run: `ls migrations/versioned | tail -2; ls migrations/sqlite | tail -2`
Expected: 最大 `000187`/`000086`。若占用则顺延并同步任务内所有文件名。

- [ ] **Step 2: 写模型**

```go
package types

import "time"

const (
	WorkbenchTodoPending   = "pending"
	WorkbenchTodoConsumed  = "consumed"
	WorkbenchTodoApplied   = "applied"
	WorkbenchTodoDismissed = "dismissed"
)

// WorkbenchTodoCandidate 是从 IM 对话识别出的待确认 To-do（存合规补丁）。
type WorkbenchTodoCandidate struct {
	ID                 string    `json:"id"                  gorm:"type:varchar(36);primaryKey"`
	TenantID           uint64    `json:"tenant_id"           gorm:"not null;index:idx_wb_todo_candidate,priority:1"`
	OwnerID            string    `json:"owner_id"            gorm:"type:varchar(36);not null;index:idx_wb_todo_candidate,priority:2"`
	SourcePlatform     string    `json:"source_platform"     gorm:"type:varchar(20);not null"`
	SourceConversation string    `json:"source_conversation" gorm:"type:varchar(64);not null;default:''"`
	ItemID             string    `json:"item_id"             gorm:"type:varchar(36);not null"`
	RawText            string    `json:"raw_text"            gorm:"type:text;not null;default:''"`
	PatchJSON          JSON      `json:"patch_json"          gorm:"type:jsonb;not null"`
	Confidence         float64   `json:"confidence"          gorm:"not null;default:0"`
	Status             string    `json:"status"              gorm:"type:varchar(16);not null;default:'pending';index:idx_wb_todo_candidate,priority:3"`
	CreatedAt          time.Time `json:"created_at"`
	ConsumedAt         *time.Time `json:"consumed_at"`
}

func (WorkbenchTodoCandidate) TableName() string { return "workbench_todo_candidates" }

// WorkbenchTodoMirror 是提醒用的结构化镜像（前端「同步到提醒」上报）。
type WorkbenchTodoMirror struct {
	ID            string    `json:"id"             gorm:"type:varchar(36);primaryKey"`
	TenantID      uint64    `json:"tenant_id"      gorm:"not null;index:idx_wb_todo_mirror_due,priority:1"`
	OwnerID       string    `json:"owner_id"       gorm:"type:varchar(36);not null;index:idx_wb_todo_mirror_due,priority:2"`
	ItemID        string    `json:"item_id"        gorm:"type:varchar(36);not null"`
	RowID         string    `json:"row_id"         gorm:"type:varchar(36);not null"`
	Title         string    `json:"title"          gorm:"type:text;not null"`
	Status        string    `json:"status"         gorm:"type:varchar(32);not null;default:''"`
	Priority      string    `json:"priority"       gorm:"type:varchar(16);not null;default:''"`
	DueDate       string    `json:"due_date"       gorm:"type:varchar(16);not null;default:''"`
	RemindAt      time.Time `json:"remind_at"      gorm:"not null;index:idx_wb_todo_mirror_due,priority:3"`
	RemindersSent int       `json:"reminders_sent" gorm:"not null;default:0"`
	SyncedAt      time.Time `json:"synced_at"`
}

func (WorkbenchTodoMirror) TableName() string { return "workbench_todo_mirror" }

// WorkbenchTodoUpdate 是待前端应用的变更补丁（set_cell）。
type WorkbenchTodoUpdate struct {
	ID        string     `json:"id"         gorm:"type:varchar(36);primaryKey"`
	TenantID  uint64     `json:"tenant_id"  gorm:"not null;index"`
	OwnerID   string     `json:"owner_id"   gorm:"type:varchar(36);not null;index"`
	ItemID    string     `json:"item_id"    gorm:"type:varchar(36);not null"`
	RowID     string     `json:"row_id"     gorm:"type:varchar(36);not null"`
	PatchJSON JSON       `json:"patch_json" gorm:"type:jsonb;not null"`
	Status    string     `json:"status"     gorm:"type:varchar(16);not null;default:'pending'"`
	CreatedAt time.Time  `json:"created_at"`
	AppliedAt *time.Time `json:"applied_at"`
}

func (WorkbenchTodoUpdate) TableName() string { return "workbench_todo_updates" }
```

> `JSON` 是仓库已有的自定义 JSON 列类型（`grep -rn "type JSON " internal/types` 核对；若名称不同，替换为实际类型）。

- [ ] **Step 3: 写 Postgres 迁移 `.up.sql`**

```sql
-- Migration: 000188_workbench_todo
-- Description: IM 待办：候选 / 提醒镜像 / 待应用变更（服务端不解析 Y.Doc）。

CREATE TABLE IF NOT EXISTS workbench_todo_candidates (
    id varchar(36) PRIMARY KEY, tenant_id bigint NOT NULL, owner_id varchar(36) NOT NULL,
    source_platform varchar(20) NOT NULL, source_conversation varchar(64) NOT NULL DEFAULT '',
    item_id varchar(36) NOT NULL, raw_text text NOT NULL DEFAULT '',
    patch_json jsonb NOT NULL, confidence double precision NOT NULL DEFAULT 0,
    status varchar(16) NOT NULL DEFAULT 'pending',
    created_at timestamp with time zone NOT NULL DEFAULT now(), consumed_at timestamp with time zone
);
CREATE INDEX IF NOT EXISTS idx_wb_todo_candidate ON workbench_todo_candidates (tenant_id, owner_id, status);

CREATE TABLE IF NOT EXISTS workbench_todo_mirror (
    id varchar(36) PRIMARY KEY, tenant_id bigint NOT NULL, owner_id varchar(36) NOT NULL,
    item_id varchar(36) NOT NULL, row_id varchar(36) NOT NULL, title text NOT NULL,
    status varchar(32) NOT NULL DEFAULT '', priority varchar(16) NOT NULL DEFAULT '',
    due_date varchar(16) NOT NULL DEFAULT '', remind_at timestamp with time zone NOT NULL,
    reminders_sent int NOT NULL DEFAULT 0, synced_at timestamp with time zone NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS idx_wb_todo_mirror_due ON workbench_todo_mirror (tenant_id, owner_id, remind_at);
CREATE UNIQUE INDEX IF NOT EXISTS uniq_wb_todo_mirror_row ON workbench_todo_mirror (tenant_id, owner_id, item_id, row_id);

CREATE TABLE IF NOT EXISTS workbench_todo_updates (
    id varchar(36) PRIMARY KEY, tenant_id bigint NOT NULL, owner_id varchar(36) NOT NULL,
    item_id varchar(36) NOT NULL, row_id varchar(36) NOT NULL,
    patch_json jsonb NOT NULL, status varchar(16) NOT NULL DEFAULT 'pending',
    created_at timestamp with time zone NOT NULL DEFAULT now(), applied_at timestamp with time zone
);
CREATE INDEX IF NOT EXISTS idx_wb_todo_update ON workbench_todo_updates (tenant_id, owner_id, status);
```

`.down.sql`：

```sql
DROP TABLE IF EXISTS workbench_todo_updates;
DROP TABLE IF EXISTS workbench_todo_mirror;
DROP TABLE IF EXISTS workbench_todo_candidates;
```

- [ ] **Step 4: 写 SQLite 迁移 `.up.sql`**（同结构，`jsonb→TEXT`、`timestamp with time zone→datetime`、`double precision→REAL`）

```sql
-- Migration: 000087_workbench_todo（PostgreSQL 000188 的 SQLite 对应）
CREATE TABLE IF NOT EXISTS workbench_todo_candidates (
    id varchar(36) PRIMARY KEY, tenant_id integer NOT NULL, owner_id varchar(36) NOT NULL,
    source_platform varchar(20) NOT NULL, source_conversation varchar(64) NOT NULL DEFAULT '',
    item_id varchar(36) NOT NULL, raw_text text NOT NULL DEFAULT '',
    patch_json TEXT NOT NULL, confidence REAL NOT NULL DEFAULT 0,
    status varchar(16) NOT NULL DEFAULT 'pending',
    created_at datetime NOT NULL, consumed_at datetime
);
CREATE INDEX IF NOT EXISTS idx_wb_todo_candidate ON workbench_todo_candidates (tenant_id, owner_id, status);
CREATE TABLE IF NOT EXISTS workbench_todo_mirror (
    id varchar(36) PRIMARY KEY, tenant_id integer NOT NULL, owner_id varchar(36) NOT NULL,
    item_id varchar(36) NOT NULL, row_id varchar(36) NOT NULL, title text NOT NULL,
    status varchar(32) NOT NULL DEFAULT '', priority varchar(16) NOT NULL DEFAULT '',
    due_date varchar(16) NOT NULL DEFAULT '', remind_at datetime NOT NULL,
    reminders_sent int NOT NULL DEFAULT 0, synced_at datetime NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_wb_todo_mirror_due ON workbench_todo_mirror (tenant_id, owner_id, remind_at);
CREATE UNIQUE INDEX IF NOT EXISTS uniq_wb_todo_mirror_row ON workbench_todo_mirror (tenant_id, owner_id, item_id, row_id);
CREATE TABLE IF NOT EXISTS workbench_todo_updates (
    id varchar(36) PRIMARY KEY, tenant_id integer NOT NULL, owner_id varchar(36) NOT NULL,
    item_id varchar(36) NOT NULL, row_id varchar(36) NOT NULL,
    patch_json TEXT NOT NULL, status varchar(16) NOT NULL DEFAULT 'pending',
    created_at datetime NOT NULL, applied_at datetime
);
CREATE INDEX IF NOT EXISTS idx_wb_todo_update ON workbench_todo_updates (tenant_id, owner_id, status);
```

`.down.sql` 同 Postgres。

- [ ] **Step 5: 迁移测试**

Run: `go test ./internal/database/ -run TestMigrationVersions -count=1`
Expected: PASS。

- [ ] **Step 6: Commit**

```bash
git add internal/types/workbench_todo.go migrations/versioned/000188_workbench_todo.up.sql migrations/versioned/000188_workbench_todo.down.sql migrations/sqlite/000087_workbench_todo.up.sql migrations/sqlite/000087_workbench_todo.down.sql
git commit -m "feat(workbench): IM 待办三表模型与双库迁移"
```

---

### Task 3: 待办仓储与接口

**Files:**
- Create: `internal/types/interfaces/workbench_todo.go`
- Create: `internal/application/repository/workbench_todo.go`
- Test: `internal/application/repository/workbench_todo_test.go`

**Interfaces:**
- Produces：`interfaces.WorkbenchTodoRepository`；`repository.NewWorkbenchTodoRepository(db) interfaces.WorkbenchTodoRepository`。

- [ ] **Step 1: 接口**

```go
package interfaces

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

type WorkbenchTodoRepository interface {
	CreateCandidate(ctx context.Context, c *types.WorkbenchTodoCandidate) error
	ListCandidates(ctx context.Context, tenantID uint64, ownerID string, status string, limit int) ([]*types.WorkbenchTodoCandidate, error)
	MarkCandidate(ctx context.Context, id, status string, at time.Time) error

	UpsertMirror(ctx context.Context, m *types.WorkbenchTodoMirror) error
	DueMirrors(ctx context.Context, now time.Time, limit int) ([]*types.WorkbenchTodoMirror, error)
	BumpRemindersSent(ctx context.Context, id string) error
	UpdateMirrorStatus(ctx context.Context, tenantID uint64, ownerID, itemID, rowID, status string) error

	CreateUpdate(ctx context.Context, u *types.WorkbenchTodoUpdate) error
	ListUpdates(ctx context.Context, tenantID uint64, ownerID, itemID, status string) ([]*types.WorkbenchTodoUpdate, error)
	MarkUpdate(ctx context.Context, id, status string, at time.Time) error
}
```

- [ ] **Step 2: 实现**（薄 GORM 封装）
  - `CreateCandidate/ListCandidates/MarkCandidate`：按 `(tenant_id, owner_id, status)`。
  - `UpsertMirror`：Postgres/SQLite 均可先 `WHERE (tenant,owner,item,row)` 查，存在则 `Updates`，否则 `Create`（避免依赖 ON CONFLICT 方言差异）。
  - `DueMirrors`：`WHERE remind_at <= now AND reminders_sent < 3 ORDER BY remind_at LIMIT n`。
  - `BumpRemindersSent`：`UpdateColumn("reminders_sent", gorm.Expr("reminders_sent + 1"))`。
  - `UpdateMirrorStatus`：按 `(tenant,owner,item,row)` 更新 `status`。
  - `CreateUpdate/ListUpdates/MarkUpdate`：按 `(tenant,owner,item,status)`。

- [ ] **Step 3: 仓储测试**（`newWorkbenchTodoTestDB` 参照 A 的 migrations 建库方式）

覆盖：
- 候选：建→按 pending 列出→标记 consumed 后不在 pending 列表。
- 镜像：建→`DueMirrors` 命中→`BumpRemindersSent` 后计数增 1；`UpdateMirrorStatus` 后 status 变。
- 更新：建→列出→标记 applied 后不在 pending。

- [ ] **Step 4: 跑测试**

Run: `go test ./internal/application/repository/ -run TestWorkbenchTodoRepo -count=1`
Expected: PASS。

- [ ] **Step 5: Commit**

```bash
git add internal/types/interfaces/workbench_todo.go internal/application/repository/workbench_todo.go internal/application/repository/workbench_todo_test.go
git commit -m "feat(workbench): 待办仓储与接口"
```

---

### Task 4: IM 待办识别（产生候选）

**Files:**
- Create: `internal/application/service/workbench/todo_identify.go`
- Test: `internal/application/service/workbench/todo_identify_test.go`

**Interfaces:**
- Consumes：`WorkbenchTodoRepository`、`AIService` 的模型解析（参照 `ai_items.go` 的 `resolveWorkbenchAgent`/`chatModelFor`）。
- Produces：`func (s *AIService) IdentifyIMTodo(ctx context.Context, req IdentifyIMTodoRequest) (*WorkbenchTodoCandidate, error)`；`IdentifyIMTodoRequest{ItemID, TurnText, AgentID string}`。
- 产出合规补丁：`{"ops":[{"op":"add_row","title":"<待办标题>","cells":{"wb-col-origin":"<AI识别选项值>"}}]}`，`Confidence` 来自模型。

- [ ] **Step 1: 写失败测试**（复用 `ai_database_test.go` 的 `newInlineService(&fakeModels{model:&fakeChat{chunks:[]string{...}}})` 范式注入固定 JSON 输出，参照 `TestDatabasePatch_*`）

```go
func TestIdentifyIMTodoBuildsCandidate(t *testing.T) {
	// 假模型返回 {"is_todo":true,"title":"交报表","confidence":0.9}
	// 断言：返回候选 PatchJSON 含 add_row，Confidence≈0.9，Status=pending
}
func TestIdentifyIMTodoRejectsLowConfidence(t *testing.T) {
	// 模型返回 confidence 0.2 → 返回 (nil,nil)
}
func TestIdentifyIMTodoNotATodo(t *testing.T) {
	// {"is_todo":false} → (nil,nil)
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/application/service/workbench/ -run TestIdentifyIMTodo -count=1`
Expected: FAIL（未定义）。

- [ ] **Step 3: 写实现**

- prompt 三段式（role/format/anti-injection），沿用 `ai_items.go` 的「内容即数据」措辞。
- 输出 JSON：`{"is_todo":bool,"title":string,"confidence":number}`；温度 0.1。
- 阈值：`confidence < 0.6` 或 `!is_todo` → 返回 `(nil,nil)`。
- 组装补丁：`WorkbenchAIDatabasePatchOp{Op:"add_row", Title: title}`，`cells` 写 `wb-col-origin`=AI 识别选项值（`wb-src-ai` 对应显示值由前端映射；服务端只写选项 id）。
- 用 `json.Marshal` 存 `types.JSON`，`CreateCandidate` 落库，`Status=WorkbenchTodoPending`。

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./internal/application/service/workbench/ -run TestIdentifyIMTodo -count=1`
Expected: PASS。

- [ ] **Step 5: Commit**

```bash
git add internal/application/service/workbench/todo_identify.go internal/application/service/workbench/todo_identify_test.go
git commit -m "feat(workbench): IM 待办识别生成候选"
```

---

### Task 5: 对话后触发识别（接在 A 的轮次钩子旁）

**Files:**
- Modify: `internal/im/service.go`（`runQA` 收尾处，与 A 的记忆抽取调用并列）
- Modify: `internal/im/service.go`（`Service` 加 `todoIdent interface{ IdentifyIMTodo(...) }` 字段与 setter）
- Test: `internal/im/todo_trigger_test.go`

**Interfaces:**
- Consumes：`IdentifyIMTodo`（Task 4）以窄接口注入，避免 `im` 依赖 `workbench` 包。
- Produces：绑定用户每轮结束且识别为待办时，落候选并即时回一句「记下了」。

- [ ] **Step 1: 窄接口 + setter**

```go
// in im.Service
type imTodoIdentifier interface {
	IdentifyIMTodo(ctx context.Context, tenantID uint64, ownerID, itemID, agentID, turnText string) (created bool, err error)
}
func (s *Service) WithTodoIdentifier(t imTodoIdentifier) *Service { s.todoIdentifier = t; return s }
```

> `workbench.AIService` 增加一个满足此窄接口的包装方法（把 `IdentifyIMTodo` 的返回从候选改判为 `created bool`），以适配 `im` 包。

- [ ] **Step 2: 写失败测试**（桩识别器记录调用）

```go
type recTodo struct{ called int; created bool }
func (r *recTodo) IdentifyIMTodo(context.Context, uint64, string, string, string, string) (bool, error) {
	r.called++; return r.created, nil
}
func TestTodoTriggerBoundInvokesIdentifier(t *testing.T) {
	rec := &recTodo{created: true}
	s := &Service{todoIdentifier: rec}
	s.triggerTodoIdentify(context.Background(), true, 1, "u1", "item1", "agent1", "提醒我交报表")
	if rec.called != 1 { t.Fatalf("want 1, got %d", rec.called) }
}
func TestTodoTriggerUnboundSkips(t *testing.T) {
	rec := &recTodo{}
	s := &Service{todoIdentifier: rec}
	s.triggerTodoIdentify(context.Background(), false, 1, "u1", "item1", "agent1", "x")
	if rec.called != 0 { t.Fatalf("unbound must skip") }
}
```

- [ ] **Step 3: 实现 `triggerTodoIdentify`**

```go
func (s *Service) triggerTodoIdentify(ctx context.Context, bound bool, tenantID uint64, ownerID, itemID, agentID, text string) {
	if !bound || s.todoIdentifier == nil { return }
	go func() {
		// 异步，回复不阻塞；失败只记日志
		_, _ = s.todoIdentifier.IdentifyIMTodo(context.WithoutCancel(ctx), tenantID, ownerID, itemID, agentID, text)
	}()
}
```

- [ ] **Step 4: 在 `runQA` 收尾调用**（与 A 的 `scheduleMemoryForBoundUser` 同处，`bound` 判定一致；`ownerID` 取真实用户，`itemID` 取该用户 To-do 数据库条目，若未配置则跳过——To-do 条目定位见 Task 9 的前端「启用提醒」时回填）

- [ ] **Step 5: 测试 + 提交**

Run: `go test ./internal/im/ -run TestTodoTrigger -count=1`
Expected: PASS。

```bash
git add internal/im/service.go internal/im/todo_trigger_test.go
git commit -m "feat(im): 对话后异步触发待办识别"
```

---

### Task 6: 提醒调度

**Files:**
- Create: `internal/application/service/workbench/todo_reminder.go`
- Test: `internal/application/service/workbench/todo_reminder_test.go`

**Interfaces:**
- Consumes：`WorkbenchTodoRepository.DueMirrors/BumpRemindersSent`、`im.PushService.PushText`（窄接口 `TodoPusher interface{ PushText(ctx, tenantID, platform, imUserID, text string) error }`）、`interfaces.IMBindingRepository`（找该 owner 的 active 绑定以获得 `platform/imUserID`）。
- Produces：`func (s *AIService) RunTodoReminders(ctx context.Context, now time.Time) error`，扫描到期镜像并推送。

- [ ] **Step 1: 写失败测试**

```go
func TestRunTodoRemindersPushesDue(t *testing.T) {
	// 镜像 due，绑定存在 → 推送 1 次，reminders_sent 变 1
}
func TestRunTodoRemindersSkipsDone(t *testing.T) {
	// 镜像 status=done 或未到期 → 不推
}
func TestRunTodoRemindersNoBindingSkips(t *testing.T) {
	// owner 无 active 绑定 → 不推，不计数
}
```

- [ ] **Step 2-4: TDD 实现**
  1. `DueMirrors(now, batch)` 取批。
  2. 对每条：查 `owner` 在该租户的 active 绑定（`FindActiveBinding` 需要一个「按 user 反查」的方法——若 `IMBindingRepository` 无此方法，在 Task 3 的接口补 `FindActiveBindingByUser(ctx, tenantID, userID) (*types.IMUserBinding, error)` 并实现）。
  3. 有绑定 → `PushText(text=fmt.Sprintf("⏰ 待办提醒：%s（截止 %s）", title, due))`，成功后 `BumpRemindersSent`。
  4. 推送失败(`ErrWeChatTokenExpired`) → 记日志、给管理员站内通知（调用现有 `NotificationService`），本条不计数以便重试。

- [ ] **Step 5: 调度接线**

在自动化调度器或 `internal/container/background.go` 里注册一个周期任务（每 5 分钟）调 `RunTodoReminders`；参照现有 `automation_scheduler` 的注册方式。

- [ ] **Step 6: 运行 + 提交**

Run: `go test ./internal/application/service/workbench/ -run TestRunTodoReminders -count=1`
Expected: PASS。

```bash
git add internal/application/service/workbench/todo_reminder.go internal/application/service/workbench/todo_reminder_test.go internal/container/background.go
git commit -m "feat(workbench): 待办到期提醒调度"
```

---

### Task 7: 反馈改状态（生成待应用变更）

**Files:**
- Create: `internal/application/service/workbench/todo_feedback.go`
- Test: `internal/application/service/workbench/todo_feedback_test.go`

**Interfaces:**
- Consumes：模型、`WorkbenchTodoRepository`（`ListCandidates` 邻近新增 `FindOpenMirrors` 按 owner 取未完成镜像用于定位）、`UpdateMirrorStatus`、`CreateUpdate`。
- Produces：`func (s *AIService) HandleTodoFeedback(ctx context.Context, req TodoFeedbackRequest) (FeedbackResult, error)`；`TodoFeedbackRequest{OwnerID, TenantID, Text string}`；`FeedbackResult{Applied bool, MatchedTitle, AskClarify string}`。

- [ ] **Step 1: 写失败测试**
  - 「交报表了」→ 匹配镜像「交报表」→ 生成 `set_cell(wb-col-status=done)` 更新 + `UpdateMirrorStatus(done)`，`Applied=true`。
  - 「推迟到下周」→ 生成 `set_cell(wb-col-date=<新日期>)`。
  - 歧义（匹配多条）→ `AskClarify` 非空、不落更新。

- [ ] **Step 2-4: TDD 实现**
  - 取该 owner 未完成镜像，拼进 prompt 让模型在候选中选一条并给出新状态/日期；模型输出：`{"match_row_id":..,"action":"done|cancel|reschedule","new_date":".."}`。
  - 生成 `WorkbenchAIDatabasePatchOp{Op:"set_cell", Column:"wb-col-status"|"wb-col-date", Value:...}`（注意 `set_cell` 需要 row_id；镜像有 `row_id`）。
  - 落 `WorkbenchTodoUpdate`，并 `UpdateMirrorStatus` 以停发提醒。

- [ ] **Step 5: 接入 IM**：在 `triggerTodoIdentify` 的相邻位置增加「若是绑定用户且消息疑似反馈，调 `HandleTodoFeedback`」；或在 `handleBindingText` 同级增加识别钩子（只对绑定用户）。

- [ ] **Step 6: 运行 + 提交**

Run: `go test ./internal/application/service/workbench/ -run TestTodoFeedback -count=1`
Expected: PASS。

```bash
git add internal/application/service/workbench/todo_feedback.go internal/application/service/workbench/todo_feedback_test.go internal/im/service.go
git commit -m "feat(workbench): 待办反馈改状态生成待应用变更"
```

---

### Task 8: 待办 HTTP 接口（候选确认 / 同步 / 拉更新）

**Files:**
- Create: `internal/handler/workbench_todo.go`
- Create: `internal/router/routes_workbench_todo.go`
- Modify: `internal/router/routes_workbench.go`（在 `/workbench` 组内挂载）
- Test: `internal/handler/workbench_todo_test.go`

**Interfaces（HTTP）**
- `GET /api/v1/workbench/todo/candidates` → `{ items:[{id,item_id,title,confidence,created_at}] }`（仅本人 pending）
- `POST /api/v1/workbench/todo/candidates/:id/consume` → 标记 consumed（前端已应用补丁后调用）
- `POST /api/v1/workbench/todo/candidates/:id/dismiss` → 标记 dismissed
- `POST /api/v1/workbench/todo/mirror`（body: `{item_id,rows:[{row_id,title,status,priority,due_date,remind_at}]}`）→ 同步到提醒（Upsert）
- `GET /api/v1/workbench/todo/updates?item_id=` → pending 更新（前端应用后调下条）
- `POST /api/v1/workbench/todo/updates/:id/applied` → 标记 applied

- [ ] **Step 1: handler**：所有方法用 `callerScope`（`internal/application/service/workbench/service.go`）取 `(tenantID, ownerID)`，不走 admin、只作用本人。通过 `*workbench.AIService` 或仓储服务暴露上述动作（在 `workbench` 包加薄方法 `ListTodoCandidates/MarkTodoCandidate/SyncTodoMirror/ListTodoUpdates/MarkTodoUpdate`，复用仓储）。

- [ ] **Step 2: 路由（Viewer 即可，个人资源）**

```go
func RegisterWorkbenchTodoRoutes(r *gin.RouterGroup, h *handler.WorkbenchTodoHandler, g *rbacGuards) {
	grp := r.Group("/workbench/todo")
	grp.GET("/candidates", g.Viewer(), h.ListCandidates)
	grp.POST("/candidates/:id/consume", g.Viewer(), h.ConsumeCandidate)
	grp.POST("/candidates/:id/dismiss", g.Viewer(), h.DismissCandidate)
	grp.POST("/mirror", g.Viewer(), h.SyncMirror)
	grp.GET("/updates", g.Viewer(), h.ListUpdates)
	grp.POST("/updates/:id/applied", g.Viewer(), h.MarkUpdateApplied)
}
```

- [ ] **Step 3: handler 测试**：缺 tenant→401；正常列出返回本人数据；跨用户 id 不泄漏（`callerScope` 天然隔离）。

- [ ] **Step 4: 运行 + 提交**

Run: `go test ./internal/handler/ -run TestWorkbenchTodoHandler -count=1`
Expected: PASS。

```bash
git add internal/handler/workbench_todo.go internal/handler/workbench_todo_test.go internal/router/routes_workbench_todo.go internal/router/routes_workbench.go
git commit -m "feat(workbench): 待办候选/镜像/更新 HTTP 接口"
```

---

### Task 9: 墨匣前端（候选确认 / 同步到提醒 / 应用更新）

**Files:**
- Create: `frontend/src/api/workbench-todo.ts`
- Create: `frontend/src/workbench/todo/candidates-panel.ts`（或 `.vue`）
- Create: `frontend/src/workbench/todo/reminder-sync.ts`
- Modify: `frontend/src/workbench/editor/database-session.ts` 或 To-do 视图宿主，暴露「拉候选/拉更新并 apply」

**Interfaces**
- 复用 `applyDatabasePatch`（`frontend/src/workbench/editor/database-ai.ts`，`allowOverwrite:false`）。
- 候选应用：把候选的 `patch_json.ops` 交给 `applyDatabasePatch`，成功后 `POST .../consume`。
- 更新应用：拉 `GET .../updates?item_id`，逐条 apply，成功后 `POST .../applied`。
- 同步到提醒：读取当前 To-do 数据库行（`DatabaseBlockDataSource` 的 `rows$`/`cellValueGet`），组装 `{row_id,title,status,priority,due_date,remind_at}`，`POST /mirror`。`due_date` 从 `wb-col-date` 毫秒时间戳转 `YYYY-MM-DD`；`remind_at` 默认 = 截止日 09:00。

- [ ] **Step 1-3: 实现三个前端模块 + 在 To-do 视图挂「待确认 N 条」「同步到提醒」「应用 M 条更新」入口**

- [ ] **Step 4: 手动验证**（dev server）：微信造一条候选 → 墨匣 To-do 页出现待确认 → 点击应用 → 行出现 → 前端调 consume。

- [ ] **Step 5: 提交**

```bash
git add frontend/src/api/workbench-todo.ts frontend/src/workbench/todo/ frontend/src/workbench/editor/database-session.ts
git commit -m "feat(workbench): 墨匣待办候选确认/同步/应用前端"
```

---

### Task 10: 容器接线

**Files:**
- Modify: `internal/container/container.go`、`internal/container/background.go`

- [ ] **Step 1: Provide** `repository.NewWorkbenchTodoRepository`、`im.NewPushService`（依赖 A 的 `IMBindingRepository` + `*im.Service`）、handler `NewWorkbenchTodoHandler`；给 `*im.Service` 注入 `WithPushService`（供 C 复用）与 `WithTodoIdentifier`（`workbench.AIService` 的适配器）。
- [ ] **Step 2: 注册提醒周期任务**（Task 6 Step 5）与待办路由（Task 8）。
- [ ] **Step 3: 编译 + 烟测**

Run: `go build ./... && go test ./internal/im/ ./internal/application/service/workbench/ ./internal/application/repository/ -count=1`
Expected: PASS。

- [ ] **Step 4: Commit**

```bash
git add internal/container/container.go internal/container/background.go
git commit -m "chore(workbench): 待办服务/推送桥/调度容器接线"
```

---

## 覆盖与验收检查（Self-Review）

- **Spec §3.1 ①识别**：Task 4 + Task 5 + Task 9（确认应用）。
- **Spec §3.1 ②提醒**：Task 1 推送桥 + Task 6 调度 + Task 9 同步入口。
- **Spec §3.1 ③改状态**：Task 7 + Task 9 应用。
- **Spec §4 三表**：Task 2。
- **Spec §5 推送桥**：Task 1。
- **Spec §6 并发/冲突**：Task 9 `allowOverwrite:false`；Task 3 `UpsertMirror` 幂等。
- **Spec §9 审查点**：误报→Task 4 阈值+确认；注入→Task 4 抗注入 prompt；推送降级→Task 6 token 过期分支；mirror 时序→「同步到提醒」权威再同步点。

**最终验收（手动）**
1. 未绑定用户：无候选、无提醒、无更新。
2. 绑定用户微信说「提醒我周五交报表」→ 候选入库 → 墨匣确认 → To-do 出现该行。
3. 「同步到提醒」后，到 `remind_at` 微信收到提醒（用近未来时间测试）。
4. 微信回「交了」→ 更新入库 + 镜像置 done（提醒停发）→ 墨匣打开应用后行列正确。