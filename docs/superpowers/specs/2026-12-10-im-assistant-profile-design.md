# IM 超级助手：用户画像与助手工作台统一入口（P4 方案）

- 日期：2026-12-10
- 范围：把「待办库 + 记忆设置 + 洞察」三处拼图收进一个统一入口；新增结构化用户画像（人 / 事 / 物），由日常工作信息持续分析加深
- 前置：**A/B/C 已完成**；**P0–P3（助手工作台 · 简报 · 条件触发 · 候选追问）已设计**（见 [2026-12-10-im-assistant-proactive-design.md](2026-12-10-im-assistant-proactive-design.md)）
- 关系：本文**修订 P0 §7.1 的信息架构**——助手工作台从「四卡片单页」升级为「概览 / 画像 / 记录」三页 hub；P1–P3 的推送产物落在「记录」页，不改动
- 定位：三期工程之后的**理解层**，与 P0–P3 的「执行层 + 可见层」互补
- 状态：待评审

---

## 0. 背景与诊断

### 0.1 三处拼图各自的形态

| 现有能力 | 形态 | 强项 | 短板 |
|---|---|---|---|
| 记忆（`memory_items`） | 五种 kind 的**平铺短句**：profile / preference / fact / task / interest，每条 ≤300 字，带 topic、importance、supersede 链 | 抽取成熟、有 pending 确认、有 tombstone 遗忘、有向量召回 | **无法回答“我是什么样的人”**：50 条零散短句用户读不动，也无法据此让助手调行为 |
| 洞察（`insight`） | 六主题报告（思维模式、价值观、思维陷阱、价值澄清、MBTI、主要矛盾），从**归档文档**生成，有门槛（6 份报告） | 有维度、有证据、有自我说明书 | **只读文档、不读对话**；门槛高，新用户长期空白；与日常行为脱节 |
| 待办（`workbench_todo_mirror` + `sop_runs`） | 行为流 | 是**真实行为证据**（做了什么、拖了什么、多久做完） | 只被当作任务，没有被当作“了解用户”的信号 |

### 0.2 结论：缺的是一层「结构化画像」

散句（记忆）无法被读，报告（洞察）无法被日常更新。中间需要一个**结构化、可读、可编辑、持续更新**的层，这正是 Today 的「记忆页」在做的事。但直接照搬 Today 会重蹈它的两个问题：

1. **黑箱记忆**：用户看不到 AI 记住了什么、为什么记住 → 失去信任；
2. **一次性画像**：要么不更新，要么全量重算 → 要么过时，要么烧钱。

本方案的两个设计支点就是针对这两点：**每条画像必须带证据**、**增量更新而非全量重算**。

---

## 1. 目标与非目标

### 1.1 目标

1. **统一入口**：助手工作台成为「概览 + 画像 + 记录」三页 hub；记忆与洞察不再各自为战，而是作为画像的来源与下钻。
2. **结构化画像**：按 **人 / 事 / 物** 三大类组织，覆盖用户点名的维度——性格、习惯、爱好、处事方式、物质资源，以及人（自我与关系）、事（做事与关注）、物（工具与资源）。
3. **持续加深**：日常对话与工作行为（待办、SOP、引用文档）持续喂养画像，增量更新，每条可回溯证据。
4. **可读可管**：画像一屏可读；每条可编辑、可遗忘、可确认；遗忘后不再被重新推导出来。

### 1.2 非目标

| 不做 | 原因 |
|---|---|
| 新建第三份“真相”存储 | 画像只是记忆与洞察的**结构化投影**；原始句仍以 `memory_items` 为准 |
| 从对话/文档之外的数据源取料（外部应用、网页、设备） | 越出 `ActingVia` 边界（A 方案 §3.3），与 P2 非目标同口径 |
| 自动替用户做行为决策（排日程、改计划） | 画像只用于“理解与表达”，不产生副作用；副作用仍走 B/C 确认车道 |
| 健康、家庭、财务等敏感域进入画像 | 默认排除；如需纳入须显式确认（见 §10） |
| 把第三方（同事/客户）的个人隐私做进画像 | 关系域只记**协作角色**，不记对方隐私（见 §10） |
| 实时画像（每轮对话后立刻刷新） | 成本与抖动都不可控；采用去抖 + 最小间隔（§7.3） |
| 画像作为提示词强注入 | 画像走“按需读取”而非“每轮注入”，避免 persona 漂移（§9.3） |

---

## 2. 关键决策

| 议题 | 决策 | 理由 |
|---|---|---|
| 画像的存储形态 | **结构化 facet 表**（key + value + evidence + confidence），不是自由文本 | 自由文本不可编辑、不可核对、不可增量；facet 可逐条管 |
| 画像与记忆的关系 | **派生关系**：facet 的 evidence 指向 `memory_items.id` / `insight_reports.id` / 行为事件 | 不复制真相；记忆被删 → 相关 facet 证据失效 → 可重算 |
| 画像与洞察的关系 | **洞察是画像的一个来源**（重、低频），记忆是另一个来源（轻、高频） | 两者更新频率差一个数量级，必须分开调度 |
| 更新策略 | **增量**：按 evidence 指纹判断是否重算某 facet；全量重算只在手动触发 | 全量重算是 Today 的成本黑洞 |
| 置信度分层 | `≥0.75` 直接进 active；`0.4–0.75` 进 **pending 待确认**；`<0.4` 丢弃 | 与记忆 `MemoryStatusPending` 语义一致；猜错性格的代价远高于猜错一条事实 |
| 遗忘语义 | 复用 **tombstone**：用户删 facet → 写指纹，后续抽取不得复活 | 记忆已有 `memory_tombstones`；画像必须同样“删了就真删” |
| 敏感域 | 默认白名单外，需显式开启；关系域脱敏 | 记忆可记“我最近压力大”，画像不该把“抗压能力低”钉成标签 |
| 画像注入方式 | **不进每轮 system prompt**，由助手按需调用 `profile_lookup` 工具 | 避免每轮 persona 漂移与 token 成本；只在相关对话（如“帮我安排”）时取 |
| UI 归属 | 画像并入助手工作台，记忆与洞察**下钻而非复制** | 三处拼图收敛为一处入口；避免第四份状态 |
| 默认开关 | `profile_enabled` 默认 `false`；依赖 `memory.enabled` 与 `insight` 至少其一 | 无来源则无画像；与记忆同样是“管理员显式开启”口径 |

---

## 3. 总体架构

### 3.1 画像作为投影层

```
         ┌── memory_items（profile/preference/interest/fact/task）
来源 ────┼── insight_reports（六主题 + 自我说明书）
         ├── memory_topic_stats（兴趣与关注，按 hits）
         └── 行为事件（todo done/miss、sop run 终态、doc_affinity）
                     │
                     ▼  增量提取（§7）
        user_profile_facets（结构化 facet，带 evidence + confidence）
                     │
                     ▼  读取（§9）
        助手工作台 · 画像页 / 助手工具 profile_lookup / 概览摘要卡
```

**关键约束**：facet 只存“结论 + 证据指针”，具体句子永远回查来源表。这样记忆被用户删掉、洞察报告被重生成时，画像能自洽地失效或更新。

### 3.2 与 P0–P3 的关系

| 模块 | 关系 |
|---|---|
| P0 助手工作台 | 本文**扩展其信息架构**：四卡片页 → 三页 hub（概览含画像摘要卡） |
| P1 晨间简报 | 简报可增加一段「今日画像提示」（如“你今天有 3 场会，按你的习惯建议留出上午深度工作”）——**P4 落地后作为可选项**，v1 不做 |
| P2/P3 主动推送 | 推送行为本身成为画像证据（如“很少处理推送”→ 记录沟通偏好）；但**不在 P2/P3 里写入画像**，由 P4 的 Job 统一消费 |
| 记忆 / 洞察 | 作为来源，**不改其抽取逻辑**；只在抽取完成后投递一次画像刷新事件 |

### 3.3 模块边界

```
internal/types/
  user_profile.go          ← 新增：Facet 结构体、域与 facet 目录、状态常量
internal/application/repository/
  user_profile.go          ← 新增：facet 读写、证据指纹、按域列举
internal/application/service/profile/
  refresh.go               ← 新增：增量刷新主流程（消费来源 → 生成 facet upsert）
  prompt.go                ← 新增：提取提示与输出契约
  tombstone.go             ← 新增：遗忘指纹（复用 memory 的指纹算法）
  lookup.go                ← 新增：按域/关键词读取（供工具与 UI）
internal/agent/tools/
  profile.go               ← 新增：profile_lookup 工具（按需读取画像）
internal/handler/
  user_profile.go          ← 新增：画像 HTTP 入口
internal/router/
  routes_user_profile.go   ← 新增
frontend/src/views/assistant/
  AssistantLayout.vue      ← 新增：标题 + 顶部 tab + 头部绑定状态小标
  AssistantOverview.vue    ← 新增：概览（画像摘要 / 待确认 / 进行中）
  AssistantProfileView.vue ← 新增：人/事/物 画像页
  AssistantLog.vue         ← 新增：推送审计 + 明细
frontend/src/components/
  AssistantBindingModal.vue ← 新增：微信绑定弹窗（包 IMAccountBindingCard）
frontend/src/components/menu.vue
                           ← 修改：左侧一级菜单加「助手」
```

---

## 4. 画像目录（人 / 事 / 物）

这是本文最需要评审拍板的部分：**画像到底记什么**。目录按用户点名的维度组织，每个 facet 必须能落到一个明确的数据来源，否则不收录。

### 4.1 设计规则（先定规则再列目录）

1. **每个 facet 必须有可指认的证据来源**。找不到来源的维度（如“智商”“道德水平”）一律不收录。
2. **每个 facet 必须能影响助手的某个具体行为**。影响不了行为的，只是猎奇，不收录。
3. **可观察优先于可推断**。习惯（几点开会、回复多快）比性格（内向/外向）可靠；性格只在证据充分时以低置信度出现。
4. **不收录第三方隐私**。关系域只记“与谁协作、以什么角色”，不记对方性格与私事。
5. **每个 facet 都要有用户可识别的名字**，不能是内部代号。

### 4.2 人（Person）

| Facet key | 名称 | 取值形态 | 主要来源 | 影响的行为 |
|---|---|---|---|---|
| `identity.role` | 角色与职责 | 文本 | memory(profile) | 回答的专业深度、举例领域 |
| `identity.expertise` | 专业领域 | 标签列表 | memory(profile/interest) + 引用文档 | 术语使用、是否需展开基础 |
| `trait.communication` | 沟通偏好 | 枚举+说明：直接/委婉；结论先行/过程先行 | memory(preference) | 回答结构与长度 |
| `trait.decision` | 决策风格 | 枚举+说明：快速定调/反复验证 | insight(思维模式·决策速度) + memory | 是否给多个方案、是否催确认 |
| `trait.work_style` | 工作方式 | 文本：偏深度单线程/偏并行多线程 | insight(思维模式) + 行为(同期在跑几个 SOP) | 任务排布建议 |
| `habit.schedule` | 作息与节奏 | 结构：常用工作时段、会议密集时段 | 行为(日历/SOP 触发时间/待办完成时间) | 建议开会时间、简报时刻 |
| `habit.response` | 响应习惯 | 结构：对待办/推送的响应速度与模式 | 行为(mirror 完成时长、推送处理率) | 提醒频次与措辞强度 |
| `persona.personality` | 性格倾向 | 低置信度标签（来自 MBTI 倾向分析，不作类型判定） | insight(MBTI 倾向) | **仅用于措辞，不写入提示词强约束** |
| `relation.collaborators` | 协作关系 | 列表：姓名/角色/协作频率 | 行为(会议参与人、SOP 审批人) + memory(fact) | 提及某人时是否需要上下文 |

**刻意不收录**：价值观排序（insight 有，但把“成就 72 分”钉进画像既不可靠也无行为价值，保留在洞察页即可）、情绪状态（易变，属会话上下文）。

### 4.3 事（Work）

| Facet key | 名称 | 取值形态 | 主要来源 | 影响的行为 |
|---|---|---|---|---|
| `focus.current` | 当前主线 | 列表：项目/主题 + 活跃度 | memory(interest) + 近 30 天 SOP/待办 | 回答举例、优先级判断 |
| `focus.long_term` | 长期方向 | 列表 | memory(interest, hits 高) | 建议的长线取舍 |
| `task.pattern` | 做事模式 | 文本：惯用的推进方式（先调研再动手/边做边改） | 行为(SOP 节点耗时分布) + memory(task) | 拆解任务时的步骤建议 |
| `task.procrastination` | 拖延倾向 | 结构：哪类任务容易拖、拖多久 | 行为(mirror 提醒次数与完成时间差) | 主动追问的时机与语气（**直接喂给 P2**） |
| `work.recurring` | 周期性事务 | 列表：固定要做的事 | 行为(重复 SOP / 周期待办) | 主动提醒与简报内容 |
| `pref.workflow` | 流程偏好 | 文本：审批要几步、谁拍板、是否要留痕 | 行为(SOP 审批链) + memory(preference) | 发起运行前的确认方式 |

### 4.4 物（Resources）

| Facet key | 名称 | 取值形态 | 主要来源 | 影响的行为 |
|---|---|---|---|---|
| `resource.tools` | 在用的工具与系统 | 列表 | memory(fact, topic≈工具) | 给操作步骤时用对的工具 |
| `resource.assets` | 可支配的物质资源 | 列表：设备/账号/预算/场地等**用户主动提及**的 | memory(fact, 显式) | 方案可行性判断（如“这台机器跑不动”） |
| `resource.knowledge` | 手头知识与资料 | 列表：常在用的知识库/文档集 | memory(doc_affinity, hits≥2) | 引用与检索的范围 |
| `resource.constraints` | 资源约束 | 列表：时间/预算/人力限制 | memory(fact) + 行为 | 建议的现实性（如“这个排期按你的人力做不完”） |

### 4.5 不收录与敏感边界

| 不收录 | 理由 |
|---|---|
| 智商、道德水平、政治倾向、宗教信仰、性取向 | 无可靠来源，且高风险 |
| 健康状况、家庭矛盾、财务状况细节 | 敏感域；如用户主动说出，只留在 `memory_items`（用户可管），不上升为画像标签 |
| 第三方（同事/客户）的性格、能力、私事 | 关系域只记协作角色与频率 |
| 任何“打分式”人格评价 | 画像不做评分，只做描述 + 证据 |

**实现约束**：facet 目录是**代码里的白名单常量**（类似 `types.MemoryKinds`），提取模型只能从白名单选 key，不能自造。这样“不收录”的维度在机制上就写不进去，而不依赖提示词自觉。

---

## 5. 数据模型

### 5.1 迁移清单

| 编号 | 内容 |
|---|---|
| PG `000196` / SQLite `000095` | 新表 `user_profile_facets` |
| PG `000197` / SQLite `000096` | 新表 `user_profile_refresh_state`（增量刷新的游标与去抖） |

（编号接在 P0–P3 的 `000195` / `000094` 之后；若 P0–P3 尚未合并，本方案可直接取紧邻编号。）

### 5.2 `user_profile_facets`

| 字段 | 类型 | 说明 |
|---|---|---|
| id | varchar(36) | 主键 |
| tenant_id | bigint | 租户 |
| owner_id | varchar(36) | 画像主体（真实用户） |
| domain | varchar(16) | `person` / `work` / `resource` |
| facet_key | varchar(64) | 白名单 key，如 `habit.schedule` |
| value_text | text | 可读值（JSON 或纯文本，见下） |
| confidence | real | 0–1 |
| status | varchar(16) | `active` / `pending` / `archived` |
| evidence_json | jsonb | 证据指针数组（§5.3） |
| evidence_fingerprint | varchar(64) | 全部证据指针的稳定哈希，用于判断是否需重算 |
| updated_from | varchar(16) | 最近一次贡献来源：`memory` / `insight` / `behavior` |
| valid_from | timestamptz | |
| invalid_at | timestamptz | 被新值取代的时间，可空 |
| created_at / updated_at | timestamptz | |

唯一约束：`(tenant_id, owner_id, domain, facet_key) WHERE status <> 'archived'`——同一时刻同一 facet 只有一个有效值；更新走 supersede（旧的置 `invalid_at` 并归档），与记忆的 supersede 语义一致。

索引：`idx_profile_owner (tenant_id, owner_id, domain, status)`。

**为什么单表而不是按域分三表**：三域 facet 结构完全相同（key/value/evidence/confidence），分表只增加三份查询与三份代码；域的差异在目录（白名单）里表达，不在存储里。

### 5.3 `evidence_json` 形态

```json
[
  {"type":"memory","id":"mem_01H…","topic":"作息"},
  {"type":"insight","id":"report_01H…","theme":"insight-builtin-thinking"},
  {"type":"behavior","kind":"todo_done","ref":"mirror_01H…","at":"2026-12-09T10:12:00Z"},
  {"type":"behavior","kind":"sop_finished","ref":"run_01H…","at":"2026-12-08T22:03:00Z"}
]
```

**为什么存指针而不是原文**：原文在来源表里已有一份，画像里再存一份就会出现“两处不一致”。审计页点开每条画像，按指针回查原文——与 P0 推送审计的回溯方式一致。

**证据上限**：每条 facet 最多保留 12 条证据（最新优先），避免 list 型证据无限增长；`evidence_fingerprint` 基于“保留窗口内证据的 id 排序集合”计算，窗口外证据变化不触发重算。

### 5.4 `user_profile_refresh_state`

| 字段 | 类型 | 说明 |
|---|---|---|
| id | varchar(36) | 主键 |
| tenant_id / owner_id | | |
| source | varchar(16) | `memory` / `insight` / `behavior` |
| dirty | bool | 有未消费的新证据 |
| last_refresh_at | timestamptz | 上次刷新 |
| last_source_cursor | varchar(64) | 来源侧游标（记忆 latest updated_at / 洞察 latest report id / 行为事件 id） |
| inflight_at | timestamptz | 刷新任务租约，防并发 |

唯一约束：`(tenant_id, owner_id, source)`。

**这张表的作用**：把"是否有必要跑一次刷新"变成一次索引查询，而不是每次去扫三张来源表。它也是去抖的载体（§7.3）。

---

## 6. 接口

### 6.1 画像读取与管理

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/profile` | 全量画像，按域分组；含每个 facet 的 value/confidence/status/evidence 摘要 |
| GET | `/api/v1/profile/facets?domain=person` | 单域列举（下钻/分页） |
| PUT | `/api/v1/profile/facets/:id` | 用户直接改 value（改后 confidence 置 1.0、`updated_from=manual`、**不再被自动覆盖**） |
| POST | `/api/v1/profile/facets/:id/confirm` | 确认 pending facet（同记忆的 confirm 语义） |
| POST | `/api/v1/profile/facets/:id/reject` | 拒绝 pending facet（删行 + 写 tombstone） |
| DELETE | `/api/v1/profile/facets/:id` | 遗忘：删行 + 写 tombstone + 相关证据失效 |
| POST | `/api/v1/profile/refresh` | 手动触发一次刷新（异步，返回 202） |
| GET | `/api/v1/profile/summary` | 概览页摘要卡用的轻量版（每域 Top 3 + 更新时间） |

权限：与 `/workbench/todo` 同口径——owner 只从 ctx 取，`g.Viewer()` + `DenyAPIKeyPrincipal()`。

### 6.2 响应形态

```json
{ "success": true, "data": {
  "updated_at": "2026-12-10T07:55:00Z",
  "domains": {
    "person": [
      { "id":"f1","key":"trait.communication","name":"沟通偏好",
        "value":"结论先行，不喜欢铺垫",
        "confidence":0.82,"status":"active",
        "evidence_count":5,
        "evidence":[{"type":"memory","topic":"回答风格","at":"…"}] }
    ],
    "work": [ … ],
    "resource": [ … ]
  },
  "pending_count": 2
}}
```

**`name` 由服务端按白名单映射下发**，前端不硬编码中文——与 `MemoryKinds` 的展示名同口径。

### 6.3 助手工具 `profile_lookup`

```json
{
  "name": "profile_lookup",
  "description": "查询当前用户的画像（人/事/物）。当用户要求安排、规划、给建议，或需要理解其偏好时调用。不要每次都调，只在确实需要个人上下文时用。",
  "parameters": {
    "domain": {"type":"string","enum":["person","work","resource","all"]},
    "query":  {"type":"string","description":"可选的检索词，用于挑出相关 facet"}
  }
}
```

- 只读，无参数可写，天然幂等。
- **与记忆 `Recall` 的分工**：记忆是“这次提问相关的短句”，画像是“这个人的稳定结构”。两者可同时进上下文，由模型自行取舍。
- **不作为每轮注入**（§9.3）：画像不进 system prompt，只在模型主动调用时返回。这是本方案与 Today 最大的行为差异——Today 把画像常驻注入，会产生 persona 漂移；按需调用则让画像只在相关时生效。

---

## 7. 增量刷新流程

### 7.1 触发源

| 源 | 触发时机 | 写入方式 |
|---|---|---|
| memory | 抽取任务完成后（`ScheduleExtraction` 落盘后） | 仅置 `dirty=true`，不直接刷新 |
| insight | 洞察报告生成完成后 | 仅置 `dirty=true` |
| behavior | 行为事件（待办完成、SOP 终态、推送处理） | 仅追加到事件侧并置 `dirty=true` |
| manual | 用户点「刷新」 | 直接 enqueue |

**所有源都只置 dirty，不直接触发刷新**——这样一次刷新能覆盖同一时段的多源变化，避免每个源各跑一次模型。

### 7.2 刷新主流程

```
RunProfileRefresh(ctx, now)
  ├─ 找 dirty 且 inflight_at 为空/过期的 (tenant, owner)
  ├─ 抢占 inflight（CAS，与 ClaimReminder 同款）
  ├─ 逐 facet 判定是否需要重算：
  │    ├─ 收集该 facet 在当前来源窗口内的证据指针
  │    ├─ 计算 evidence_fingerprint
  │    ├─ 与库中 facet 的 fingerprint 比较
  │    ├─ 相同 → 跳过（**这是成本控制的核心**）
  │    └─ 不同 → 进入待生成集合
  ├─ 若待生成集合为空 → 清 dirty、清 inflight，结束
  ├─ 一次模型调用：把待生成的 facet key + 证据摘录交给提取提示（§7.4）
  ├─ 逐 facet upsert：
  │    ├─ pending 且已被用户 reject 的指纹 → 丢弃（tombstone）
  │    ├─ 用户手改过（updated_from=manual）→ 只更新 evidence，不改 value
  │    ├─ confidence 落到对应 status（§2 置信度分层）
  │    └─ 新值 ≠ 旧值 → supersede 旧值
  └─ 清 dirty、清 inflight、更新 last_refresh_at
```

### 7.3 去抖与成本控制

| 机制 | 参数 | 作用 |
|---|---|---|
| dirty 标记 | — | 多源变化合并为一次刷新 |
| inflight 租约 | 5 分钟 | 防并发 |
| 最小刷新间隔 | 默认 30 分钟 | 防抖；一次刷新至多一次模型调用 |
| 证据指纹 | 每 facet | 未变化的 facet 不重算，**这是省钱的根** |
| 单次待生成上限 | 默认 20 个 facet | 防一次失败要重跑全部 |
| 模型调用上限 | 每刷新 1 次 | 与 P2 的“闸门即 detector”同构：模型只在真需要时被叫 |

**与 Today 的成本差异**：Today 的记忆/画像容易变成“每次交互都跑一次”，成本随使用线性增长；本方案成本由**证据变化频率**决定，而不是会话频率。

### 7.4 提取提示契约（关键）

```
输入：
  1. 白名单 facet 目录（key + 名称 + 取值形态 + 允许来源）
  2. 待生成的 facet key 列表（仅这些允许输出）
  3. 每个 facet 的相关证据摘录（来自 memory/insight/behavior，带 id）

输出（严格 JSON）：
  [
    {"facet_key":"habit.schedule",
     "value":{"work_hours":"09:30-12:00,14:00-18:30","meeting_heavy":"周二下午"},
     "confidence":0.78,
     "evidence_ids":["mem_01H…","mirror_01H…"]}
  ]

约束（写入提示）：
  - 只能输出给定列表里的 key；列表外的输出一律丢弃；
  - evidence_ids 必须来自给定证据，不得编造；
  - 证据不足时 confidence ≤ 0.4，宁可输出低置信也不许凑；
  - 不输出任何第三方（同事/客户）的性格、能力、私事；
  - 不输出健康、家庭、财务细节为画像值；
  - value 用用户能读懂的话，不要用内部术语与代号。
```

**为什么强调 evidence_ids 必须外源**：这是防幻觉的硬闸——服务端校验每个 evidence_id 都在本次输入里，否则丢弃整条。与 `todo_feedback.go` 的“row_id 必须在本次候选里”同一口径。

---

## 8. 用户控制

### 8.1 三个动作

| 动作 | 语义 | 实现 |
|---|---|---|
| 确认 | pending → active | 同记忆 confirm |
| 拒绝 | 删 pending + 写 tombstone | 同记忆 reject |
| 遗忘 | 删 active/superseded + 写 tombstone | 记指纹，后续不得复活 |

### 8.2 手改优先

用户手改的 facet 置 `updated_from=manual`：**后续自动刷新只更新 evidence 与 confidence，不改 value**。这与“用户说了算”一致，也避免用户修改被系统悄悄冲掉——这是记忆功能失去信任最常见的方式。

要恢复自动更新，用户可点「交还给助手」（把 `updated_from` 改回来源），作为 P4 二期小功能。

### 8.3 下钻不复制

画像页每条 facet 点开 → 证据列表 → 点证据 → **跳到来源**：
- memory：跳到 `MemorySettings.vue` 对应条目；
- insight：跳到洞察报告对应主题；
- behavior：跳到待办/运行详情。

**不做“画像内再存一份原文”**——那会造出第四份状态，与 §0.1 的问题重复。

---

## 9. 助手模块：一级导航 + 页内 tab（修订 P0 §7.1）

### 9.0 位置：与墨匣同级的一级模块

助手**不是**墨匣的子模块，而是与「创作对话 / 知识库 / 墨匣 / 方案助手 / 会议室 / SOP 工作台 / 自动化 / 工具箱」并列的一级模块，放在**左侧全局导航栏**。

判断依据：

1. **输入源跨模块**：画像的证据来自记忆（全量会话）、洞察（墨匣）、行为（待办、SOP 运行、推送）。SOP 与会议室都不属于墨匣，却给画像供料；挂在墨匣下会造成认知错位。
2. **布局不同**：墨匣 `WorkbenchLayout.vue` 是「文件树 + BlockSuite 画布」，为文档编辑而生；助手是「卡片 / 列表 / 抽屉」，无文档树。硬塞需要给布局组件加“本路由不显示文件树”的分支，等于让一个组件承担两套语义。
3. **IM 是助手的一个触点，不是墨匣的功能**：微信里对话的对象是「助手」；Web 端若把它做成墨匣子页，“微信里的助手”与“网页里的助手”就成了两个层级的对象。

判定标准（若未来定位变化再复议）：**用户会不会在“不打开墨匣”的情况下用助手？** 按 A/B/C 现状（微信 IM 是首入口、SOP 独立、画像吃全量行为），答案是会 → 同级。

路由前缀相应从 `/platform/workbench/assistant/*` 改为 **`/platform/assistant/*`**。

### 9.1 信息架构：一级模块 + 页内 tab

模块内**不加二级侧栏**，用页面标题下方的**顶部 tab** 切换三个视图：

| 视图 | 路由 | 内容 | 回答的问题 |
|---|---|---|---|
| **概览** | `/platform/assistant` | ⓪ 微信绑定卡（未绑定时置顶）① 画像摘要卡（每域 Top 3）② 待确认 N 条 ③ 提醒清单入口 ④ 进行中 ⑤ 最近推送 | “现在有什么要我处理/决定” |
| **画像** | `/platform/assistant/profile` | 人 / 事 / 物 三域折叠列表；每条可编辑/确认/遗忘；待确认徽标 | “AI 现在怎么理解我” |
| **记录** | `/platform/assistant/log` | P0 的 ④ 推送审计 + 原有的 ① 候选 / ② 镜像 / ③ 运行明细 | “它最近做过什么、为什么” |

**为什么用顶部 tab 而不是二级侧栏**：三个视图共享同一个对象（助手），是同一页面的三个切面，不是并列的子功能；二级侧栏会给人以“三个独立模块”的错觉，并挤占本就有限的内容宽度。全局左栏保持模块级导航，模块内用 tab 二级切换，两级语义不混。

**为什么这样分三个视图**：三个问题分别对应“决策 / 理解 / 追溯”，粒度差一个数量级。单页四卡片会让画像被压缩成一屏摘要（用户点不进去看细节），也会让审计记录淹没在日常卡片里。

P0 原四卡片**不被删除**，而是分布到三个视图：概览放摘要与待办类，记录放明细。这是对 P0 §7.1 的修订。

### 9.1.1 IM 账号绑定：弹窗 + 头部状态小标

微信绑定是助手能力的**前置条件**（P1–P3 的所有主动推送都要求用户已绑定）。交互形态定为：

- **不固定占位**：概览页正文不放绑定卡片，把版面留给画像与待办。
- **状态在头部**：「去绑定微信 / 微信绑定」按钮**左侧**有一个紧凑状态小标。
- **操作在弹窗**：点按钮打开「微信绑定」弹窗，完成生成短码、查看倒计时、重新生成、解绑。
- **设置里完全移除**：`frontend/src/views/settings/UserProfile.vue` 中的 `IMAccountBindingCard` 挂载与 import 一并删除，不留跳转链接。

**头部三态小标**（`components/AssistBindState.vue` 或 `AssistantLayout.vue` 内联）：

| 态 | 小标 | 按钮文案 |
|---|---|---|
| 未绑定 | 灰点 +「未绑定」 | **去绑定微信** |
| 已生成短码 | 橙点 +「待验证 mm:ss」 | 微信绑定 |
| 已绑定 | 绿点 +「已绑定 wechat」 | 微信绑定 |

**弹窗结构**（`components/AssistantBindingModal.vue`，复用现有 `IMAccountBindingCard` 的逻辑或直接内嵌它）：

```
┌ 微信绑定 ───────────────────── ✕ ┐
│ 绑定后可直接在微信里与助手对话；助手会以你的
│ 网页账号身份执行操作，提醒与简报也会推到微信。
│
│ [已绑定 wechat]  绑定于 11-20 · 最近同步 今天 09:12
│
│ 重新绑定 / 首次绑定
│ ┌──────────────────────────────┐
│ │ 482913   在微信发送「绑定 482913」│
│ │          剩余 09:41 失效         │
│ └──────────────────────────────┘
│ 验证码一次性、10 分钟有效；换绑自动解除旧绑定。
├──────────────────────────────────┤
│ 解绑（红色文字）       [关闭] [生成新码] │
└──────────────────────────────────┘
```

交互约束：

1. **解绑是文字级危险操作**（红色、放左侧），不与主操作并列成按钮，降低误触。
2. 弹窗关闭后短码继续倒计时（状态在父层，不在弹窗）；重新打开仍显示剩余时间。
3. 生成新码会作废旧码（与现有后端“同用户短时重复生成即作废旧码”一致）。
4. 未绑定用户：概览其余卡片只读，并在顶部提示条说明“绑定后可在微信里收到提醒与简报”。

**实现要点（做法 A，已定稿）**：

- 新增 `frontend/src/composables/useIMAccountBinding.ts`：把卡片里的 state 与动作抽成**模块级单例**（`code` / `remaining` / `countdownText` / `bound` / `pendingVerification` / `generate` / `unbind` / `ensureLoaded`）；`AssistantLayout.vue` 与 `AssistantBindingModal.vue` 共享同一实例，故短码与倒计时跨弹窗延续。
- `IMAccountBindingCard.vue` 改为纯消费该 composable，新增 `showActions` prop（默认 `true`，设置页旧用法兼容；弹窗传 `false` 由弹窗底部承载按钮）。
- 绑定状态在 `AssistantLayout.vue` 层查询（`listIMBindings()`，`@/api/im-binding`），一次获取、供头部小标与弹窗共用；轮询间隔 60s，页面不可见时暂停。
- 弹窗内复用 `IMAccountBindingCard.vue` 的三态与倒计时逻辑，**不重写接口调用**（后端 `/api/v1/user/im-binding`、`/code`、`DELETE` 已齐全）。
- 删除 `UserProfile.vue` 中的挂载、import，以及仅被它引用的 `.user-profile-im-binding` 样式。

### 9.2 画像页布局（人 / 事 / 物）

```
┌ 画像 · 更新于 07:55   [刷新]  待确认 2 ┐
│ ┌ 人 ───────────────────────────────┐ │
│ │ 沟通偏好     结论先行，不喜欢铺垫   ⋯ │ │
│ │ 决策风格     快速定调，事后校验      ⋯ │ │
│ │ 工作方式     偏深度单线程            ⋯ │ │
│ │ 作息与节奏   ⏳ 待确认（置信度 0.62） ⋯ │ │
│ │ 性格倾向     （低置信）略偏内向/审慎   ⋯ │ │
│ ├ 事 ───────────────────────────────┤ │
│ │ 当前主线     医疗影像后端 / 重构支付    │ │
│ │ 拖延倾向     周报类平均延后 2.3 天     │ │
│ │ 周期性事务   每周一代码评审、双周汇报   │ │
│ ├ 物 ───────────────────────────────┤ │
│ │ 在用工具     PostgreSQL / Go / 飞书   │ │
│ │ 资源约束     单人开发，无专职测试      │ │
│ └───────────────────────────────────┘ │
└──────────────────────────────────────┘
```

交互规则：

- `⋯` 菜单：编辑 / 遗忘 / 交还给助手；
- 待确认行有显式标记，**不默认显示为事实**（与记忆 pending 口径一致）；
- 每条点开看证据，点证据跳来源（§8.3）；
- 页面顶部显示“更新于”，用户能判断画像新鲜度。

### 9.3 为什么画像不进每轮 system prompt

| 方案 | 优点 | 缺点 |
|---|---|---|
| 常驻注入（Today 路线） | 助手总“记得”用户 | ① 每轮 token 成本；② persona 漂移（昨天“结论先行”，今天变了，模型行为跟着抖）；③ 画像错误会每轮放大 |
| **按需工具读取**（本方案） | 只在相关时生效；成本可控；错误影响局部 | 需要模型主动调用；偶尔会漏调 |

**取舍理由**：画像的价值在“安排、规划、给建议”这类场景，而这类对话模型有明确动机去查（不查给不出好建议）。日常问答不查也无损失。用**工具描述里的触发条件**引导（“当用户要求安排、规划、给建议时调用”），比常驻注入更稳。

补充手段（P4 二期）：概览页打开时，用一个轻量路由分类器（非模型）判断当前会话是否“需要个人上下文”，需要则预注入——但仍不每轮注入。

---

## 10. 安全与隐私

| 项 | 规则 |
|---|---|
| 来源边界 | 只消费 memory / insight / 行为三源；不读外部应用（同 A §3.3） |
| 敏感域 | 健康、家庭、财务不写入画像；用户主动说出只留在记忆（用户可管） |
| 第三方隐私 | 关系域只记协作角色与频率，不记对方性格、能力、私事 |
| 评分禁令 | 不做任何人格评分；MBTI 只作文本倾向，不作类型判定 |
| 可遗忘 | 复用 tombstone 指纹；删除后不被重新推导 |
| 手改优先 | 用户改过的值不被自动覆盖（§8.2） |
| 白名单 | facet key 是代码常量，模型不能自造；不收录的维度在机制上写不进 |
| 归属 | 所有查询带 `tenant_id + owner_id`；跨租户/跨用户视为不存在 |
| 审计 | facet 的 evidence 指针可回溯到原文；画像变更记录 `updated_from` |
| 训练边界 | 画像与记忆同样不参与外部模型训练；沿用记忆的隐私口径 |

**与记忆隐私设置的联动**：记忆关闭（`memory.enabled=false`）时，画像 Job 不运行，已有 facet 只读展示并标注“记忆已关闭，画像暂停更新”；不删除，避免用户误以为被清空。

---

## 11. 调度与配置

### 11.1 调度

新增一个 Job，挂在 P0–P3 已建立的 `startBackgroundJobs` 扩展点：

```go
if cfg.Workbench.ProfileEnabled {
    jobs = append(jobs,
        scheduler.NewJob("workbench-profile-refresh", 15*time.Minute, ai.RunProfileRefresh))
}
```

**为什么 15 分钟**：画像更新不是实时需求；配合 30 分钟最小间隔，实际刷新频率由证据变化驱动，而非 tick 频率驱动。

### 11.2 配置（`WorkbenchConfig` 扩展）

| 字段 | yaml | 默认 | 说明 |
|---|---|---|---|
| `ProfileEnabled` | `profile_enabled` | `false` | 画像总开关；依赖记忆或洞察至少其一启用 |
| `ProfileMinIntervalMinutes` | `profile_min_interval_minutes` | `30` | 两次刷新最小间隔 |
| `ProfilePendingThreshold` | `profile_pending_threshold` | `0.75` | ≥ 此值直接 active |
| `ProfileDiscardThreshold` | `profile_discard_threshold` | `0.4` | < 此值丢弃 |

---

## 12. 测试策略

### 12.1 单元

| 模块 | 用例 |
|---|---|
| 指纹 | 证据窗口内 id 集合相同 → 指纹相同；窗口外变化不改变指纹 |
| 增量判定 | 无变化 facet 不进入生成集合（断言模型调用次数为 0 的用例） |
| 白名单 | 模型输出目录外 key → 整条丢弃 |
| 证据校验 | evidence_id 不在本次输入 → 整条丢弃 |
| 置信度分层 | 0.8→active；0.6→pending；0.3→丢弃 |
| 手改保护 | `updated_from=manual` 的 facet，刷新后 value 不变 |
| tombstone | 拒绝/遗忘后，相同证据再次出现不复活 |
| supersede | 新值 ≠ 旧值 → 旧行 invalid_at 非空且 status=archived |
| 敏感过滤 | 证据含健康/财务/第三方私事 → 对应 facet 不产出 |
| 记忆关闭 | `memory.enabled=false` 时 Job 直接返回 |

### 12.2 集成

| 场景 | 断言 |
|---|---|
| 对话沉淀 | 多轮说到“我习惯上午写代码”→ memory 落盘 → 15 分钟内画像出现 `habit.schedule`（pending 或 active） |
| 洞察汇入 | 生成思维模式报告 → 画像 `trait.decision` 更新，evidence 指向该报告 |
| 行为汇入 | 3 条待办连续拖延 → 画像 `task.procrastination` 出现，且 P2 的追问语气可读到它 |
| 手改 | 用户把“沟通偏好”改成“喜欢展开”→ 刷新后不改回 |
| 遗忘 | 删除 facet → 相同证据再次出现不再生成 |
| 统一入口 | 概览摘要卡 → 画像页 → 点证据 → 跳到记忆/洞察/待办对应条目 |

### 12.3 回归

- 记忆与洞察的现有测试全过（不改其抽取逻辑）。
- `profile_enabled=false` 时不建 Job、无新表查询。
- 未绑定用户无画像（无主体）。
- 画像工具未注册时，助手行为不变。

---

## 13. 实施顺序

| 步骤 | 产出 | 依赖 |
|---|---|---|
| 1 | `types/user_profile.go`：Facet 结构 + 域常量 + **facet 目录白名单** | 无 |
| 2 | 迁移 `000196/000197`（PG）、`000095/000096`（SQLite） | 1 |
| 3 | 仓储：CRUD、按域列举、指纹比较、tombstone | 2 |
| 4 | `refresh.go` 增量主流程 + `prompt.go` 提取契约 + 证据校验 | 3 |
| 5 | 来源接入：记忆/洞察抽取完成后置 dirty；行为事件置 dirty | 4 |
| 6 | 配置项 + Job 接线（`startBackgroundJobs`） | 5 |
| 7 | HTTP：读取 / 编辑 / 确认 / 拒绝 / 遗忘 / 手动刷新 / 摘要 | 3 |
| 8 | 助手工具 `profile_lookup` | 7 |
| 9 | 前端：三页 hub 改造 + `AssistantProfileView.vue` + 证据下钻 | 7 |
| 10 | 测试与文档 | 全部 |

**关键顺序约束**：

- 1 的白名单必须在 4 之前定稿——它是“不收录”的机制保证，后补等于返工；
- 3 的指纹比较要在 4 之前可用，否则无法验证“无变化不调模型”；
- 8 可在 7 完成后并行；
- 9 与 7 可并行（前端先按契约 mock）。

---

## 14. 风险与回滚

| 风险 | 缓解 | 回滚 |
|---|---|---|
| 画像错误且被当事实 | pending 机制 + 证据下钻 + 手改优先 | 关 `profile_enabled`，已有数据只读 |
| 成本随会话增长 | 证据指纹 + dirty 合并 + 30 分钟最小间隔 | 调大间隔 |
| 第三方隐私泄露 | 白名单 + 关系域脱敏 + 提示约束 | 停刷新，人工清 facet |
| 画像与记忆/洞察不一致 | 画像只存指针，原文唯一来源；不一致时回查原文 | 手动刷新重算 |
| persona 漂移 | 不进每轮 prompt，按需工具读取 | 移除工具注册 |
| 用户误以为被清空 | 记忆关闭时只读展示并标注“暂停更新” | — |
| 模型自造 facet key | 白名单校验，目录外整条丢弃 | — |
| 洞察门槛导致新用户画像是空的 | 画像不依赖洞察；记忆与行为即可产出 person/work/resource 的核心 facet | — |

---

## 15. 与 A/B/C、P0–P3 的关系

| 模块 | 关系 |
|---|---|
| A（身份绑定） | 画像主体 = 绑定后的真实用户；未绑定无画像 |
| B（墨匣待办） | 行为证据来源（完成/拖延）；画像不改 B 的任何逻辑 |
| C（SOP 助手） | 行为证据来源（运行终态、审批链、节点耗时） |
| P0（工作台） | **修订其信息架构**：四卡片单页 → 三页 hub（§9.1） |
| P1（简报） | 二期可选增强：简报加一段画像提示；v1 不做 |
| P2（条件触发） | 画像 `task.procrastination` 直接喂给 D1 的追问语气；**P2 不写画像**，由 P4 Job 统一消费 |
| P3（候选追问） | 无直接依赖 |

**共享原则**（承 A/B/C/P0–P3）：有副作用的操作走确认或队列；推送克制；未绑定零副作用；主动链路只说不做。本方案新增第五条：**画像只理解不裁决**——它影响措辞与建议，不影响权限与自动执行。

---

## 16. 明确不做（汇总）

| 不做 | 理由 |
|---|---|
| 新建第三份“真相”存储 | 画像是投影，原文唯一来源在 memory/insight |
| 常驻注入画像 | persona 漂移 + 成本 |
| 人格评分 | 无可靠来源、高风险 |
| 健康/家庭/财务进入画像 | 敏感域 |
| 第三方隐私进入画像 | 关系域只记协作角色 |
| 全量重算 | Today 的成本黑洞 |
| 从外部应用/网页取料 | 越出 ActingVia 边界 |
| 画像影响权限或自动执行 | 只理解不裁决 |
| 在画像页复制原文 | 造第四份状态 |

---

## 17. 开放问题（评审拍板）

| 问题 | 备选 | 建议 |
|---|---|---|
| `persona.personality` 是否收录 | ① 收（低置信文案）② 不收 | 建议 ①：用户点名字性格；但**只在洞察生成后才出现**，且低置信、只影响措辞 |
| 画像与洞察「自我说明书」是否合并展示 | ① 画像页嵌洞察摘要 ② 分开两个入口 | 建议 ②：洞察是“报告”，画像是“状态”，深度不同 |
| 行为事件是否新建独立事件表 | ① 直接读各业务表 ② 建 `profile_events` 归一化表 | 建议 ①：先不建，读各表；若出现第四种来源再归一（避免建了无人读的表，教训见 `MemoryDocAffinity` 注释） |
| 手改后是否支持「交还给助手」 | ① v1 不做 ② 做 | 建议 ①：v1 只保证手改不被覆盖；恢复自动化是二期 |
| `domain` 是否允许用户自定义新域 | ① 固定三域 ② 可扩展 | 建议 ①：域是产品结构，不是用户配置 |
| 置信度阈值是否需要按 facet 区分 | ① 全局 0.75/0.4 ② 每 facet 配置 | 建议 ①：先全局；观察后再调（`persona.personality` 可单独更高门槛） |

---

## 18. 工作量估算

| 步骤 | 粗估 |
|---|---|
| types + 白名单目录定稿 | 1 天 |
| 迁移 + 仓储 | 1 天 |
| 增量刷新 + 提取契约 + 证据校验 | 2.5 天 |
| 来源接入（memory/insight/behavior 置 dirty） | 1 天 |
| 配置 + Job 接线 | 0.5 天 |
| HTTP 7 个接口 | 1.5 天 |
| `profile_lookup` 工具 | 0.5 天 |
| 前端三页 hub + 画像页 + 下钻 | 3 天 |
| 测试与文档 | 2 天 |
| **合计** | **约 13 人天** |

前端与后端可并行约 3 天重叠。画像页是本方案最重的 UI，若需压缩排期，可先做「画像页只读 + 概览摘要卡」，编辑/确认/遗忘留到第二迭代。

---

## 19. 验收清单

1. 多轮对话说出“习惯上午写代码”→ memory 落盘 → 15 分钟内画像页出现 `habit.schedule`（pending/active），证据可下钻到原记忆条目。
2. 生成思维模式洞察 → `trait.decision` 更新，证据指向该报告。
3. 三条待办连续拖延 → `task.procrastination` 出现；P2 的追问文案能读到它。
4. 用户手改某条 facet → 后续刷新不改回。
5. 遗忘某条 facet → 相同证据再次出现不复活。
6. 概览摘要卡 → 画像页 → 证据 → 跳来源，全程可达。
7. `profile_enabled=false` → 不建 Job、无新表查询、助手行为不变。
8. 记忆关闭 → 画像只读并标注“暂停更新”，不删除。
9. 模型输出目录外 key 或编造 evidence_id → 整条丢弃（单测断言）。
10. 证据无变化时刷新不产生模型调用（单测断言调用次数为 0）。

---

## 20. 与 today 的对齐与偏离（一句话总结）

- **对齐**：结构化画像、工作台统一入口、持续更新、日常信息喂养。
- **偏离**：Today 用常驻注入 + 黑箱记忆 + 全量重算；本方案用 **按需工具读取 + 证据可回溯 + 证据指纹增量**。
- **理由**：三者分别解决 persona 漂移、信任、成本三个问题——都是 Today 那条路线公开可观察到的薄弱点。
