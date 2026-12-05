# IM SOP 助手：建事项 · 发起运行 · 进度与结果回传（子项目 C）设计方案

- 日期：2026-12-05
- 范围：微信里把想法/需求变成 SOP 事项、发起 SOP 运行、自动执行并回传进度与结果
- 前置：**子项目 A（IM 身份绑定）已上线**。绑定后 IM 请求以真实用户身份进入管线，可作为 SOP 事项创建者/运行发起者
- 共用件：**子项目 B 的 `im.PushService` 推送桥**（C 的进度回传依赖它）
- 定位：超级助手三期工程中的**子项目 C**，依赖 A 的identity地基与 B 的推送桥
- 状态：设计已确认关键技术路线，待评审后进入实施计划

---

## 0. 核心约束与已有能力

SOP 体系已高度成熟，C 主要是「把已有服务接进智能体」，而非新建流程引擎：

- **事项 CRUD**：`internal/application/service/sop/item.go` 的 `ItemService.Create/Update/UpdateStatus/Close`。
- **发起运行**：`internal/application/service/sop/run.go` 的 `RunService.Create(ctx, tenantID, userID, CreateRunInput)`——从已发布模板的快照发起，支持挂到事项，带输入校验与终态保护。
- **自动执行**：`internal/application/service/sop/engine` 的引擎按快照多节点执行，支持并行、审批、产物流转。
- **定时/触发**：`internal/application/service/sop/trigger.go` 已有 cron/interval/日周档位四种触发。
- **通知钩子**：引擎 `Deps.Notify`（`internal/application/service/sop/engine/engine.go`）在 `sop_run_finished` / `sop_run_failed` / `sop_approval` 时回调；容器里已把它接到 `NotificationService`，收件人为运行创建者（`internal/container/container.go`）。
- **MCP 工具组**：`internal/mcpserver/tools_sop.go` 已有 `sop_list_templates` / `sop_create_run` / `sop_get_run` / `sop_list_runs` / `sop_approve_node` / `sop_reject_node` / 工作区三件套——**这是 C 工具设计的直接参照**。

**关键缺口**：这些能力目前只对 Web 用户和被白名单的 MCP 端点开放，**智能体本身没有 SOP 工具**；且 operations 目录被刻意扣留给无 Web 用户（`internal/agent/operations`），IM 走 operations 是关死的。因此 C 需要新增一组**进程内直调**的 SOP 工具。

---

## 1. 目标与非目标

### 1.1 目标

1. **建事项**：微信里描述想法/需求，智能体识别后创建 SOP 事项（选项目、填标题/描述/优先级）。
2. **发起运行**：对已有事项或新需求，选择合适的已发布模板发起 SOP 运行。
3. **进度与结果回传**：运行状态变化（开始/节点推进/等待审批/成功/失败）主动推送到微信。

### 1.2 非目标（本期不做）

| 不做 | 原因 |
|---|---|
| 在微信里做复杂流程编排/编辑模板 | 设计模板是重交互，留在 Web 设计器 |
| 微信里直接审批节点（富交互） | 微信仅文本；本期审批走 Web，或文本命令做简单同意/驳回 |
| SOP 引擎本身的改造 | 引擎已完备，C 只做接入 |
| 跨租户/共享工程的 SOP 操作 | 沿用现有租户隔离，不扩大 |

---

## 2. 关键决策

| 议题 | 决策 | 说明 |
|---|---|---|
| 工具挂载方式 | 新增进程内 SOP 工具组，直调服务，不经 operations | operations 对无 Web 用户关闭；直调可复用 `RunService`/`ItemService` |
| 运行归属 | 以绑定后的真实用户为 `userID`，租户为通道租户 | A 之后已有真实身份 |
| 进度回传 | 扩展现有 `Notify` 钩子：落站内通知后，若用户有 active 绑定则同时推 IM | 复用 B 的推送桥 |
| 审批处理 | 本期：IM 收到「等待审批」提醒 → 引导去 Web 处理（不开放文本审批） | 降低误操作风险；文本审批作为后续 |
| 发起运行前的确认 | 智能体先回显「将用模板 X 对事项 Y 发起运行，确认？」，用户确认后执行 | 无人值守渠道对「有副作用」操作需二次确认 |

---

## 3. 架构

### 3.1 工具组（新增）

在智能体工具注册处（`internal/application/service/agent_service.go` 的 `CreateAgentEngine` 流程）新增一组 SOP 工具，仅在「绑定真实用户 + 通道租户有 SOP 功能」时注册：

| 工具 | 能力 | 底层 |
|---|---|---|
| `sop_list_projects` | 列出当前工作区的 SOP 项目 | `ItemService`/项目仓储 |
| `sop_list_templates` | 列出可发起的已发布模板 | 复用 MCP 工具同款查询 |
| `sop_create_item` | 创建事项 | `ItemService.Create` |
| `sop_start_run` | 从模板发起运行（可挂事项） | `RunService.Create` |
| `sop_get_run` | 查运行状态与节点进度 | `RunService.Get` + 引擎快照 |
| `sop_list_runs` | 列运行（按事项/状态） | `RunService.List` |

工具的输出结构参照 `tools_sop.go` 的 JSON 形态，便于模型理解进度。

### 3.2 数据流

```
微信「帮我把下周的产品评审排进 SOP」
  → 智能体：sop_list_projects / sop_list_templates（了解可用项）
  → 回显确认：「将在项目 P 用模板 T 创建事项并运行，确认？」
用户「确认」
  → sop_create_item + sop_start_run
  → 回执：「已创建事项 P-12 并发起运行 run-xxx」
运行中
  → 引擎 Notify(sop_run_finished/failed/approval)
  → 落站内通知 + 推送桥推微信：「运行成功/失败：<标题>」
```

### 3.3 进度回传的粒度

- **必推**：运行终态（成功/失败）、等待审批（需人工介入）。
- **可选**：开始、关键节点完成。默认只推关键节点，避免刷屏；可按用户偏好开关。
- 复用 `Notify` 已有的 `kind` 区分文案。

---

## 4. 数据模型

C 基本不需要新表，复用 SOP 既有表。仅新增一处轻量映射（若需要按 IM 推送去重）：

### 4.1 推送去重（可选）

若同一 `Notify` 可能触发多次推送，用现有站内通知的主键做幂等：推送前查 `notifications` 是否已有 `(source_type=sop, source_id=runID, kind)` 且已推标记。或直接在 `Notification` 上加 `pushed_im_at` 空列。

> 优先选「在 `notifications` 增列」而非新表——通知已按用户归集，天然是推送锚点。

---

## 5. 流程细节

### 5.1 建事项

1. 智能体从对话抽取：标题、项目、优先级、可选 due。
2. 缺项目时先 `sop_list_projects` 让用户选，或落默认项目。
3. `ItemService.Create` 成功回执事项编号（`项目号-序号`）。

### 5.2 发起运行

1. 确定（事项 or 新建、模板）：可 `sop_list_templates` 辅助选择。
2. **确认闸门**：因发起运行有副作用且可能耗时/产生产物，先回显计划，用户确认后执行。
3. `RunService.Create` 返回 `run_id`，回执。

### 5.3 进度回传

1. 引擎 `Notify` 钩子扩展：落站内通知后，调推送桥。
2. 推送桥查绑定 → 推微信；`-14` 错误走过期分支。
3. 等待审批类：文案引导「请在网页处理：<链接>」。

### 5.4 文本命令（轻量交互）

支持 `运行状态 <item>`、`运行详情 <run>` 等**只读**查询命令（对应 `sop_get_run`、`sop_list_runs`）。**停止运行等有副作用操作不在文本命令内开放**，须经智能体确认闸门（§5.2）或回 Web 处理；审批同样回 Web，避免「同意/停止」被误识别。

---

## 6. 权限与安全

- **工具仅对绑定真实用户注册**（未绑定用户看不到 SOP 工具）。
- **租户隔离**：所有直调都带通道租户 `tenantID`，跨租户 id 视为不存在（沿用 `tools_sop.go` 的租户口径）。
- **角色校验**：发起运行/建事项对应 SOP 的 Contributor 起（参照 `internal/router/routes_sop.go` 的 `run_sop`/`manage_sop` 分级），智能体侧以用户真实角色判定。
- **不开放 operations**：SOP 工具是专用直调，不经过被禁的 operations 目录。
- **幂等**：`sop_start_run` 重复确认不应重复发起——以「确认令牌」或「事项+模板短期去重」防抖。

---

## 7. 兼容与迁移

| 项 | 处理 |
|---|---|
| 未绑定用户 | 无 SOP 工具，行为同现状 |
| 现有 MCP SOP 工具 | 不受影响；C 的智能体工具与之并存，底层同服务 |
| 现有站内通知 | 加「同时推 IM」为增量，不改原通知行为 |
| 定时触发 | 不动；定时触发产生的运行同样经 `Notify` 推 IM |

---

## 8. 测试策略

### 8.1 单元

- 工具：建事项字段校验、模板选择、发起输入校验（复用 `validateRunInput`）。
- 权限：角色不足拒绝、跨租户拒绝、未绑定不注册。
- 幂等：重复确认不重复发起。

### 8.2 集成

- 端到端：微信描述需求 → 建事项 → 确认 → 发起运行 → 引擎跑完 → 微信收到成功通知。
- 失败路径：模板未发布、事项终态、输入缺失的友好报错。
- 审批：运行等待审批 → 微信收到提醒（引导 Web）。

### 8.3 回归

- 现有 Web 发起运行与 MCP 工具不受影响。

---

## 9. 需要重点审查的点

1. **副作用确认**：`sop_start_run` 会触发真实执行与产物，必须有确认闸门，禁止模型自说自话直接跑。
2. **幂等/防重**：确认令牌要一次性，避免用户连点或模糊意图导致重复运行、重复计费。
3. **角色边界**：智能体以用户真实角色判定，不能因绑定而越权；只读命令与写命令分级。
4. **推送降噪**：进度推送要克制，默认只推终态与待审批，避免把微信刷成流水日志。
5. **审批安全**：本期不放文本审批，避免「同意」被误识别为他事；审批统一回 Web。

---

## 10. 实施顺序（供 writing-plans 展开）

1. 复用 B 的推送桥（若 B 已做则直接依赖）。
2. SOP 工具组（只读：list_projects/templates/get_run/list_runs）先上，验证身份与租户。
3. 写工具（create_item/start_run）+ 确认闸门 + 幂等。
4. `Notify` 钩子扩展：站内通知 + IM 推送。
5. 文本查询/控制命令。
6. 测试与文档。

---

## 11. 与 A、B 的关系

- **依赖 A**：无绑定则无真实身份，SOP 写入无从归属。
- **依赖 B**：进度回传复用 B 的 `im.PushService`；建议两者同期建设推送桥。
- **共享原则**：B 与 C 都遵守「有副作用的操作走确认 / 队列」「推送克制」「未绑定零副作用」三条一致口径。
