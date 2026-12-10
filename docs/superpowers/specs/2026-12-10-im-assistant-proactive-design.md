# IM 超级助手：助手工作台 · 晨间简报 · 条件变化触发 · 候选追问（P0–P3 合并方案）

- 日期：2026-12-10
- 范围：在 A/B/C 三期之上补齐「可见性」与「主动性」两块——助手工作台（P0）、晨间简报（P1）、条件变化触发（P2）、候选过期追问（P3）
- 前置：**A（身份绑定）、B（墨匣待办）、C（SOP 助手）已完成**。本方案不新增写业务表的能力，只新增「读 + 主动说」两条链路
- 定位：超级助手三期工程之后的**主动服务补全**，P0–P3 共用一条流水线，建议一次实现
- 状态：待评审

---

## 0. 现状与缺口

### 0.1 已具备（本方案直接复用，不改动）

| 能力 | 落点 | 复用方式 |
|---|---|---|
| 候选队列（识别 → 确认 → 落库） | `workbench_todo_candidates` + [routes_workbench_todo.go](file:///D:/知识库/Know/internal/router/routes_workbench_todo.go) 六个端点 | P0 直接读；P3 读 pending |
| 提醒镜像 + 到期调度 | `workbench_todo_mirror` + [todo_reminder.go:60](file:///D:/知识库/Know/internal/application/service/workbench/todo_reminder.go#L60) | P0 需新增读接口；P2 读「沉默行」 |
| Claim → Push → Release 多副本语义 | [workbench_todo.go:165](file:///D:/知识库/Know/internal/application/repository/workbench_todo.go#L165) | P2/P3 复用同款 CAS 模式 |
| 打扰策略（免打扰 + 每日预算 + 审批穿透） | [push_policy.go](file:///D:/知识库/Know/internal/im/push_policy.go) | P1/P2/P3 全部经由它 |
| 推送桥（绑定校验 → 通道适配） | [push.go:94](file:///D:/知识库/Know/internal/im/push.go#L94) `push()` | 需扩展审计写入 + ref |
| 进程内周期任务 | [scheduler.go](file:///D:/知识库/Know/internal/scheduler/scheduler.go) `NewJob/NewRunner` | P1/P2/P3 全部挂这里 |
| SOP 运行终态与审批通知 | `sop.NotifyIM`、`sop_approval` | P1 汇总进简报 |
| 反馈改状态 | [todo_feedback.go](file:///D:/知识库/Know/internal/application/service/workbench/todo_feedback.go) | P2 的回复出口 |

### 0.2 三处缺口

1. **镜像只有写没有读**：HTTP 层只有 `POST /workbench/todo/mirror`，仓储的 `FindOpenMirrors`（[workbench_todo.go:113](file:///D:/知识库/Know/internal/application/repository/workbench_todo.go#L113)）没有暴露。用户不知道“自己正被提醒什么”，也无法关掉某条。
2. **推送没有留痕**：待办提醒直接调 `PushService.push`，不写 `notifications`；被免打扰或预算拦下的更是无声消失。用户无法回答“昨晚为什么没收到”。
3. **只有时钟触发，没有沉默信号**：提醒额度是 `maxWorkbenchReminders = 3`（[workbench_todo.go:16](file:///D:/知识库/Know/internal/application/repository/workbench_todo.go#L16)），推满 3 次即永久沉默；候选确认也是纯手动，躺多久都没人过问。

---

## 1. 目标与非目标

### 1.1 目标

| 期 | 目标 |
|---|---|
| P0 | 一个页面回答四个问题：AI 记了什么（候选）、会何时提醒我（镜像）、正在跑什么（SOP/变更）、最近对我说过什么（推送审计） |
| P1 | 每个工作日在固定时刻给绑定用户一条聚合简报：今日到期 + 昨夜 SOP 终态 + 未读审批 |
| P2 | 捕捉“已经永久沉默”的未完成待办（提醒额度用尽），72 小时后追问一次 |
| P3 | 候选躺满 N 天未确认时追问一次，引导用户确认或设提醒 |

### 1.2 非目标（全部四期共同）

| 不做 | 原因 |
|---|---|
| 主动链路写任何业务表（待办、事项、运行） | 副作用只能由用户确认产生；主动链路只是“说” |
| 自动把候选变成提醒 | 镜像错了会连带污染反馈定位（B 方案 §6.3），错一次是双倍代价 |
| 工作台里直接改待办字段 | 服务端不解析 Y.Doc，改字段必须回墨匣，硬做会造出第二份状态 |
| 监听外部数据（网页、应用内部、价格、日程冲突） | 越出 `ActingVia` 边界（A 方案 §3.3）；小豆的教训是授权深度即上限，不追 |
| 通用的用户自定义触发器 / 规则引擎 | P2 只上真实信号；detector 以函数形式扩展，不做配置化 |
| 简报在微信里做富卡片 / 按钮 | 微信 iLink 仅文本（B 方案非目标同口径） |
| 按用户时区个性化推送时刻 | v1 全局一个时刻（服务器本地时区），多时区是后续项 |

---

## 2. 关键决策

| 议题 | 决策 | 理由 |
|---|---|---|
| P0/P1/P2/P3 的关系 | **一条流水线 + 四个出口** | 触发器、闸门、推送、留痕四件共享；分四期实现会写四遍聚合逻辑 |
| 推送审计的载体 | **新表 `im_push_log`**，不复用 `notifications` | 待办提醒根本不写 `notifications`（[todo_reminder.go:60](file:///D:/知识库/Know/internal/application/service/workbench/todo_reminder.go#L60) 直调 Pusher），只有 SOP 回传才有通知行；硬合并会漏记一半 |
| 审计写入点 | `PushService.push()` 的**每个退出分支**都落一条，含被拦下的 | “为什么没收到”才是审计页的核心价值；只记成功等于没做 |
| 审计来源锚点 | 新入口 `PushWithRef(kind, ref)`，旧三方法签名不变 | 旧方法内部传空 ref，现有调用方与测试零改动 |
| P1 是否调模型 | **v1 不调**，模板拼装 | 简报价值是聚合与准时，不是文采；省成本、去幻觉、少一个失败点 |
| P1 幂等载体 | 新表 `workbench_briefing_runs`（唯一索引 tenant+owner+date） | 与 push_log 生命周期不同：一个是幂等凭证（每天一行），一个是审计（每次尝试一行） |
| P1 装配时机 | **推送时刻才装配** | 简报若因免打扰顺延，内容必须是顺延后当天的，不能是早点采的旧数据 |
| P2 信号 | v1 只上「提醒额度用尽的沉默待办」 | 这是现有设计真实存在的黑洞：推满 3 次后该行永久消失 |
| P2 触发条件 | `reminders_sent >= 3` **且** `remind_at` 已过 72h **且** 冷却期已过 | 推满即追等于绕开额度上限；等它安静才是“被遗忘”的真实信号 |
| P2/P3 标记 | `last_alerted_at` / `nudged_at`，**先标后推、失败回滚** | 与 Claim→Push→Release 同构，多副本不重复；回滚失败不致命（冷却后会再命中） |
| P3 边界 | **只追问，不代劳**：不替用户点“同步到提醒” | 保住 B 方案的确认语义；P3 推送是非副作用，回滚代价最低 |
| 主动消息的表达 | P1/P2/P3 全部模板拼装，不调模型 | 唯一可能需要模型的是“多条合并自然表达”，留给后续表达层 |
| 开关默认 | 三个 flag 全默认 `false`，灰度开 | 主动消息的失败代价是信任，默认关是唯一稳妥起点 |

---

## 3. 总体架构

### 3.1 流水线（P1/P2/P3 共用）

```
每 10–15 分钟（进程内 scheduler）
  └─ 列出「工作台开启 + 有 active 绑定」的用户（分页，每批 200）
       ├─ P1 分支：now 落在简报窗口内？
       │    └─ 抢占 briefing_runs → 装配三段内容 → 空则不发
       ├─ P2 分支：proactive 开启？
       │    └─ ListDeadEndMirrors（纯 SQL）→ 命中行
       ├─ P3 分支：proactive 开启？
       │    └─ ListStaleCandidates（纯 SQL）→ 命中行
       ├─ 聚合：P2/P3 命中合并成一条文本（P1 独立一条）
       ├─ 先 CAS 标记命中行（失败回滚）
       ├─ PushProgress(kind=progress, ref=…)
       └─ push() 内部：打扰策略 → 绑定/通道 → 预算 → 发送
            └─ 每个分支写 im_push_log（含拦下原因）
```

**“闸门就是 detector”**：P2/P3 的便宜检查不是独立组件，detector 本身就是纯 SQL，模型调用次数为 0。与 Today 相比这是实现层的根本差异，也是主动链路成本能压到最低的原因。

### 3.2 模块边界

```
internal/im/
  push.go            ← 扩展：PushWithRef、push() 分支审计
  push_policy.go     ← 扩展：QuietHours() 只读访问器
  push_log.go        ← 新增：im_push_log 写入（窄接口 + 仓储）
internal/application/service/workbench/
  proactive_job.go   ← 新增：RunBriefing / RunProactiveAlerts（两个 Job 入口）
  proactive_brief.go ← 新增：简报三段装配（纯函数，便于单测）
  proactive_detect.go← 新增：D1/D2 detector 与文本拼装
  todo_api.go        ← 扩展：mirror 列表 / 停提醒
internal/application/repository/workbench_todo.go
                     ← 扩展：ListMirrors / MuteMirror / ListDeadEndMirrors /
                              MarkMirrorAlerted / ListStaleCandidates / MarkCandidateNudged
internal/application/service/sop/assistant.go
                     ← 扩展：ListFinishedRunsByCreator
internal/application/service/notification.go
                     ← 扩展：ListSince
internal/container/container.go
                     ← 扩展：startBackgroundJobs 追加两个 Job；ProactiveDeps 组装
frontend/src/views/assistant/AssistantLayout.vue   ← 新增（标题 + 顶部 tab）
frontend/src/views/assistant/AssistantOverview.vue ← 新增（概览）
frontend/src/views/assistant/AssistantLog.vue      ← 新增（记录）
```

### 3.3 为什么全部挂在 workbench 包下

P2/P3 的检测对象都是工作台自己的表（mirror、candidate），简报的 SOP 段也只是读；把主动服务放在 `workbench` 包内，依赖方向与 `todo_reminder` 完全一致（workbench → im 的窄接口），不引入新的包依赖环。

---

## 4. 数据模型

### 4.1 迁移清单

| 编号 | 内容 |
|---|---|
| PG `000194` / SQLite `000093` | 新表 `im_push_log` |
| PG `000195` / SQLite `000094` | `workbench_todo_mirror` 加 `last_alerted_at`；`workbench_todo_candidates` 加 `nudged_at`；新表 `workbench_briefing_runs` |

编号接在现有 `000193_meeting_item_drafts` 之后（SQLite 接 `000092`）。

### 4.2 `im_push_log`（推送审计）

| 字段 | 类型 | 说明 |
|---|---|---|
| id | varchar(36) | 主键 |
| tenant_id | bigint | 归属租户 |
| owner_id | varchar(36) | 归属用户（绑定后真实用户） |
| platform | varchar(20) | 投递平台 |
| im_user_id | varchar(128) | 投递对象 |
| kind | varchar(16) | 复用 `PushKind`：reminder / progress / approval |
| outcome | varchar(24) | `sent` / `quiet_hours` / `daily_limit` / `unbound` / `no_channel` / `token_expired` / `empty_text` / `send_error` |
| detail | varchar(200) | outcome=send_error 时的错误摘要；其余为空 |
| text | text | 推送正文（截断 2000 字） |
| source_type | varchar(32) | `todo_mirror` / `todo_candidate` / `sop_run` / `briefing` / `''` |
| source_id | varchar(64) | 对应 id 或 `YYYY-MM-DD` |
| created_at | timestamptz | 索引 `(tenant_id, owner_id, created_at)` |

索引：

```sql
CREATE INDEX idx_im_push_log_owner ON im_push_log (tenant_id, owner_id, created_at DESC);
CREATE INDEX idx_im_push_log_created ON im_push_log (created_at);  -- 供 30 天清理
```

### 4.3 `workbench_todo_mirror` 扩展

```sql
ALTER TABLE workbench_todo_mirror ADD COLUMN last_alerted_at timestamptz;
-- 现有 idx_wb_todo_mirror_due(tenant_id, owner_id, remind_at) 不变；P2 的扫描
-- 走 (reminders_sent, remind_at) 组合，数据量受「每人未完成待办数」约束，无需新索引。
```

### 4.4 `workbench_todo_candidates` 扩展

```sql
ALTER TABLE workbench_todo_candidates ADD COLUMN nudged_at timestamptz;
-- 查询条件为 status='pending' AND created_at<=? AND nudged_at IS NULL，
-- 复用现有 idx_wb_todo_candidate(tenant_id, owner_id, status)。
```

### 4.5 `workbench_briefing_runs`（简报幂等凭证）

```sql
CREATE TABLE workbench_briefing_runs (
    id         varchar(36) PRIMARY KEY,
    tenant_id  bigint      NOT NULL,
    owner_id   varchar(36) NOT NULL,
    brief_date varchar(10) NOT NULL,   -- YYYY-MM-DD，服务器本地日
    created_at timestamptz NOT NULL DEFAULT now(),
    sent_at    timestamptz
);
CREATE UNIQUE INDEX uniq_briefing_run
    ON workbench_briefing_runs (tenant_id, owner_id, brief_date);
```

**为什么单独建表而不复用 `im_push_log`**：push_log 是审计（每次尝试一行，含失败），briefing_runs 是幂等凭证（每天至多一行，成功后才有 `sent_at`）。混表会让“重试”与“去重”互相打架——重试会产生第二行 push_log，但去重只能有一行 briefing_runs。

**为什么占位行在装配为空或推送失败时删除**：空简报不发是产品决策；推送失败（如 Redis 预算瞬时耗尽）应允许 10 分钟后重试。审计由 push_log 承担，占位行不承担审计职责，删除不会丢证据。

---

## 5. 接口

### 5.1 P0：助手工作台（4 个，其中 3 个新增）

| 方法 | 路径 | 状态 | 说明 |
|---|---|---|---|
| GET | `/api/v1/workbench/todo/candidates` | 已有 | ① 待确认列表 |
| POST | `/api/v1/workbench/todo/candidates/:id/consume` | 已有 | ① 确认 |
| POST | `/api/v1/workbench/todo/candidates/:id/dismiss` | 已有 | ① 忽略 |
| **GET** | **`/api/v1/workbench/todo/mirror`** | **新增** | ② 提醒清单（含 `muted` 标记） |
| **DELETE** | **`/api/v1/workbench/todo/mirror/:row_id?item_id=`** | **新增** | ② 停止某条提醒（`reminders_sent` 置哨兵值，见下） |
| GET | `/api/v1/workbench/todo/updates?item_id=` | 已有 | ③ 待应用变更 |
| **GET** | **`/api/v1/workbench/todo/pushes?days=7`** | **新增** | ④ 推送审计 |

**GET /workbench/todo/mirror 响应**

```json
{ "success": true, "data": { "items": [ {
  "row_id": "…", "item_id": "…", "title": "交周报",
  "status": "todo", "priority": "high", "due_date": "2026-12-11",
  "remind_at": "2026-12-11T09:00:00Z", "reminders_sent": 2,
  "muted": false, "last_alerted_at": null, "synced_at": "…"
} ] } }
```

- 服务层新增 `ListTodoMirrors(ctx, limit)`：取 `FindOpenMirrors` 同口径（排除终态、`remind_at` 升序），上限 200；响应里把 `reminders_sent == mutedRemindersSent` 折算成 `muted: true` 下发，不暴露哨兵值本身。
- `muted` 标记的实现：**不新增列**，用 `reminders_sent` 置为一个哨兵值（`-1`）表示已静音。理由：`DueMirrors` 的条件是 `reminders_sent < 3`，`-1` 天然不被扫到；而“删除行”会丢失审计可回溯性（push_log 的 `source_id` 仍指向它）。
  - 常量 `mutedRemindersSent = -1`，与 `maxWorkbenchReminders` 同处 [workbench_todo.go:16](file:///D:/知识库/Know/internal/application/repository/workbench_todo.go#L16) 旁。
  - **恢复提醒的条件**：`UpsertMirror` 只在 `remind_at` 变化时把 `reminders_sent` 清零（[workbench_todo.go:96](file:///D:/知识库/Know/internal/application/repository/workbench_todo.go#L96)）。因此“重新同步且改期”会解除静音；“原样再同步”不解锁——这是有意的，否则用户每次打开墨匣同步一次就把静音冲掉。若产品上需要显式恢复，应新增 `POST /mirror/:row_id/unmute`，而不是依赖同步副作用。

**DELETE /workbench/todo/mirror/:row_id?item_id= 实现**

```go
// MuteMirror 把 reminders_sent 置为哨兵值，使 DueMirrors 不再扫到该行。
// 定位口径与 UpsertMirror 的唯一索引 (tenant, owner, item_id, row_id) 一致：
// 少了 item_id 会同时命中多个待办库里的同名 row_id。
UPDATE workbench_todo_mirror SET reminders_sent = -1
WHERE tenant_id=? AND owner_id=? AND item_id=? AND row_id=?;
```

`item_id` 是必需的 query 参数（与 `GET /updates`、`POST /updates/:id/applied` 同口径：缺省返回 400）。

**GET /workbench/todo/pushes 响应**

```json
{ "success": true, "data": { "items": [ {
  "id": "…", "kind": "reminder", "outcome": "quiet_hours",
  "text": "待办提醒：交周报（截止 12-11）",
  "source_type": "todo_mirror", "source_id": "…",
  "created_at": "2026-12-10T22:47:00Z"
} ] } }
```

- `days` 默认 7，上限 30；服务层直接查 push_log。
- **不返回 `detail` 中的原始错误串给前端**（可能含内部地址），只返回 outcome 枚举。

### 5.2 P1/P2/P3 均不新增 HTTP 接口

三期的产物都是“往 IM 推一条消息”，没有前端交互。唯一的例外是 P0 的 ④ 审计页会**顺带展示** P1/P2/P3 的推送记录（`kind` 与 `source_type` 区分），无需改接口。

---

## 6. 核心组件设计

### 6.1 推送审计（`PushService` 扩展）

**新增入口，旧签名不变**：

```go
// PushRef 标识一条主动消息的来源，供审计回溯。
type PushRef struct {
    SourceType string // todo_mirror / todo_candidate / sop_run / briefing
    SourceID   string
}

// PushWithRef 是三种 push 的共同带引用入口。
func (s *PushService) PushWithRef(
    ctx context.Context, tenantID uint64, platform, imUserID string,
    kind PushKind, text string, ref PushRef,
) error
```

旧的 `PushReminder/PushProgress/PushApproval` 改为 `return s.PushWithRef(..., PushRef{})`，**现有调用方（`sop.NotifyIM`、`todo_reminder.go`）与测试零改动**。后续 P1/P2/P3 与 `sop.NotifyIM` 可逐步改用带 ref 的版本。

**`push()` 内每个退出分支写审计**：

```go
func (s *PushService) push(ctx, tenantID, platform, imUserID string,
    kind PushKind, text string, ref PushRef) error {

    log := func(outcome, detail string) {
        s.audit.Log(ctx, PushLogEntry{ /* … */ Outcome: outcome, Detail: detail, Ref: ref })
    }

    if strings.TrimSpace(text) == "" {
        log(PushOutcomeEmptyText, "")
        return errEmptyPushText
    }
    now := s.now()
    if s.policy.suppresses(kind, now) {
        log(PushOutcomeQuietHours, "")
        return ErrPushQuietHours
    }
    binding, err := s.bindings.FindActiveBinding(...)
    if err != nil {
        log(PushOutcomeSendError, err.Error())
        return err
    }
    if binding == nil {
        log(PushOutcomeUnbound, "")
        return nil
    }
    adapter, ok := s.channels.ChannelAdapter(...)
    if !ok || adapter == nil {
        log(PushOutcomeNoChannel, "")
        return nil
    }
    if err := s.budget.check(...); err != nil {   // 仅 counts(kind) 为真时才查
        log(PushOutcomeDailyLimit, "")
        return err
    }
    if err := adapter.SendReply(...); err != nil {
        if isExpiredCredentialError(err) {
            log(PushOutcomeTokenExpired, "")
            return ErrWeChatTokenExpired
        }
        log(PushOutcomeSendError, err.Error())
        return err
    }
    s.budget.commit(...)
    log(PushOutcomeSent, "")
    return nil
}
```

**审计失败绝不影响推送**：`audit.Log` 内部吞掉所有错误（只记 Warn 日志），与 `NotificationService.Notify` 的“失败只记日志”口径一致。

**`push()` 最前面的 `s == nil || s.bindings == nil || s.channels == nil` 守卫分支不写审计**：那是部署未接线（功能未启用），不是一次真实的推送尝试，写进去只会污染审计页。

**为什么不把审计做成装饰器包住 PushService**：包一层会拿不到“被拦下”的信息——拦截发生在 `push()` 内部并提前 return，装饰器只能看到返回值，分不清是 QuietHours 还是 unbound。审计必须在分支点上。

### 6.2 打扰策略只读访问器

```go
// QuietHours 暴露当前免打扰窗口，供简报调度判断有效发送时刻。
// 审批通道不受它影响。
func (p PushPolicy) QuietHours() (start, end time.Duration, enabled bool)
```

`suppresses` 保持私有；P1 只需要知道“窗口何时结束”。

### 6.3 `ProactiveDeps` 与接线

```go
// proactive_deps.go
type ProactiveDeps struct {
    Todo     interfaces.WorkbenchTodoRepository
    Bindings interfaces.IMBindingRepository
    Runs     interfaces.SopRunRepository
    Notices  interface {
        ListSince(ctx context.Context, kinds []string, since time.Time, limit int) (
            []*types.Notification, error)
    }
    Pusher   ProactivePusher
    Now      func() time.Time
    StaleDays     int  // 默认 3
    DeadEndHours  int  // 默认 72
    BriefingTime  string // 默认 "08:10"
}

type ProactivePusher interface {
    PushProgress(ctx context.Context, tenantID uint64, platform, imUserID, text string) error
    PushWithRef(ctx context.Context, tenantID uint64, platform, imUserID string,
        kind im.PushKind, text string, ref im.PushRef) error
    QuietHours() (start, end time.Duration, enabled bool)
}
```

`AIService` 新增字段与 setter，风格与 `todoReminders` 完全一致（[ai.go:79](file:///D:/知识库/Know/internal/application/service/workbench/ai.go#L79)）：

```go
proactive *ProactiveDeps
func (s *AIService) WithProactive(d ProactiveDeps) *AIService
```

接线位置：`registerIMService` 里已有的 `if workbenchEnabled && aiSvc != nil` 块（[container.go:2914](file:///D:/知识库/Know/internal/container/container.go#L2914)）内追加 `aiSvc.WithProactive(...)`，依赖都已在该 Invoke 参数里（`todoRepo`、`bindings`、`pushSvc`），只需再加 `runs`、`notices` 两个参数。

Job 注册：`startBackgroundJobs`（[container.go:3265](file:///D:/知识库/Know/internal/container/container.go#L3265)）改为：

```go
jobs := []scheduler.Job{
    scheduler.NewJob(todoReminderJobName, todoReminderInterval, ai.RunTodoReminders),
}
if cfg.Workbench.BriefingEnabled {
    jobs = append(jobs,
        scheduler.NewJob("workbench-briefing", 10*time.Minute, ai.RunBriefing))
}
if cfg.Workbench.ProactiveEnabled {
    jobs = append(jobs,
        scheduler.NewJob("workbench-proactive", 15*time.Minute, ai.RunProactiveAlerts))
}
runner := scheduler.NewRunner(jobs...)
```

### 6.4 配置（`WorkbenchConfig` 扩展）

| 字段 | yaml | 默认 | 说明 |
|---|---|---|---|
| `BriefingEnabled` | `briefing_enabled` | `false` | 简报总开关 |
| `BriefingTime` | `briefing_time` | `"08:10"` | 触发时刻，服务器本地时区，`HH:MM` |
| `ProactiveEnabled` | `proactive_enabled` | `false` | P2/P3 检测总开关 |
| `StaleDays` | `stale_days` | `3` | 候选多少天未确认触发追问 |
| `DeadEndHours` | `dead_end_hours` | `72` | 沉默待办的最短静默时长，兼冷却期 |

非法值启动日志提示并回落默认，与 `ParsePushPolicy` 同口径。

---

## 7. P0：助手工作台

### 7.1 信息架构

> **修订（2026-12-10，画像方案定稿）**：助手为**与墨匣同级的一级模块**，挂在左侧全局导航，路由 `/platform/assistant`；模块内用**顶部 tab** 切换「概览 / 画像 / 记录」，不加二级侧栏。原「单页四卡片 + 挂 workbench 路由组」的方案作废。详见 [画像方案 §9](2026-12-10-im-assistant-profile-design.md)。下文四分区**内容不变**，只是重新分布到三个 tab：概览放摘要与待办类、记录放明细。

助手的入口位置与内容分区：

| 分区 | 用户问题 | 数据源 | 接口 | 归属 tab（定稿后） |
|---|---|---|---|---|
| ① 待确认 | AI 从我聊天里记了什么 | `workbench_todo_candidates` | 已有 | 概览（摘要）/ 记录（明细） |
| ② 提醒清单 | 它什么时候会来烦我 | `workbench_todo_mirror` | 新增 GET + DELETE | 概览 / 记录 |
| ③ 进行中 | 它现在在替我跑什么 | SOP runs + pending updates | 复用 | 概览 |
| ④ 打扰记录 | 它最近说过什么、为什么没收到 | `im_push_log` | 新增 GET | 记录 |

左侧一级导航徽标 = ① pending 数 + ③ 待应用数。

### 7.2 前端落点

| 文件 | 改动 |
|---|---|
| `router/index.ts` | 新增顶级路由组 `/platform/assistant`（**不挂在 `workbench` 下**） |
| `components/menu.vue` | 左侧一级菜单加「助手」项 + 图标 + `TOP_MENU_PATHS` 白名单 |
| **新增** `views/assistant/AssistantLayout.vue` | 页面标题 + 顶部 tab（概览/画像/记录）+ `<router-view>` |
| **新增** `views/assistant/AssistantOverview.vue` | 微信绑定卡 + 画像摘要 + 待确认 + 进行中；① 复用现成 [candidates-panel.ts](file:///D:/知识库/Know/frontend/src/workbench/todo/candidates-panel.ts)，**不重写 `applyDatabasePatch` 调用** |
| **新增** `views/assistant/AssistantLog.vue` | 推送审计 + 候选 / 镜像 / 运行明细 |
| **新增** `api/workbench-todo.ts` 追加 | `listMirrors` / `muteMirror` / `listPushes` |

②④ 是纯只读展示、无 BlockSuite 依赖，可静态加载，不拖慢首屏。

### 7.3 权限与降级

- 与其它工作台个人资源同口径：owner 只从 ctx 取，路径无 owner；`g.Viewer()` 即可，`DenyAPIKeyPrincipal()` 照挂（[routes_workbench_todo.go:20](file:///D:/知识库/Know/internal/router/routes_workbench_todo.go#L20)）。
- 未绑定用户访问 `/assistant`：四区空态 + 引导绑定，不报 404。
- 工作台总开关关闭：路由不注册，与现有行为一致。

---

## 8. P1：晨间简报

### 8.1 内容装配（三段，全部结构化数据，无模型）

| 段 | 数据源 | 取数条件 | 上限 |
|---|---|---|---|
| 今日到期 | `workbench_todo_mirror` | `remind_at ∈ [今日0点, 明日0点)` 且非终态、非静音 | 5 |
| 昨夜终态 | `sop_runs` | `created_by=用户`、`finished_at >= 昨日18:00`、`succeeded/failed` | 5 |
| 待审批 | `notifications` | `kind=sop_approval`、`read_at IS NULL`、`created_at > 昨日18:00` | 3 |

拼装示例：

```
【今日简报】12-10
· 今天到期：交周报、跟进 P-12 评审
· 昨夜完成 2 个 SOP：产品评审（成功）、周报生成（失败）
· 待你审批 1 项：预算单
详情：/platform/assistant
```

三段全空则由调用方丢弃（不发“今天没事”的空简报）。

### 8.2 调度流程

```
RunBriefing(ctx, now)
  ├─ deps 不全 → return nil（功能未启用）
  ├─ 计算有效时刻 = max(briefing_time, 免打扰结束 + 5min)
  ├─ now 不在 [有效时刻, 有效时刻 + 30min) → return nil
  ├─ 列出绑定用户（分页 200）
  └─ 逐用户：
       ├─ 抢占：INSERT briefing_runs；唯一索引冲突 → 今日已发，跳过
       ├─ 装配三段；为空 → DELETE 占位行，continue
       ├─ Pusher.PushWithRef(progress, ref=briefing:<date>)
       ├─ 成功 → UPDATE sent_at
       └─ 失败 → DELETE 占位行（下一轮可重试）
```

**为什么在推送时刻才装配**：简报若因免打扰顺延到 08:05，内容必须是顺延后当天的；如果在 08:10 之前就采好数据，顺延发送会送出过期内容。

**为什么用两段窗口 [有效时刻, +30min) 而不是“等于某分钟”**：scheduler 的 tick 与目标分钟不可能精确对齐，10 分钟一轮意味着触发点会落在 08:10、08:20、08:30 之一；30 分钟窗口保证至少命中一次，而 `briefing_runs` 唯一索引保证只发一次。

### 8.3 新增查询

| 方法 | 位置 | 理由 |
|---|---|---|
| `ListFinishedRunsByCreator(ctx, tenantID, userID, statuses, since, limit)` | `interfaces.SopRunRepository` + 仓储 | 现有 `ListRuns`（[assistant.go:158](file:///D:/知识库/Know/internal/application/service/sop/assistant.go#L158)）只有 project/item/status 过滤，没有创建者与时间过滤；往通用 `SopRunFilter` 加 creator 会把“个人简报”语义漏进 Web 运行列表 |
| `ListSince(ctx, kinds, since, limit)` | `NotificationService` | 现有 `List`（[notification.go:80](file:///D:/知识库/Know/internal/application/service/notification.go#L80)）是游标分页完整页，不适合“取最近未读 N 条”。P2 的变更摘要后续也会用 |

---

## 9. P2：条件变化触发

### 9.1 唯一上线的信号：D1 `reminder_dead_end`

现有设计中 `maxWorkbenchReminders = 3`，推满即**永久沉默**。若用户前 3 次都没处理，这条待办从此消失在系统里——这是真实存在的黑洞，P2 把它捞回来。

判定 SQL（新仓储方法 `ListDeadEndMirrors`）：

```sql
SELECT * FROM workbench_todo_mirror
WHERE LOWER(status) NOT IN ('done','cancelled','canceled')
  AND reminders_sent >= ?          -- maxWorkbenchReminders
  AND remind_at <= ?               -- now - dead_end_hours
  AND (last_alerted_at IS NULL OR last_alerted_at <= ?)  -- now - dead_end_hours
ORDER BY remind_at ASC
LIMIT ?
```

三个约束：

- **只查 mirror**：候选没有“提醒额度”语义；
- **`remind_at <= now - 72h`** 而非推满即追：刚推满 3 次就追等于变相绕开额度，会让每日预算失真；安静 72 小时才是“已被遗忘”的信号；
- **`last_alerted_at` 复用冷却期**：同一条不会被每 15 分钟追一次。

### 9.2 消息与出口

```
你之前有 2 条待办提醒了 3 次都没处理：
· 交周报（截止 12-05）
· 跟进 P-12 评审
回复「交了」「推迟到哪天」或「不做了」即可更新。
```

**设计意图**：这条消息同时是 P2 出口与 B 方案反馈链路入口（[todo_feedback.go](file:///D:/知识库/Know/internal/application/service/workbench/todo_feedback.go)）——用户一回复即落进已有车道。P2 实质是“把已有两个能力接起来”，不引入新交互。

### 9.3 标记（CAS）

```go
// MarkMirrorAlerted: 仅当 last_alerted_at 仍为空或早于冷却线时更新
UPDATE workbench_todo_mirror SET last_alerted_at = ?
WHERE id = ? AND (last_alerted_at IS NULL OR last_alerted_at <= ?)
```

`RowsAffected == 0` 即“刚被追过”，跳过。与 `ClaimReminder`（[workbench_todo.go:165](file:///D:/知识库/Know/internal/application/repository/workbench_todo.go#L165)）同款多副本语义。

### 9.4 明确不做的信号

| 信号 | 不做原因 |
|---|---|
| SOP 卡在 waiting 超 24h | 引擎已有审批超时清扫（`ExpireLeases`，[sop.go:122](file:///D:/知识库/Know/internal/types/interfaces/sop.go#L122) 附近），主动链路再管会两头打架 |
| 长期目标停滞 | 依赖记忆新抽取维度，属画像独立项目（A 方案 §9 末已注明另行设计） |
| 外部数据变化 | 越出 `ActingVia` 边界，明确不做 |

---

## 10. P3：候选过期追问

### 10.1 判定与消息

```sql
-- 新仓储方法 ListStaleCandidates
SELECT * FROM workbench_todo_candidates
WHERE status = 'pending'
  AND created_at <= ?     -- now - stale_days
  AND nudged_at IS NULL   -- 每条只追问一次
ORDER BY created_at ASC
LIMIT ?
```

```
有 3 条从聊天里记下的待办还没确认：「交周报」「订会议室」…
打开墨匣确认，或直接回「建提醒 <标题>」
```

### 10.2 边界：只追问，不代劳

| Today 做法 | 本方案 | 理由 |
|---|---|---|
| 自动把候选变成提醒 | 追问后由用户决定 | 镜像错了会连带污染反馈定位（B 方案 §6.3） |
| 自动建镜像并同步 | 仅提醒一次，不写任何业务表 | P3 推送非副作用，回滚代价最低 |

**硬规则：P3 不替用户点“同步到提醒”**。那会绕过候选队列的确认语义，等于拆掉 B 方案的核心安全设计。

---

## 11. P2 + P3 共用：聚合与失败回滚

### 11.1 调度流程

```
RunProactiveAlerts(ctx, now)
  ├─ deps 不全或开关关 → return nil
  ├─ 列出绑定用户（分页 200；复用 briefing 的用户枚举函数）
  └─ 逐用户：
       ├─ d1 := ListDeadEndMirrors(tenant, owner, limit 20)
       ├─ d2 := ListStaleCandidates(tenant, owner, limit 20)
       ├─ 全为 0 → continue
       ├─ 标记：逐行 CAS（D1 用 last_alerted_at，D2 用 nudged_at）
       │    任一 CAS 失败 → 该行从本次文本剔除（别人刚追过）
       ├─ 剔除后为空 → continue
       ├─ 拼一条文本：D1 段优先（有时效语义），D2 段追加
       ├─ Pusher.PushWithRef(progress, ref=<首条命中项>)
       └─ 失败 → 逐行回滚标记（置回 NULL）
```

### 11.2 “先标后推”的取舍

两者都有问题，选用**先标、失败回滚**：

| 方案 | 优点 | 缺点 |
|---|---|---|
| 先推后标 | 推送成功才占额度 | 推送窗口内（数秒）另一副本可能同时推，重复打扰 |
| **先标后推**（选用） | 窗口内不重复；与 Claim→Push→Release 同构 | 回滚失败会丢一次追问 |

丢一次追问不致命：下次扫描时 `last_alerted_at <= now - 72h` / `nudged_at IS NULL` 仍会再次命中。而对用户而言，重复打扰（一天接到两条同样的追问）的伤害远大于少追一次。

### 11.3 用户枚举

P1 与 P2/P3 都需要“列出当前有 active 绑定的用户”。`IMBindingRepository` 现有方法都是按用户查（[im_binding.go:11](file:///D:/知识库/Know/internal/types/interfaces/im_binding.go#L11)），没有“列全部 active”。新增：

```go
// ListActiveOwners 分页列出该租户下所有 active 绑定的 (tenant, user_id)，
// 去重后返回。供主动服务枚举收件人。
ListActiveOwners(ctx context.Context, tenantID uint64, afterID string, limit int) (
    []ActiveOwner, error)
```

实现走分页游标（按 user_id 升序），而不是一次全量：主动服务每轮都要枚举，全量会让租户用户数成为启动成本。

**为什么不逐个用户查 `FindActiveBindingByUser`**：那需要先有一份用户清单，而清单本身没有来源——工作台的用户就是有绑定的用户，只能从绑定表出。

---

## 12. 安全与边界

| 项 | 规则 |
|---|---|
| 主动链路不写业务表 | 只写 `last_alerted_at` / `nudged_at` / `im_push_log` / `briefing_runs`（后两者是元数据） |
| 副作用确认 | 所有副作用（落待办、改状态、发起运行）仍只由用户回复触发，走 B/C 已有确认车道 |
| 审批通道独立 | 简报里提到待审批只用文字；真正穿透夜间的只有 `PushApproval`，不被简报“代替” |
| 打扰克制 | 全部经由 `PushPolicy`；P1 一天一条，P2/P3 每条信号只追一次 |
| 未绑定零副作用 | 无绑定用户不产生任何主动消息，`ListActiveOwners` 天然不返回他们 |
| 租户隔离 | 所有查询带 `tenant_id`，跨租户 id 视为不存在（沿用 `tools_sop.go` 口径） |
| 越权防护 | P0 的 mirror 静音按 `(tenant, owner, row_id)` 三元定位，不按全局 id |
| 日志不记正文 | detector 日志只记规模与来源，与 [todo_identify.go:123](file:///D:/知识库/Know/internal/application/service/workbench/todo_identify.go#L123) 口径一致；push_log 的 text 是用户自己的内容，用于审计，属例外且需 30 天清理 |

---

## 13. 测试策略

### 13.1 单元

| 模块 | 用例 |
|---|---|
| push 审计 | 七个 outcome 分支各写一条；审计写入失败不影响推送返回值 |
| PushWithRef | ref 落库正确；旧三方法传空 ref 行为不变 |
| QuietHours() | 默认窗口、off、跨零点窗口三种 |
| 简报装配 | 三段各空/满/超上限；全空返回空；昨夜边界（18:00 前后） |
| 简报时刻 | briefing_time 落免打扰内 → 有效时刻顺延；窗口外跳过 |
| 简报幂等 | 同日第二次 INSERT 冲突即跳过；失败删占位、下轮可重试 |
| D1 边界 | `reminders_sent=3` 且 71h → 不命中；73h → 命中；冷却中 → 不命中；终态 → 不命中 |
| D2 边界 | 3 天前 pending → 命中；2 天 → 不命中；已 nudged → 不命中；consumed/dismissed → 不命中 |
| CAS 标记 | 两副本同时标，仅一个成功；失败者文本剔除该行 |
| 静音 | `reminders_sent=-1` 不被 `DueMirrors` 扫到；重新同步恢复 0 |

### 13.2 集成

| 场景 | 断言 |
|---|---|
| 待办全链路 | 微信说待办 → 候选 → 工作台①可见 → 确认 → 待办库出行 → ②可见镜像 → 到点收推送 → ④有 `outcome=sent` 且 source_id 指向该 mirror |
| 免打扰解释 | remind_at 设 23:00 → 次日④有 `outcome=quiet_hours` |
| 静音 | 删②中某条 → 不再推送 → ①不受影响 |
| 简报 | 造 2 条到期 mirror + 1 条昨夜失败 run + 1 条未读审批 → 一条推送含三段 |
| P2 | 造 `reminders_sent=3` 且 80h 的 mirror → 次日收到追问 → 回「交了」→ 行状态与 mirror 同时更新、不再追问 |
| P3 | 造 3 条 3 天前 pending → 收到追问 → ④可查 |
| 开关 | proactive 关 → D1/D2 不出现，简报不受影响 |

### 13.3 回归

- 未绑定用户跑现有 IM 测试全集，断言无行为变化。
- 现有 `todo_reminder` / `sop.NotifyIM` 测试全过（旧 push 签名不变）。
- `proactive_enabled=false` 时不建 Job、不产生任何额外查询。
- 双副本 24 小时：无重复提示，D1 行各只追一次。

---

## 14. 实施顺序

| 步骤 | 产出 | 依赖 |
|---|---|---|
| 1 | 迁移 PG `000194/000195`、SQLite `000093/000094` | 无 |
| 2 | `im_push_log` 写入：`PushWithRef` + `push()` 全分支审计 | 1 |
| 3 | `PushPolicy.QuietHours()` | 无 |
| 4 | `IMBindingRepository.ListActiveOwners` | 无 |
| 5 | P0 三个接口：mirror 列表 / 静音 / push 日志 | 1,2 |
| 6 | 仓储：`ListDeadEndMirrors` / `MarkMirrorAlerted` / `ListStaleCandidates` / `MarkCandidateNudged` | 1 |
| 7 | SOP `ListFinishedRunsByCreator` + 通知 `ListSince` | 无 |
| 8 | `ProactiveDeps` + `WithProactive` + `startBackgroundJobs` 扩展 | 3,4 |
| 9 | P1 `RunBriefing` + briefing_runs 幂等 | 7,8 |
| 10 | P2 D1 + 聚合 + 回滚 | 6,8 |
| 11 | P3 D2（同一 Job，同一次提交） | 10 |
| 12 | 前端 `AssistantView.vue` + 路由 + 侧栏 | 5 |
| 13 | 配置项与文档 | 全部 |

**关键顺序约束**：

- 2 必须在 5 之前（审计页要有数据才可验收）；
- 8 必须在 9/10 之前（Job 入口统一）；
- 10 与 11 共用聚合逻辑，**同一次提交落地**，否则要改两遍；
- 12 可在 5 完成后并行进行。

---

## 15. 风险与回滚

| 风险 | 缓解 | 回滚 |
|---|---|---|
| 主动消息被视为骚扰 | 三个 flag 全默认关；P2/P3 每条只追一次；免打扰+预算照常 | 关 flag，Job 不建 |
| 多副本重复追问 | CAS 标记 + Redis 预算共享 | 已内置 |
| `im_push_log` 膨胀 | 30 天定期清理（复用 `Prune` 范式），`created_at` 索引 | 加清理即可 |
| 简报空内容仍发 | 空则删占位行不发 | — |
| 简报与推送重复（同一条待办既进简报又触发 D1） | 简报取“今日到期”，D1 要求“已安静 72h”，两者时间条件互斥 | 调 `dead_end_hours` |
| 回滚失败丢一次追问 | 冷却后会自动再次命中 | — |
| 反馈定位错行 | 不改 B 的定位逻辑，P2 仅提示可用回复 | 停 P2 |

---

## 16. 与 A/B/C 的关系

| 子项目 | 关系 |
|---|---|
| A（身份绑定） | P0/P1/P2/P3 全部依赖“真实用户 + 绑定”才能归属与投递；未绑定零副作用口径承接 A |
| B（墨匣助手） | P0 读候选与镜像；P2 的回复落进 B 的反馈车道；P3 追问后用户仍在 B 的确认车道上操作 |
| C（SOP 助手） | P1 汇总 SOP 终态与审批；P0 的③展示运行；不新增 SOP 工具 |

**共享三条原则**（与 B/C 一致）：有副作用的操作走确认或队列；推送克制；未绑定零副作用。本方案新增第四条：**主动链路只说不做**。

---

## 17. 需要重点审查的点

1. **审计必须覆盖被拦下的分支**（§6.1）。只记成功等于没做——“为什么没收到”才是这个页面的核心价值。
2. **`PushWithRef` 不能改变旧方法语义**。旧三方法保持签名、内部传空 ref，`sop.NotifyIM` 与 `todo_reminder` 的现有测试必须全过。
3. **静音用 `reminders_sent=-1` 而非删除行**（§5.1）。删除会丢失 push_log 的 `source_id` 回溯；重新同步时 `UpsertMirror` 的清零逻辑会自动恢复，语义自洽。
4. **D1 的 72h 门槛不能用“推满即追”替代**（§9.1）。否则变相绕过额度上限，每日预算统计失真。
5. **P1 必须在推送时刻装配**（§8.2）。顺延发送若用早点采的数据，会送出过期内容。
6. **P3 不得替用户点“同步到提醒”**（§10.2）。守住 B 方案的确认语义。
7. **`ListActiveOwners` 必须分页**（§11.3）。主动服务每轮枚举，全量会让租户用户数变成启动成本。
8. **简报与 D1 的时间条件必须互斥**（§15）。若同一条待办既进简报又触发追问，用户一天会收到两条关于同一件事的消息。
9. **`briefing_runs` 与 `im_push_log` 不能混表**（§4.5）。一个是幂等凭证（每天一行），一个是审计（每次尝试一行）。
10. **所有主动消息必须带 ref**（§6.1）。P0 的审计页四期通用，无 ref 的记录无法回溯。

---

## 18. 验收清单

1. 造 3 条 3 天前 pending 候选 → 次日 09:00 前收到一条追问（D2），四条记录（三条追问 + 一条推送）在审计页可见。
2. 造 1 条 `reminders_sent=3` 且 `remind_at` 已过 80h 的 mirror → 收到 D1 提示 → 回「交了」→ 待办行状态更新、mirror 状态变更、不再追问。
3. `briefing_time` 设 `23:30`（落免打扰内）→ 次日 08:05 左右才收到，内容为“今日”。
4. 关闭 `proactive_enabled` → D1/D2 不出现，简报不受影响。
5. `briefing_enabled=false` → 不建 Job，无任何简报查询。
6. 双副本跑 24 小时 → 审计页无重复提示，D1 行各只追一次。
7. 未绑定用户 → 四区空态 + 绑定引导，零推送。
8. 现有 `todo_reminder` / `sop.NotifyIM` 测试全过。

---

## 19. 明确不做的清单（汇总）

| 不做 | 理由 |
|---|---|
| 主动链路写业务表 | 副作用只能由用户确认产生 |
| 自动把候选变提醒 / 自动同步 | 破坏 B 方案的确认语义，错一次双倍代价 |
| 工作台内直接改待办字段 | 服务端不解析 Y.Doc，会造出第二份状态 |
| 监听外部数据 / 操作应用内部 | 越出 `ActingVia` 边界 |
| 用户自定义触发器 / 规则引擎 | P2 只上真实信号，detector 以函数扩展 |
| 简报用模型生成 | 价值是聚合与准时，不是文采；去幻觉、去失败点 |
| 微信富卡片 / 按钮 / 文本审批 | 微信 iLink 仅文本；审批统一回 Web |
| 按用户时区个性化推送时刻 | v1 全局一个时刻，多时区是后续项 |
| 在审计页“重新发送”推送 | 重发绕过幂等与预算，风险大于价值 |
| 简报日历视图 | 镜像只有 remind_at 一个时间点，画日历是假象 |

---

## 20. 代码骨架（关键签名，实施时照此展开）

### 20.1 `internal/im/push_log.go`

```go
package im

type PushOutcome string

const (
    PushOutcomeSent         PushOutcome = "sent"
    PushOutcomeQuietHours   PushOutcome = "quiet_hours"
    PushOutcomeDailyLimit   PushOutcome = "daily_limit"
    PushOutcomeUnbound      PushOutcome = "unbound"
    PushOutcomeNoChannel    PushOutcome = "no_channel"
    PushOutcomeTokenExpired PushOutcome = "token_expired"
    PushOutcomeEmptyText    PushOutcome = "empty_text"
    PushOutcomeSendError    PushOutcome = "send_error"
)

// PushRef 标识消息来源，审计页据此回溯到具体业务对象。
type PushRef struct {
    SourceType string // todo_mirror / todo_candidate / sop_run / briefing / ""
    SourceID   string
}

// PushAudit 是审计写入的窄接口；实现失败只记日志，不影响推送。
type PushAudit interface {
    Log(ctx context.Context, e PushLogEntry)
}

type PushLogEntry struct {
    TenantID  uint64
    OwnerID   string
    Platform  string
    IMUserID  string
    Kind      PushKind
    Outcome   PushOutcome
    Detail    string
    Text      string
    Ref       PushRef
    CreatedAt time.Time
}
```

> `OwnerID` 在未绑定分支拿不到（绑定不存在），此时留空串，由审计页展示为「未绑定用户」。

### 20.2 `PushService` 变更

```go
type PushService struct {
    bindings interfaces.IMBindingRepository
    channels channelsLoader
    policy   PushPolicy
    budget   *pushBudget
    audit    PushAudit   // 新增，可为 nil
    clock    func() time.Time
}

func (s *PushService) WithAudit(a PushAudit) *PushService
func (s *PushService) PushWithRef(ctx context.Context, tenantID uint64,
    platform, imUserID string, kind PushKind, text string, ref PushRef) error
```

`PushReminder/PushProgress/PushApproval` 内部改为 `PushWithRef(..., PushRef{})`。

### 20.3 仓储新增方法

```go
// interfaces/workbench_todo.go 追加
ListMirrors(ctx context.Context, tenantID uint64, ownerID string, limit int) (
    []*types.WorkbenchTodoMirror, error)
// MuteMirror 把 reminders_sent 置为哨兵值；返回 RowsAffected==0 表示行不存在。
MuteMirror(ctx context.Context, tenantID uint64, ownerID, itemID, rowID string) (bool, error)
// ListDeadEndMirrors 列出“提醒额度用尽且已静默”的未完成行。
ListDeadEndMirrors(ctx context.Context, now time.Time, quietBefore time.Time, limit int) (
    []*types.WorkbenchTodoMirror, error)
// MarkMirrorAlerted CAS 标记；false 表示已被别的副本标记。
MarkMirrorAlerted(ctx context.Context, id string, at, coolBefore time.Time) (bool, error)
// ResetMirrorAlerted 回滚标记（推送失败）。
ResetMirrorAlerted(ctx context.Context, id string) error
// ListStaleCandidates 列出超期未确认的候选。
ListStaleCandidates(ctx context.Context, before time.Time, limit int) (
    []*types.WorkbenchTodoCandidate, error)
// MarkCandidateNudged CAS 标记；false 表示已被别的副本标记。
MarkCandidateNudged(ctx context.Context, id string, at time.Time) (bool, error)
ResetCandidateNudged(ctx context.Context, id string) error
```

**注意**：`ListDeadEndMirrors` / `ListStaleCandidates` 形参里没有 tenantID —— 它们被主动 Job 全租户扫描调用，与 `DueMirrors` 同口径（[workbench_todo.go:137](file:///D:/知识库/Know/internal/application/repository/workbench_todo.go#L137) 也不带 tenant）。行里自带 `TenantID`，后续写入仍按行收口。

### 20.4 主动服务入口

```go
// proactive_job.go
func (s *AIService) RunBriefing(ctx context.Context, now time.Time) error
func (s *AIService) RunProactiveAlerts(ctx context.Context, now time.Time) error

// proactive_brief.go —— 纯函数，便于单测
type BriefingSections struct {
    DueToday []*types.WorkbenchTodoMirror
    Finished []sop.RunBrief
    Approvals []*types.Notification
}
func assembleBriefing(sec BriefingSections, date string) (string, bool) // false = 空

// proactive_detect.go —— 纯函数
func deadEndMessage(rows []*types.WorkbenchTodoMirror) (string, bool)
func staleCandidateMessage(rows []*types.WorkbenchTodoCandidate) (string, bool)
```

**为什么把装配与检测做成纯函数**：这两个是本期逻辑最密的部分（边界条件多），纯函数可以让单测不依赖数据库与模型，测试成本低一个数量级。

---

## 21. 开放问题（评审时需拍板）

| 问题 | 备选 | 建议 |
|---|---|---|
| 简报时段是否硬编码工作日 | ① 每个自然日 ② 工作日（周一至周五） | 建议 v1 只发自然日，避免引入假期日历；用户若嫌多可关 flag |
| `ListActiveOwners` 是否要按租户逐个枚举 | ① 按租户枚举（当前方案）② 全租户跨表扫 | 建议 ①：租户数可控，且跨租户扫破坏隔离 |
| D1 追问是否要附带行所在墨匣的深链 | ① 带链接 ② 只给标题与回复提示 | 建议 ②：微信仅文本，链接难点击；回复提示更实用 |
| P1 简报是否合并 P2/P3 命中项 | ① 合并为一条 ② 分成两条 | 建议 ②：简报是“今天要看什么”，追问是“有东西卡住了”，语义不同 |
| `im_push_log` 保留天数 | 30 / 90 | 建议 30，并与 `Prune` 共用触发点 |
| 是否需要「每天最多几条主动消息」的二级上限 | 沿用 `PushDailyLimit` / 新增 `proactive_daily_limit` | 建议先沿用；观察一周后再决定是否拆分 |

---

## 22. 工作量估算（供排期）

| 步骤 | 粗估 |
|---|---|
| 迁移 + types 结构体 | 0.5 天 |
| push 审计（含 8 分支测试） | 1.5 天 |
| `ListActiveOwners` + 仓储 6 个新方法 | 1 天 |
| SOP / 通知两个窄查询 | 0.5 天 |
| P1 简报（装配 + 幂等 + 时刻） | 2 天 |
| P2 D1（检测 + 聚合 + 回滚） | 1.5 天 |
| P3 D2（同一 Job） | 0.5 天 |
| P0 后端 3 接口 | 1 天 |
| P0 前端 AssistantView | 2 天 |
| 集成测试与文档 | 2 天 |
| **合计** | **约 12.5 人天** |

P0 前端可与后端并行；P2 与 P3 共用聚合逻辑，必须同一提交。

---

## 23. 与替代方案的取舍记录

调研过的其他路线及放弃理由，便于后续回溯：

| 替代方案 | 放弃理由 |
|---|---|
| 在 `notifications` 上加 `pushed_im_at` 列做审计 | 待办提醒不写 notifications，两路不对称，会漏记一半（§2） |
| 用装饰器包 PushService 做审计 | 拿不到“被拦下”的 reason（§6.1） |
| 主动链路调模型生成每期文案 | 增加失败点、成本与幻觉；模板拼装足够（§2） |
| 自动把候选变提醒（Today 路线） | 破坏 B 方案确认语义，错一次双倍代价（§10.2） |
| 删除 mirror 行来实现静音 | 丢 push_log 回溯；哨兵值可逆（§5.1） |
| 简报复用 push_log 做幂等 | 生命周期不同，重试与去重互相打架（§4.5） |
| 每个 detector 一条独立 Job | Job 数量随信号线性增长，聚合也会变复杂；一个 Job 内多 detector 更易控预算（§3.1） |
