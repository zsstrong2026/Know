# IM 身份绑定：微信用户 ↔ WeKnora 账号（子项目 A）设计方案

- 日期：2026-12-05
- 范围：IM（首发微信）用户与 WeKnora 账号的绑定通道；运行时身份注入；记忆统一与抽取接通
- 触发来源：希望把微信接入的智能体升级为「超级智能助手」，落地墨匣 To-do、SOP、记忆画像等写入类能力
- 定位：超级助手三期工程中的**子项目 A（地基）**，后续子项目 B（墨匣助手）、C（SOP 助手）都依赖本方案
- 状态：设计已确认关键决策，待评审后进入实施计划

---

## 1. 背景与目标

### 1.1 背景

IM 通道（微信）当前可做知识库问答、联网检索、闲聊，但**无法写入墨匣、SOP、记忆画像**。根因是身份：

- IM 请求被写死为合成用户 `system-<tenant>` + 主体 `im_user:<tenant>:<channel>:<platform>:<userid>`（`internal/im/service.go` 的 `withIMIdentity`）。
- 墨匣服务直接拒绝合成用户（`internal/application/service/workbench/service.go` 的 `callerScope`）。
- 记忆抽取只在 Web 路径触发（`internal/handler/session/qa.go`）；IM 对话只读不写。

已通过探针确认微信**主动推送可用**（iLink `sendmessage` 不要求也不校验 `context_token`，可随时投递），因此「提醒 / SOP 反馈」类需求在协议层无阻塞。剩下唯一地基就是身份归属。

### 1.2 目标

1. 微信用户能与 WeKnora 账号建立绑定，绑定后该微信用户的请求以**真实用户身份**进入现有 QA / Agent 管线。
2. 绑定**按工作区（租户）**生效，权限面最小。
3. 绑定后的微信与网页**共享同一份长期记忆与画像**（Principal 统一），让智能体「越来越懂你」。
4. 微信对话**参与记忆抽取**，而不只是读取。
5. 保持未绑定用户的现有行为**零变化**（向后兼容）。

### 1.3 非目标（本期明确不做）

| 不做 | 原因 |
|---|---|
| 一个微信号绑定多个工作区并切换 | 数据模型与交互复杂，首版不需要；按工作区单绑足以覆盖 |
| IM 侧获得 operations / 凭证库 / 安全表单等管理能力 | 公网聊天渠道不应握管理权；用 `ActingVia` 作安全边界 |
| 历史 IM 会话迁移到真实用户名下 | 属历史数据，迁移收益低、风险高；旧会话保持原归属 |
| 历史 `im_user:` 记忆迁移到 `web_user:` 空间 | 绑定通常发生在早期，硬迁移复杂且易出错 |
| 微信主动推送模块本身 | 已在探针中验证可行，属子项目 B/C 的实现内容，不在 A |

---

## 2. 关键决策（已确认）

| 议题 | 决策 | 理由 |
|---|---|---|
| 绑定方式 | 网页生成**一次性绑定码**，微信里输入 | 码只有网页登录后才能看到，微信能输入即证明其掌握该用户登录态 |
| 绑定粒度 | **按工作区绑定**，落在 `(tenant_id, platform, im_user_id)` | 权限面最小；同工作区多机器人共享同一身份 |
| 绑定码形态 | **6 位**数字短码，默认 **10 分钟**有效、**一次性**、限 5 次尝试 | 便于在微信输入；短时效 + 一次性 + 限次 + 单租户内查，防暴力破解 |
| 解绑与失效 | **手动解绑 + 自动失效**（成员资格变更为非 active，覆盖离职 / 移出工作区 / 账号停用） | 自动失效是安全底线 |
| 运行时身份 | **方案 B：Principal 统一为 `web_user`**，`ActingVia=im:<channel>` | 微信与网页共用记忆、画像；`ActingVia` 兼作管理工具的安全边界 |
| 管理权限边界 | 用 `ActingVia != ""` 作闸门，关闭 operations / 凭证 / 安全表单 | 复用现有闸门（见 §3.3），比新增标记改动面小 |
| 记忆抽取 | **并入本方案**，IM 轮次结束后补调 `ScheduleExtraction` | 否则「统一记忆」只读不写，达不到目标 |

---

## 3. 架构

### 3.1 唯一注入点

IM 的 QA/Agent 管线入口只有一处身份注入：`withIMIdentity`（`internal/im/service.go`）。改造后它先查绑定表：

- **未绑定**：保持现状（合成用户 + `im_user` 主体），行为完全不变。
- **已绑定**：注入真实用户身份（§3.2）。

墨匣、SOP、MCP、记忆等子系统**无需改代码**，它们只读 `Caller` 与 `Principal`。这是本方案成本可控的根本原因。

### 3.2 运行时身份（方案 B）

绑定命中后，在 `withIMIdentity` 内构造：

| 对象 | 绑定前（现状） | 绑定后 |
|---|---|---|
| `TenantIDContextKey` | 通道租户 | 通道租户（同左，通道即属该工作区） |
| `UserIDContextKey` | `system-<tenant>` | 真实用户 ID |
| `Caller` | 由上述推导 | `{TenantID: 通道租户, UserID: 真实用户, Role: 从 tenant_members 解析}` |
| `Principal` | `im_user:<...>` | `web_user:<userID>`，`ActingVia="im:<channelID>"` |
| `TenantRoleContextKey` | Viewer | 成员行角色（缺失则回落 Viewer） |
| OAuth 非交互标记 | 已设 | **保留**（IM 仍无法处理 OAuth 卡） |

角色解析复用现成逻辑：查 `tenant_members`，`Status == active` 才采纳其 `Role`（与 `middleware/auth.go` 的 `resolveTenantRole` 步骤 1 一致）。

### 3.3 安全边界：`ActingVia`

将 `ActingVia="im:<channel>"` 从「审计标注」升级为「安全边界」。现有代码已把它作为闸门的入口：

- operations 管理工具：`internal/agent/tools/operations.go`
- 安全表单：`internal/application/service/agent_service_secure_form.go`
- 凭证库：`internal/application/service/credential/vault.go`
- 自动化：`internal/application/service/automation.go`

**风险点（必须在实现中确认）**：`operations.go` 的 `OperationIdentityFromContext` 当前**只判断 Principal 类型是否为 `web_user`，不判断 `ActingVia`**。方案 B 后 Principal 变 `web_user`，若不补判断，微信将获得 operations 工具。**因此实现时必须给 `OperationIdentityFromContext` 增加 `ActingVia == ""` 条件**（其余三处已有此判断）。

**已知副作用（用户已知情）**：`ActingVia != ""` 会使委派子任务走 `deferred` 运行模式（`internal/application/service/agent_collaboration.go` 的 `captureExecution`）。即微信智能体派生的子任务遇到需审批操作时，由「当场拒绝」变为「挂起待网页处理」。对提醒/待办场景可接受。

### 3.4 数据流

```
微信消息 → LongPoll → Service.HandleMessage
  → 若内容为 `绑定 <code>`：走绑定命令（拦截于 QA 管线之前）
  → 否则 withIMIdentity：
        查 im_user_bindings
        ├─ 命中 → 构造真实 Caller + web_user Principal(ActingVia=im:<ch>) + 角色
        └─ 未命中 → 合成用户（现状）
  → AgentQA / KnowledgeQA（现有管线，不改）
  → 本轮结束 → ScheduleExtraction（新增 IM 侧调用）
```

---

## 4. 数据模型

### 4.1 `im_user_bindings`（有效绑定）

| 字段 | 类型 | 说明 |
|---|---|---|
| id | varchar(36) | 主键 |
| tenant_id | bigint | 工作区 |
| platform | varchar(20) | `wechat` 等 |
| im_user_id | varchar(128) | 平台用户 ID（微信 `openid` 形态） |
| user_id | varchar(36) | 绑定的 WeKnora 账号 |
| channel_id | varchar(36) | 首次绑定通道（审计） |
| status | varchar(16) | `active` / `revoked` |
| bound_at | timestamptz | 绑定时间 |
| revoked_at | timestamptz | 失效时间，可空 |
| revoke_reason | varchar(32) | `manual` / `membership_changed` |

索引：`UNIQUE (tenant_id, platform, im_user_id) WHERE status='active'`；`(user_id)`。

**按工作区绑定**：键为 `(tenant, platform, im_user_id)` 而非 channel，故同工作区多机器人共享同一身份。

### 4.2 `im_binding_codes`（一次性凭证）

| 字段 | 类型 | 说明 |
|---|---|---|
| id | varchar(36) | 主键 |
| code_hash | varchar(64) | 短码哈希（不存明文） |
| tenant_id | bigint | 生成者工作区 |
| user_id | varchar(36) | 生成者账号 |
| expires_at | timestamptz | 生成 + 10 分钟 |
| attempts | int | 已尝试次数，上限 5 |
| consumed_at | timestamptz | 消费时间，可空 |
| created_at | timestamptz | |

索引：`(tenant_id, code_hash)`；清理过期行由后台任务或查询时惰性删除。

---

## 5. 流程

### 5.1 生成绑定码（网页）

1. 已登录用户在「个人设置 → IM 账号绑定」点「生成绑定码」。
2. 后端用该用户的 Web 会话取 `(tenant_id, user_id)`，生成 6 位数字码，返回码 + 到期倒计时。
3. 只存 `code_hash`，不在响应外任何地方留存明文。
4. 同一用户短时间重复生成：作废旧码，生成新码（避免多码并存）。

### 5.2 消费绑定码（微信）

1. 用户发 `绑定 123456`。
2. `HandleMessage` 在进入 QA 管线**之前**识别该命令（与 `/info`、`/clear` 同级的命令机制）。
3. 在**通道所属租户**内按 `code_hash` 查码：
   - 不存在 → 回复「绑定码无效」。
   - 已过期 → 回复「绑定码已过期，请在网页重新生成」。
   - 已消费 → 回复「绑定码已被使用」。
   - `attempts >= 5` → 作废该码，要求重新生成。
   - 码错误 → `attempts++`，回复「绑定码不正确」。
   - 命中 → 写 `im_user_bindings`（若该 `(tenant,platform,im_user_id)` 已有 active 绑定则先置 revoked 再插新行），标记码 `consumed_at`，回复「绑定成功，欢迎 <用户名>」。
4. 失败一律不泄漏「码存在与否」的细节差别之外的信息。

### 5.3 已绑定的每次请求

1. `withIMIdentity` 查 `im_user_bindings`（`status='active'`）。
2. 复核成员资格：`tenant_members.GetMembership(userID, tenantID)`，`Status != active` → 标 `revoked`（`membership_changed`），本次回落未绑定身份并在回复中提示「你的访问权限已变化，请重新绑定」。
3. 通过则注入真实身份（§3.2）。

### 5.4 解绑

- **网页**：个人设置内「解绑」按钮 → 按 `(tenant, userID)` 撤销该用户所有 active 绑定。
- **微信**：发 `解绑` → 撤销当前 `(tenant, platform, im_user_id)` 的绑定，回复确认。
- 撤销后下一轮请求即回落未绑定身份。

### 5.5 记忆抽取接通

IM 一轮 AgentQA/KnowledgeQA 完成后，以**绑定后的上下文**补调 `memoryService.ScheduleExtraction(ctx, sessionID, assistantMessageID, modelID)`。未绑定用户不调用（合成用户无记忆主体意义）。这使微信对话进入与网页相同的记忆抽取管线。

---

## 6. 兼容与迁移

| 项 | 处理 |
|---|---|
| 未绑定用户 | `withIMIdentity` 走原分支，行为零变化 |
| 历史 IM 会话（`system-<tenant>`） | 不迁移，保持原归属；绑定后新建的会话归真实用户 |
| 历史 `im_user:` 记忆 | 不迁移；切到 `web_user` 后不再召回，数据保留 |
| 现有多机器人单通道 | 按 `(tenant, platform, im_user_id)` 绑定，换机器人仍识别为同一人 |
| 通道租户与绑定租户 | 强制一致：绑定码只在通道所属租户内有效 |

---

## 7. 测试策略

### 7.1 单元

- 绑定码生命周期：过期、超次、复用、正确消费。
- 身份注入：未绑定（现状）、已绑定（真实身份）、已过期（回落 + 提示）。
- 角色解析：成员 active 取角色、非 active 触发 revoke、缺失回落 Viewer。
- `OperationIdentityFromContext` 在 `ActingVia != ""` 时返回 false。

### 7.2 集成

- 端到端：网页生成码 → 微信发码 → 绑定成功 → 后续请求以真实用户落库 → 能写墨匣（验证 `callerScope` 不再拒绝）。
- 记忆：绑定用户的一轮微信对话后，`memory_extraction_sessions` 出现待抽取行。

### 7.3 回归

- 未绑定用户跑现有 IM 测试全集，断言无行为变化。
- 安全：绑定用户在微信里请求 operations 工具，断言被拒。

---

## 8. 需要重点审查的点

1. `OperationIdentityFromContext` 增加 `ActingVia` 判断（§3.3）——**最高优先级安全项**。
2. 方案 B 使 IM 请求成为 `web_user`，需通读所有 `PrincipalWebUser` 分支，确认无其他能力被意外打开（已确认 4 处敏感入口有 `ActingVia` 闸门，operations 缺失）。
3. `ActingVia` 引起的委派 `deferred` 语义变化，需在文档与产品预期中写明。
4. 短码暴力破解面：6 位 = 100 万空间，配合 10 分钟时效 + 5 次限次 + **单租户内查码**，风险可控。单租户空间显著缩小了攻击面（攻击者需先身处该工作区的微信通道）；如评审认为仍不足，可升到 8 位数字。

---

## 9. 对后续子项目的影响

- **子项目 B（墨匣助手）**：[2026-12-05-im-workbench-assistant-design.md](2026-12-05-im-workbench-assistant-design.md)。本方案上线后，IM 用户已能通过 `callerScope` 写墨匣；但 To-do 是 Y.Doc（服务端不可解析），B 采用「服务端排队 + 前端应用」路线，并新增服务端→IM 推送桥。
- **子项目 C（SOP 助手）**：[2026-12-05-im-sop-assistant-design.md](2026-12-05-im-sop-assistant-design.md)。绑定后 IM 用户具备真实身份，C 新增进程内 SOP 工具组（建事项/发起运行），复用 B 的推送桥回传进度。
- **需求 5 的画像管理入口**：定位在**墨匣「洞察 → 自我洞悉」**（`frontend/src/views/workbench/InsightsView.vue`，后端 `internal/application/service/insight/self.go`）。该页已聚合「思维模式、价值观、思维陷阱、价值澄清、MBTI、主要矛盾」等内置主题生成一份「自我说明书」。画像将在此基础上扩展**健康、人际关系、职业、兴趣、梦想、性格**等维度，并接入统一记忆（本方案）作为输入源之一。**画像本身作为独立项目另行设计**，不并入 A/B/C。

---

## 10. 实施顺序（供 writing-plans 展开）

1. 数据模型与迁移（两表）。
2. 绑定命令（生成/消费/解绑）+ 网页入口。
3. `withIMIdentity` 注入改造 + 成员资格复核。
4. `OperationIdentityFromContext` 补 `ActingVia` 判断 + 安全回归。
5. IM 侧接通 `ScheduleExtraction`。
6. 测试与文档。
