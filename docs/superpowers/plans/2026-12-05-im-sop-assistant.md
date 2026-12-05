# IM SOP 助手（子项目 C）Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让微信智能体能建 SOP 事项、从已发布模板发起运行，并在运行状态变化时把进度/结果主动推送到微信。

**Architecture:** 新增一组进程内 SOP 工具（直调 `ItemService`/`RunService`，绕开对 IM 关闭的 operations 目录），仅在绑定真实用户的 IM 会话注册。进度回传复用子项目 B 的 `im.PushService`，挂在现有 SOP 引擎 `Deps.Notify` 钩子上。

**Tech Stack:** Go、Gin、GORM、Postgres/SQLite 双迁移、SOP 引擎（`internal/application/service/sop/engine`）。

**Spec:** `docs/superpowers/specs/2026-12-05-im-sop-assistant-design.md`

## Global Constraints

- 前置：子项目 A（绑定身份）与 B 的 `im.PushService` 已上线。
- 工具仅在「绑定真实用户」的会话注册；未绑定用户看不到 SOP 工具。
- 所有直调带通道租户 `tenantID`，跨租户 id 视为不存在（沿用 `internal/mcpserver/tools_sop.go` 租户口径）。
- 发起运行有副作用：必经确认闸门 + 幂等，禁止模型直接跑。
- 审批不在微信文本里做，统一回 Web（文案给链接）。
- 迁移双份：Postgres `000189_*`、SQLite `000088_*`（写前 `ls` 确认空号）；本期多半无需新表，仅在需要通知推送去重列时才建。

---

## File Structure

**新建**
- `internal/agent/tools/sop.go` — SOP 工具组（6 个工具：list_projects / list_templates / create_item / start_run / get_run / list_runs）。
- `internal/agent/tools/sop_test.go`
- `internal/application/service/sop/assistant.go` — 供工具直调的窄服务（聚合 Item/Run/Project/Template 仓储，输入校验与权限）。
- `internal/application/service/sop/assistant_test.go`
- `internal/application/service/sop/notify_im.go` — 把 `Notify` 转 IM 推送的桥（扩展容器里的 Notify 回调）。

**修改**
- `internal/application/service/agent_service.go` — 在 `CreateAgentEngine` 里，绑定用户 + 有 SOP 能力时注册 SOP 工具。
- `internal/container/container.go` — 构造 `sopassistant` 服务、装配 `Deps.Notify` 增加 IM 推送、`notifications` 增推送去重列（如需）。
- `internal/types/interfaces/notifications` / `Notification` 模型 — 若采用「推送去重列」方案则加 `pushed_im_at`。

---

### Task 1: SOP 直调服务（assistant.go）

**Files:**
- Create: `internal/application/service/sop/assistant.go`
- Test: `internal/application/service/sop/assistant_test.go`

**Interfaces:**
- Consumes：`interfaces.SopProjectRepository.ListByTenant`、`interfaces.SopTemplateRepository`（列出已发布）、`*ItemService.Create`、`*RunService.Create/Get/List`。
- Produces：`type Assistant struct{...}`、`NewAssistant(projects, templates, runs *RunService, items *ItemService) *Assistant`，方法：
  - `ListProjects(ctx, tenantID uint64) ([]ProjectBrief, error)`
  - `ListTemplates(ctx, tenantID uint64, projectID string) ([]TemplateBrief, error)`
  - `CreateItem(ctx, tenantID uint64, userID string, in CreateItemInput) (*types.SopItem, error)`
  - `StartRun(ctx, tenantID uint64, userID string, in CreateRunInput) (*types.SopRun, error)`
  - `GetRun(ctx, tenantID uint64, runID string) (*RunView, error)`
  - `ListRuns(ctx, tenantID uint64, projectID, itemID, status string, limit int) ([]RunBrief, error)`
- `ProjectBrief{ID,Name,Code}`、`TemplateBrief{ID,Name,ProjectID}`、`RunView{ID,Status,Nodes []NodeView,Artifacts int}`、`RunBrief{ID,Status,ItemID,TemplateID}`。

- [ ] **Step 1: 写失败测试**（用 `internal/application/service/sop/run_test.go`、`item_test.go` 里已有的建库与仓储桩范式；`grep -n "func newTest\|NewItemService\|NewRunService" internal/application/service/sop/*_test.go` 找到构造器）

覆盖：
- `ListProjects` 返回本租户项目、不含他租户。
- `StartRun` 对未发布模板返回 `ErrSopTemplateUnpublished`。
- `StartRun` 对终态事项返回 `ErrSopItemTerminalRun`。
- `CreateItem` 空标题返回 `ErrSopItemTitleRequired`。

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/application/service/sop/ -run TestAssistant -count=1`
Expected: FAIL（未定义）。

- [ ] **Step 3: 写实现** — 薄封装，复用现有服务与错误常量（`ErrSopTemplateUnpublished`、`ErrSopItemTerminalRun`、`ErrSopItemTitleRequired` 均已在 `run.go`/`item.go` 定义）。`ListTemplates` 过滤 `Status==SopTemplateStatusPublished`。不改任何引擎逻辑。

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./internal/application/service/sop/ -run TestAssistant -count=1`
Expected: PASS。

- [ ] **Step 5: Commit**

```bash
git add internal/application/service/sop/assistant.go internal/application/service/sop/assistant_test.go
git commit -m "feat(sop): 智能体直调的 SOP assistant 服务"
```

---

### Task 2: SOP 工具组（agent/tools/sop.go）

**Files:**
- Create: `internal/agent/tools/sop.go`
- Test: `internal/agent/tools/sop_test.go`

**Interfaces:**
- Consumes：`sop.Assistant`（Task 1），通过窄接口 `SOPAssistant interface{...}` 注入，避免 `tools` 依赖 `sop` 包细节。
- Produces：`NewSOPTools(a SOPAssistant) []*SOPTool`；工具名常量 `ToolSOPListProjects="sop_list_projects"` 等 6 个。每个工具实现 `BaseTool`（`Name/Description/Execute(json.RawMessage)`），`Execute` 从 ctx 取 `types.CallerFromContext` 的 `TenantID/UserID`（绑定用户才有真实值）。

- [ ] **Step 1: 写失败测试**

```go
package tools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

type stubSOP struct{ lastCreate CreateItemArgs }
func (s *stubSOP) ListProjects(context.Context, uint64) ([]ProjectBrief, error) { return []ProjectBrief{{ID: "p1", Name: "P"}}, nil }
func (s *stubSOP) CreateItem(_ context.Context, args CreateItemArgs) (string, error) {
	s.lastCreate = args
	return "P-1", nil
}
// ... 其余方法桩

func TestSOPCreateItemUsesCallerTenant(t *testing.T) {
	stub := &stubSOP{}
	tool := NewSOPCreateItemTool(stub)
	ctx := types.WithCaller(context.Background(), types.Caller{TenantID: 7, UserID: "u1"})
	args, _ := json.Marshal(map[string]string{"project_id": "p1", "title": "评审"})
	res, err := tool.Execute(ctx, args)
	require.NoError(t, err)
	require.True(t, res.Success)
	require.Equal(t, "p1", stub.lastCreate.ProjectID)
}
```

- [ ] **Step 2: 跑测试确认失败**

Run: `go test ./internal/agent/tools/ -run TestSOP -count=1`
Expected: FAIL。

- [ ] **Step 3: 写实现**
  - 6 个工具，描述参照 `internal/mcpserver/tools_sop.go` 的英文描述（可复用措辞）。
  - `sop_start_run` 的工具描述明确要求模型「先向用户确认再调用」；执行时若入参缺 `confirmed:true` 则返回失败提示「请先确认」——这是服务端侧确认闸门的兜底（前端/对话层确认由智能体提示词引导）。
  - 输出统一 `types.ToolResult{Success, Output: jsonString}`。

- [ ] **Step 4: 跑测试确认通过**

Run: `go test ./internal/agent/tools/ -run TestSOP -count=1`
Expected: PASS。

- [ ] **Step 5: Commit**

```bash
git add internal/agent/tools/sop.go internal/agent/tools/sop_test.go
git commit -m "feat(agent): SOP 工具组（只读 + 建事项/发起运行，带确认兜底）"
```

---

### Task 3: 按绑定+能力注册 SOP 工具

**Files:**
- Modify: `internal/application/service/agent_service.go`（`CreateAgentEngine`，在 `registerOperationTools` 附近）
- Test: `internal/application/service/agent_service_sop_test.go`

**Interfaces:**
- Consumes：`sop.Assistant`（注入 `agentService`）、`types.ActingViaFromContext`（判断是否 IM 绑定）、租户 SOP 功能开关。
- Produces：`registerSOPToolsForBoundIM(ctx, toolRegistry, config)`：仅当 `ActingVia` 以 `im:` 前缀 + 真实用户存在 + 工作区启用 SOP 时注册。

- [ ] **Step 1: 写失败测试**
  - 绑定上下文（Principal=web_user + ActingVia="im:ch"）→ 注册后 `GetTool("sop_create_item")` 成功。
  - 非绑定（ActingVia 空）→ 不注册 SOP 工具（保持现状：Web 会话仍走 operations 或直接 UI）。
  - 按租户 SOP 关闭 → 不注册。

- [ ] **Step 2-4: TDD 实现**
  - 在 `CreateAgentEngine` 里 `s.registerOperationTools(...)` 之后加 `s.registerSOPToolsForBoundIM(ctx, toolRegistry, config)`。
  - 开关：复用现有 SOP 功能标志（`workbenchFlags` 同款思路的 SOP 开关；`grep -rn "SopEnabled\|sop.*enabled\|SOP.*Enabled" internal/config internal/router` 确认真实开关名，若无则用「存在项目」作为软条件）。

- [ ] **Step 5: 跑测试 + 提交**

Run: `go test ./internal/application/service/ -run TestRegisterSOPTools -count=1`
Expected: PASS。

```bash
git add internal/application/service/agent_service.go internal/application/service/agent_service_sop_test.go
git commit -m "feat(agent): 绑定 IM 会话注册 SOP 工具"
```

---

### Task 4: 运行进度回传 IM（扩展 Notify）

**Files:**
- Create: `internal/application/service/sop/notify_im.go`
- Modify: `internal/container/container.go`（SOP 引擎 `Deps.Notify` 回调增加 IM 推送）
- Test: `internal/application/service/sop/notify_im_test.go`

**Interfaces:**
- Consumes：`im.PushService.PushText`（B）、`interfaces.IMBindingRepository.FindActiveBindingByUser`（找运行创建者的绑定）、现有 `NotificationService.Notify`。
- Produces：`func NotifyIM(ctx, pushes IPusher, bindings interfaces.IMBindingRepository, n NotifyInput)`；在现有 Notify 回调里先落站内通知，再尝试 IM 推送。

- [ ] **Step 1: 写失败测试**
  - `sop_run_finished` + 创建者有 active 绑定 → `PushText` 被调用 1 次，文案含运行标题。
  - 无绑定 → 不推。
  - `PushText` 返回 `ErrWeChatTokenExpired` → 不 panic，记日志（断言返回 nil，且触发一次管理员通知桩）。

- [ ] **Step 2-4: TDD 实现**
  - `IPusher` 窄接口：`PushText(ctx, tenantID, platform, imUserID, text string) error`。
  - 文案映射：`sop_run_finished`→「✅ 运行成功：<title>」；`sop_run_failed`→「❌ 运行失败：<title>（<body>）」；`sop_approval`→「⏳ 待审批：<title>，请在网页处理：<APP_EXTERNAL_URL>/platform/sop/runs/<id>」。
  - 仅推「必须」三类（终态 + 待审批），不推节点级细粒度（降噪，Spec §3.3）。

- [ ] **Step 5: 在容器 Notify 回调里接线**

把 `internal/container/container.go` 现有 `Notify: func(ctx, tenantID, kind, title, body, refID){ notices.Notify(...) }` 改为：先 `notices.Notify(...)`，再 `sop.NotifyIM(ctx, pushSvc, bindingRepo, NotifyInput{...})`。

- [ ] **Step 6: 运行 + 提交**

Run: `go test ./internal/application/service/sop/ -run TestNotifyIM -count=1`
Expected: PASS。

```bash
git add internal/application/service/sop/notify_im.go internal/application/service/sop/notify_im_test.go internal/container/container.go
git commit -m "feat(sop): 运行终态与待审批回传 IM"
```

---

### Task 5: 发起运行的确认与幂等

**Files:**
- Modify: `internal/agent/tools/sop.go`（`sop_start_run` 加 `confirmed` 入参与服务端幂等）
- Test: `internal/agent/tools/sop_test.go`（追加用例）

**Interfaces:**
- Consumes：`sop.Assistant.StartRun`。
- Produces：`sop_start_run` 入参 `{template_id, item_id?, confirmed bool}`；未 `confirmed` 返回失败「请先向用户确认」；`confirmed:true` 时用 `(tenant,item,template)` 短期去重（内存或 Redis，TTL 60s）防止重复发起。

- [ ] **Step 1: 追加失败测试**
  - 未 confirmed → `Success=false`，且不调 `StartRun`。
  - 已 confirmed + 60s 内同 `(item,template)` 二次调用 → 第二次返回「已在运行」且不重复建运行。

- [ ] **Step 2-4: TDD 实现**
  - 去重键 `sop:start:<tenant>:<item>:<template>`；优先用 `*im.Service` 已有 redis（Lite 无 redis 时用进程内 `sync.Map` + 时间戳）。参照 `internal/im/service.go` 的 `RedisKeyStop` 用法。

- [ ] **Step 5: 运行 + 提交**

Run: `go test ./internal/agent/tools/ -run TestSOPStartRun -count=1`
Expected: PASS。

```bash
git add internal/agent/tools/sop.go internal/agent/tools/sop_test.go
git commit -m "feat(sop): 发起运行确认闸门与短期幂等"
```

---

### Task 6: 容器接线与智能体提示词

**Files:**
- Modify: `internal/container/container.go`（提供 `sop.NewAssistant`、注入 `agentService`、`im.PushService` 给 SOP 引擎）
- Modify: 智能体系统提示/工具说明（让模型在发起前确认、审批回 Web）。若走内置智能体，改 `config/builtin_agents.yaml` 的 `allowed_tools` 或在系统提示加说明。

- [ ] **Step 1: Provide** `sop.NewAssistant(projects, templates, runSvc, itemSvc)`；在 `agentService` 依赖里加 `sopAssistant`；给 SOP 引擎 `Deps` 或 Notify 接线注入 `im.PushService`。
- [ ] **Step 2: 编译 + 烟测**

Run: `go build ./... && go test ./internal/agent/tools/ ./internal/application/service/sop/ ./internal/container/ -count=1`
Expected: PASS。

- [ ] **Step 3: Commit**

```bash
git add internal/container/container.go config/builtin_agents.yaml
git commit -m "chore(sop): assistant/推送/工具容器接线与提示词"
```

---

## 覆盖与验收检查（Self-Review）

- **Spec §3.1 工具组**：Task 2（工具）+ Task 3（注册）。
- **Spec §3.2 数据流**：Task 2 工具 → Task 5 确认 → Task 4 回传。
- **Spec §3.3 回传粒度**：Task 4 仅推终态 + 待审批。
- **Spec §4 数据模型**：无需新表（复用 notifications）；如需推送去重列，Task 4 在 `notifications` 增 `pushed_im_at`（迁移在 Task 4 内补 000189/000088）。
- **Spec §6 权限安全**：Task 3 只对绑定用户注册；Task 1/2 带租户；Task 5 确认闸门；审批回 Web（Task 4 文案）。
- **Spec §9 审查点**：副作用确认（Task 5）、幂等（Task 5）、角色边界（Task 3 绑定判定 + 租户）、推送降噪（Task 4）、审批安全（Task 4 回 Web）。

**最终验收（手动）**
1. 未绑定微信：无 SOP 工具，问「帮我建个 SOP 事项」→ 模型说明无此能力。
2. 绑定微信：「把下周产品评审排进 SOP」→ 列出项目/模板 → 回显确认 → 确认后建事项 + 发起运行 → 回执事项号与 run。
3. 运行成功/失败/待审批 → 微信收到对应推送；待审批文案带 Web 链接。
4. 重复确认同一 `(事项,模板)` → 不重复发起。
5. Web 侧 SOP 功能与 MCP SOP 工具不受影响。
