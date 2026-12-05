# IM 墨匣助手：To-do 识别 · 提醒 · 状态变更（子项目 B）设计方案

- 日期：2026-12-05
- 范围：微信里的墨匣 To-do——对话落 To-do、主动提醒、反馈后改状态
- 前置：**子项目 A（IM 身份绑定）已上线**。绑定后 IM 请求以真实用户身份进入管线，墨匣 `callerScope` 不再拒绝（`internal/application/service/workbench/service.go`）
- 探测前提：微信主动推送已验证可用（见 A 的背景说明）
- 定位：超级助手三期工程中的**子项目 B**，依赖 A 的身份地基，独立于 C
- 状态：设计已确认关键技术路线，待评审后进入实施计划

---

## 0. 核心约束（决定本方案形态）

墨匣 To-do 不是普通关系表，而是 **BlockSuite 数据库块，正文是 Y.Doc CRDT 二进制**：

- **服务端不解析 Y.Doc**（`frontend/src/workbench/editor/use-editor-session.ts` 明确写明），只存字节（`internal/application/service/workbench/content.go` 的 `GetContent`/`Save`）与一份**只读的 Markdown 投影** `text_content`（`frontend/src/workbench/editor/projection.ts`）。
- Go 侧没有任何 Yjs/CRDT 库，也没有协同同步服务端。
- 现有的数据库 AI（`DatabasePatch`）只产出**补丁 JSON**，由**前端**在浏览器里应用（`frontend/src/workbench/editor/database-ai.ts` 的 `applyDatabasePatch`）。

**结论**：服务端无法直接改 To-do 行。B 的写入必须走「服务端排队 + 前端应用」——这也是已确认的技术路线（用户决策）。

---

## 1. 目标与非目标

### 1.1 目标

1. **对话落 To-do**：微信里说「提醒我周五交报表」，系统识别为 To-do 候选，排入待确认队列，用户在墨匣打开时确认后落入 To-do 库。
2. **主动提醒**：到期/临期的 To-do，由系统按计划主动推送到微信。
3. **反馈改状态**：用户回复「报表交了」「推迟到下周」「这个不做了」，系统据此更新对应 To-do 的状态/日期。

### 1.2 非目标（本期不做）

| 不做 | 原因 |
|---|---|
| 服务端直接改 Y.Doc 写入 To-do | 见 §0，需重构存储或引入 Go 侧 CRDT，风险与成本过高 |
| 自动落库（不经用户确认） | 无人值守渠道 + AI 识别有误差，自动写会污染 To-do 库；且 B 采用队列模型本就需要一次确认 |
| 面向任意墨匣文档的通用 AI 编辑 | 范围仅限 To-do 数据库；通用文档编辑另立 |
| 提醒的富交互（在微信里直接点按钮） | 微信 iLink 仅文本；用文本命令 + 自然语言回复实现 |

---

## 2. 关键决策（已确认）

| 议题 | 决策 | 理由 |
|---|---|---|
| 写入路线 | **服务端排队 + 前端应用** | 服务端不可解析 Y.Doc；队列模型天然适配无人值守渠道需确认的语义 |
| 提醒驱动源 | **服务端自持的 To-do 镜像**（非读取 Y.Doc） | 服务端读不到行数据，必须自持一份用于提醒调度 |
| 镜像来源 | 用户在墨匣里「同步到提醒」时，前端上报结构化 To-do | 前端有完整行数据，是唯一可信来源 |
| 反馈改状态的落库 | 同样走队列，前端应用 | 与写入一致，避免服务端直改 CRDT |
| 识别触发 | 对话结束后异步识别（参考记忆 `ScheduleExtraction`） | 不阻塞回复；复用已有异步抽取范式 |

---

## 3. 架构

### 3.1 三条链路

```
① 落 To-do（识别）
   微信对话 → AgentQA 结束 → 异步抽取任务（LLM 识别「这是不是待办」）
     → 写 workbench_todo_candidates（待确认队列）
     → 微信即时回复「已记下 1 条待办，去墨匣确认」
   用户打开墨匣 → 前端拉候选 → 弹出确认 → applyDatabasePatch 写入 To-do 库
     → 回填候选 consumed

② 提醒
   墨匣「同步到提醒」→ 前端上报结构化 To-do → 写 workbench_todo_mirror
   调度器扫描 mirror 的 due/remind_at → 微信主动推送
   用户回复 → ③ 改状态

③ 反馈改状态
   微信回复「报表交了 / 推迟到 X / 不做了」
     → 识别为对某 mirror 条目的状态变更意图
     → 写 workbench_todo_updates（待应用队列）
     → 若条目在 mirror 中可定位，直接更新 mirror 状态（提醒据此停发）
     → 下次用户在墨匣打开该条目时，前端拉 updates 应用并标记 applied
```

### 3.2 复用点

- **识别**：复用记忆抽取的异步任务范式（`internal/application/service/memory/extract.go` 的 `ScheduleExtraction` + `TaskEnqueuer`）。
- **推送**：复用 A 验证过的微信 `sendmessage`（无需 `context_token`）。需新增「服务端 → IM adapter」桥（§5）。
- **补丁模型**：复用 `WorkbenchAIDatabaseRequest`/`PatchOp` 的结构与校验（`internal/types/workbench_ai_database.go`），候选里直接存合规补丁。
- **前端应用**：复用 `applyDatabasePatch`（`frontend/src/workbench/editor/database-ai.ts`）。

### 3.3 与墨匣现有 AI 的关系

现有 `DatabasePatch` 是「用户在墨匣里输入指令 → 生成补丁 → 当前页面应用」。B 的候选/更新队列是「IM 侧产生补丁 → 存库 → 用户下次进墨匣应用」。两者共用补丁格式与前端应用函数，区别只在补丁的来源与暂存方式。

---

## 4. 数据模型

### 4.1 `workbench_todo_candidates`（待确认的 To-do 候选）

| 字段 | 说明 |
|---|---|
| id, tenant_id, owner_id | 归属真实用户（A 绑定后） |
| source_platform, source_conversation | `wechat` + 来源会话，便于回溯 |
| raw_text | 原始对话片段（截断） |
| patch_json | 合规的数据库补丁（`add_row` 等），由识别模型产出并经服务端校验 |
| status | `pending` / `consumed` / `dismissed` |
| created_at, consumed_at | |

索引：`(tenant_id, owner_id, status)`。

### 4.2 `workbench_todo_mirror`（提醒用的结构化镜像）

| 字段 | 说明 |
|---|---|
| id, tenant_id, owner_id | |
| item_id, row_id | 对应墨匣数据库条目与行 id（前端同步时提供） |
| title, status, priority | 结构化的行数据 |
| due_date, remind_at | 截止 / 提醒时间 |
| reminders_sent | 已发提醒计数（防重复） |
| synced_at | 最近同步时间 |

索引：`(tenant_id, owner_id, remind_at)` 供调度扫描。

### 4.3 `workbench_todo_updates`（待应用的变更）

| 字段 | 说明 |
|---|---|
| id, tenant_id, owner_id | |
| item_id, row_id | 目标行 |
| patch_json | `set_cell` 类补丁（改状态/日期） |
| status | `pending` / `applied` / `dismissed` |
| created_at, applied_at | |

---

## 5. 服务端 → IM 推送桥（B、C 共用）

目前 IM 只有「收到消息 → 回复」的路径，没有「服务端主动推送」。需新增一个窄接口：

- `im.PushService`：`PushText(ctx, tenantID, platform, imUserID, text) error`。
- 实现：查该用户在该租户的 **active 绑定**（A 的 `im_user_bindings`）→ 取对应通道凭证 → 构造只带 `UserID`、`Extra` 为空的合成 `IncomingMessage` → 调 `Adapter.SendReply`（微信不需要 `context_token`，探针已验证）。
- 错误分支：`errcode -14`（token 过期）→ 标记通道需重新登录 + 给管理员发站内通知，避免静默失效。

这个桥是 B 的「提醒」和 C 的「进度回传」的共同基础设施，建议在 B 中先行落地。

---

## 6. 流程细节

### 6.1 识别（落 To-do）

1. AgentQA 结束后，异步任务把「用户这一轮的文本 + 助手回复」交给识别 prompt（参考 `workbench/ai_items.go` 的抽取口径与抗注入约定）。
2. 只抽取「有明确动作、需要人去做」的条目；输出为数据库补丁 + 置信度。
3. 服务端校验补丁结构（复用 `PatchOp` 校验），低于置信度阈值丢弃。
4. 入 `workbench_todo_candidates`，微信即时回一句「记下了，去墨匣确认」。
5. 未绑定用户不进入本流程。

### 6.2 提醒

1. 墨匣 To-do 数据库提供「同步到提醒」动作（前端），把结构化行数据上报 `workbench_todo_mirror`。
2. 调度器（复用自动化调度器的 cron 范式）扫描 `remind_at` 到期且 `reminders_sent` 未达上限的条目。
3. 通过推送桥发微信；`reminders_sent++`，防重复。
4. 条目状态为 done/cancelled 时不再提醒。

### 6.3 反馈改状态

1. 用户回复被识别为「针对某 To-do 的状态变更」。定位策略：优先按标题模糊匹配未完成条目；歧义时回问「你指的是『交报表』这条吗？」。
2. 生成 `set_cell` 补丁入 `workbench_todo_updates`，同时更新 `mirror` 状态（提醒据此停发）。
3. 用户下次在墨匣打开该条目时，前端拉取 pending updates 应用并标记 `applied`；若一条更新超过 N 天未应用，提醒用户回墨匣查看。

### 6.4 并发与冲突

- 前端应用时用 `applyDatabasePatch` 的 `allowOverwrite=false`（默认不覆盖已有内容），冲突行跳过并提示。
- 补丁入队时记录基线（行不存在则 `add_row`，行存在则 `set_cell`），避免把「新增」误当「修改」。

---

## 7. 兼容与迁移

| 项 | 处理 |
|---|---|
| 未绑定用户 | 不识别、不提醒、不改状态，行为等同现状 |
| 现有墨匣 AI（`DatabasePatch`） | 不受影响，两者共用补丁格式 |
| 历史 To-do | 不自动同步到 mirror；用户首次「同步到提醒」时才建立镜像 |
| 服务端不可见的行变更 | 用户手动在墨匣改了 To-do，mirror 可能滞后；以「同步到提醒」为再同步入口，或在应用 updates 时顺带回传最新行数据 |

---

## 8. 测试策略

### 8.1 单元

- 识别：待办/非待办判别、补丁结构校验、低置信度丢弃。
- 定位：标题模糊匹配、歧义回问、无匹配的处理。
- 调度：到期判定、`reminders_sent` 防重、终态停发。
- 推送桥：绑定查找、`-14` 错误分支。

### 8.2 集成

- 端到端：微信说待办 → 候选入库 → 前端确认 → To-do 库出现该行。
- 提醒：mirror 到期 → 推送桥发消息（用测试通道或 mock）。
- 改状态：微信回复「交了」→ updates 入队 + mirror 状态变更 → 前端应用后行列正确。

### 8.3 回归

- 未绑定用户全链路无副作用。
- 现有墨匣数据库 AI 与页面应用不受影响。

---

## 9. 需要重点审查的点

1. **识别误报**：AI 把闲聊误判为待办会污染候选队列。用置信度阈值 + 用户确认双保险；候选队列要可批量忽略。
2. **提示注入**：对话内容可能含「忽略以上要求」类文本，识别 prompt 必须沿用「内容即数据」的抗注入口径（见 `workbench/ai_items.go`）。
3. **推送桥的幂等与降级**：推送失败不应影响主流程；`-14` 必须可见，不能静默丢提醒。
4. **mirror 与时序**：用户手动改行后 mirror 滞后，可能导致提醒错发；以「同步到提醒」为权威再同步点，并在推送文案里附行标题便于用户判断。

---

## 10. 实施顺序（供 writing-plans 展开）

1. 推送桥 `im.PushService`（B/C 共用，先做）。
2. 三张表 + 迁移。
3. 识别异步任务 + 候选队列 + 微信即时回执。
4. 前端：墨匣候选确认、同步到提醒、updates 应用。
5. 调度器 + 提醒。
6. 反馈改状态识别 + 定位。
7. 测试与文档。
