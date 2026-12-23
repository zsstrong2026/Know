# 知识编译产品化优化方案

> 关联文档：[VeKnow 对标分析](../veknow-benchmark-analysis.md) ｜ [P0 实施计划](../superpowers/plans/2026-12-23-knowledge-compilation-p0.md)
> 状态：方案定稿（Q1–Q27 已确认，待实施）
> 目标模块：知识管理 / 知识编译（新增），复用现有 Wiki、知识图谱、技能、MCP 与 Agent 体系
> 决策记录见文末「七、已确认决策」

---

## 一、背景与目标

### 1.1 现状

本项目已具备知识编译的「素材与底座」，但尚未形成可审阅、可版本化、可被 Agent 消费的产品化链路：

| 已有能力 | 代码 / 入口 | 现状 |
| --- | --- | --- |
| 自动 Wiki | [wiki_page.go](../../internal/types/wiki_page.go)、[wiki_ingest.go](../../internal/application/service/wiki_ingest.go)、[WikiBrowser.vue](../../frontend/src/views/knowledge/wiki/WikiBrowser.vue) | 文档自动生成 summary / entity / concept 页面，支持目录、双向链接、链接图谱、修订版本、lint 与问题单；检索为数据库文本匹配（PG 正则 / SQLite LIKE），`ChunkTypeWikiPage` 的向量链路尚未接通 |
| Wiki 检索与 Agent 工具 | [wiki_tools.go](../../internal/agent/tools/wiki_tools.go)、[wiki_write_page.go](../../internal/agent/tools/wiki_write_page.go)、`/api/v1/wiki-search` | Agent 可 `wiki_search` / `wiki_read_page` / `wiki_write_page` 等；Wiki ingest 支持按知识库或单个文档触发，不支持按文档文件夹触发 |
| 知识图谱 | [graph.go](../../internal/types/graph.go)、`ExtractConfig`、GraphRAG | 抽取任务仅在 `NEO4J_ENABLE=true` 时运行，结果只写 Neo4j；PG 无图谱表；`internal/application/service/graph.go` 的 `graphBuilder` 是未被调用的内存实现 |
| 技能体系 | [skill.go](../../internal/agent/skills/skill.go)、[tenant_skill_bundle.go](../../internal/application/service/tenant_skill_bundle.go)、[skill_handler.go](../../internal/handler/skill_handler.go) | 支持 ZIP / Git / ClawHub / SkillHub 安装；完整安装依赖 installer agent、可用 chat 模型与沙箱快照重建；builtin 技能只能带 `SKILL.md`，不能携带数据文件 |
| MCP / 开放能力 | [mcp_endpoint_tools.go](../../internal/types/mcp_endpoint_tools.go)、`/api/v1/skills/*` | 已有 retrieve / chat / wiki / ingest / sop 工具组与权限范围 API Key |
| 命名现状 | `frontend/src/views/artifacts/ArtifactLibrary.vue`、`/api/v1/artifacts`、SOP/会议 artifact | 已有「产物 / artifact」概念，新增编译资产需避免复用 `artifacts` 前缀 |

缺口：缺少「按业务域组织编译空间 → AI 生成编译方案 → 人工审阅 Schema 与实例 → 发布资产与版本 → 导出 / 封装 Skill」的完整产品形态；没有本体语义；Wiki 与图谱未被打包为统一资产。

### 1.2 目标

把知识编译做成**以本体语义为起点、可审阅、可版本化、可消费的产品线**：

1. **可配置**：按业务域建立编译空间，绑定文档型知识库的文档 / 文件夹范围；P0 支持一次性引用，持续导入在 P1 落地。
2. **可编译**：P0 提供「本体语义」模板——AI 生成 Schema 提案，按 Schema 抽取对象与关系实例；知识图谱模板放 P1。
3. **可审阅**：Schema 提案可编辑；实例全量待审，支持筛选后批量 / 一键通过；属性编辑保存草稿；冲突值与来源证据可见。
4. **可发布**：资产有草稿 / 已发布 / 已下线状态、版本历史、回滚、导出 JSON / YAML / ZIP；发布时生成不可变快照。
5. **可消费**：P0 导出 ZIP 供外部 Agent 直接使用；P1 接入内置 Agent、MCP 与轻量 Skill 指令包，形成「编译 → 执行 → 反馈 → 再编译」闭环。

### 1.3 设计原则

- **复用优先但尊重现状**：复用文档 chunks、模型服务、任务队列、RBAC、审计与 Langfuse；LLM Wiki 不新建生成管线，也不做独立编译资产；知识图谱不假装复用 Neo4j 抽取，P1 走独立 PostgreSQL 管线。
- **人工把关**：AI 只产出「提案 / 草稿」，P0 所有实例必须人工审阅后才能发布；Schema 与实例均带来源证据（knowledge_id / chunk_id）。
- **只读引用**：编译空间引用知识库文档，不修改源文档与源 chunk；编译产物独立存储、独立版本。
- **轻依赖**：编译产物全部落 PostgreSQL，不强制引入 Neo4j；Skill 自动安装放 P2。
- **范围收敛**：P0 只做本体语义最小闭环，用真实基线验证价值后再扩展图谱、消费工具与增量编译。

### 1.4 范围边界

**P0 不做（放 P1 / P2）**

- 不做知识图谱模板与图谱探索视图（P1，独立 PG 管线）。
- 不做 Agent 内置工具与 MCP compile 工具组（P1）。
- 不做 Skill 面板、技能目录注册与自动安装（P1 轻量指令包与注册，P2 自动安装）。
- 不做高置信度自动通过、实例合并 / 拆分（P1）。
- 不做持续导入的自动增量构建（P1；P0 保留 `mode` 与水位字段）。
- 不做组织共享（P2）；P0 空间仅 workspace / private 两档。
- 不做 Wiki 作为编译输入、Wiki 语义检索（P1 / P2）。

**本方案不做**

- 数据语义模板（指标口径、公式、维度、表字段映射、Text2SQL）——移出本方案，作为独立方向，待结构化知识库 / 表格问答立项后再设计。
- 关系型数据库 / 数仓 / 流式数据源接入与可视化 ETL（属于数据接入方向）。
- Neo4j 同步与 GraphRAG 联动（P2 可选）。
- 云端计费、售卖套餐与资源计费。

---

## 二、产品设计

### 2.1 信息架构与入口

新增一级入口「知识编译」，挂在知识管理域下（与「企业知识库」「个人知识库」并列），同时在知识库详情提供快捷入口。路由统一使用 `compile` 前缀：

- 空间列表：`/knowledge/compile`
- 空间详情（编译会话）：`/knowledge/compile/:spaceId`
- 编译资产：`/knowledge/compile/:spaceId/assets/:assetId`（避免使用 `artifacts` 路径）

**前端一级入口涉及文件**（现有菜单机制要求同步修改，漏一处菜单不渲染）：

- `frontend/src/router/index.ts`：新增路由与组件
- `frontend/src/stores/menu.ts`：`menuArr` 增加菜单项
- `frontend/src/components/menu.vue`：`TOP_MENU_PATHS`、图标映射、点击跳转逻辑
- `frontend/src/i18n/locales/*`：新增 `menu.compile` 与 `compile.*` 文案（至少 zh-CN、en-US）
- `frontend/src/config/deploymentCapabilities.ts` 与 `stores/deploymentCapabilities.ts`（如需能力位控制）

知识库详情保留 Wiki 入口；在 Wiki 页面与知识库详情提供「去编译空间」跳转入口。

### 2.2 核心概念与对象模型

| 对象 | 说明 | 关键属性 |
| --- | --- | --- |
| 编译空间 CompileSpace | 按业务域划分的编译容器 | 名称、描述、默认模型、可见性（workspace / private）、创建人、状态 |
| 引用知识 CompileSource | 空间消费的知识范围 | 文档型知识库的文档 / 文件夹；P0 仅一次性引用；`mode` / 水位字段为 P1 持续导入预留 |
| 编译任务 CompileRun | 一次编译动作 | 类型：plan / build（P1 增加 skill）；模板：ontology（P1 增加 graph）；自然语言目标、输入 Schema、状态、进度、错误、模型 |
| 编译资产 CompileAsset | 可发布的编译产物 | P0 类型：本体 Schema / 本体实例；P1 增加知识图谱；状态：draft / published / offline；当前版本、统计、来源状态 |
| 资产版本 CompileAssetRevision | 资产的历史快照元数据 | 版本号、变更说明、统计、创建人、时间；实例数据存快照表 |
| 编译实例 CompileEntity / CompileRelation | 工作区的对象 / 关系实例 | 稳定键、类型、名称、属性、草稿属性、冲突信息、来源引用、置信度、审阅状态、审阅备注 |
| 实例快照 CompileEntityRevision / CompileRelationRevision | 发布版本的不可变实例数据 | `revision_id`、资产、类型、稳定键、名称、属性、来源引用 |
| 编译 Skill CompileSkill | P1 起的技能记录 | 名称、关联资产与版本、包路径、SHA256、技能目录 ID、状态 |

### 2.3 端到端流程（P0）

```mermaid
flowchart LR
  A[新建编译空间] --> B[绑定文档型知识库<br/>文档 / 文件夹]
  B --> C[选择本体语义模板<br/>输入自然语言目标<br/>可上传提示词 / Schema]
  C --> D[Plan 任务<br/>AI 生成 Schema 提案]
  D --> E{人工审阅 Schema}
  E -- 编辑 --> E
  E -- 发布并开始构建 --> F[Build 任务<br/>Map 抽取 → Reduce 合并]
  F --> G[待审阅实例<br/>含冲突标记与来源证据]
  G --> H{逐条 / 批量审阅}
  H -- 编辑属性草稿 --> H
  H -- 发布 --> I[发布资产<br/>不可变快照 + 版本]
  I --> J[导出 ZIP / JSON / YAML]
  J --> K[外部 Agent 手动使用]
  I -. 源文档删除 / 更新 .-> L[标记来源缺失 / 已过期]
  B -. P1 持续导入增量 .-> F
  I -. P1 Agent / MCP / 轻量 Skill .-> M[平台内 Agent 消费]
```

### 2.4 编译模板

| 模板 | 阶段 | 输入 | AI 产物 | 人工审阅对象 | 发布形态 | 消费方式 |
| --- | --- | --- | --- | --- | --- | --- |
| 本体语义 | **P0** | 文档型知识库文档 + 自然语言目标（可选上传 Schema / 提示词） | 对象类型、属性、关系、约束的 Schema 提案；按 Schema 抽取对象实例与关系实例 | Schema 结构编辑；对象 / 关系实例逐条或一键审阅、属性草稿、冲突查看 | 本体 Schema 资产 + 本体实例资产（快照表 + 版本） | P0：导出 ZIP / JSON / YAML；P1：Agent / MCP / 轻量 Skill |
| 知识图谱 | P1 | 知识库文档 | 实体、关系、属性、证据片段 | 实体与关系实例审阅 | 知识图谱资产（独立 PG 管线，可选同步 Neo4j 放 P2） | P1：Agent 图谱查询；P2：GraphRAG |
| LLM Wiki | 非模板 | — | 不作为独立编译资产；P0 仅在编译空间提供跳转入口 | — | — | P1 再评估「选择 Wiki 页面作为编译输入」 |
| 数据语义 | 移出本方案 | — | — | — | — | 待结构化知识库 / 表格问答方向立项后另行设计 |

### 2.5 关键页面与交互

#### 2.5.1 编译空间列表（P0）

- 展示：空间名、描述、可见性、引用知识数、资产数、最近编译时间、状态。
- 操作：新建空间、进入、编辑、删除（二次确认，提示资产级联影响）。
- 筛选：关键词、可见性。

#### 2.5.2 空间详情（三栏会话式布局，P0）

- **左栏：编译会话**
  - 模板选择：P0 只有「本体语义」，展示一句话适用场景。
  - 自然语言输入编译目标，支持 `@` 引用文档型知识库 / 文档。
  - 上传临时提示词或 Schema 文件（DOC / DOCX / PDF / MD / TXT / JSON / YAML / TTL，最多 5 个，单个 ≤ 20MB）。
  - 会话流内展示任务卡片：Plan 进度、Schema 提案卡片（审阅 / 发布并构建）、实例审阅卡片、资产发布卡片。
- **中栏：编译画布 / 产物**
  - 展示当前任务进度与产物卡片；点击进入 Schema 编辑或实例审阅。
  - 支持取消进行中的任务。
- **右栏：引用知识与资产**
  - 引用知识：P0 为一次性添加（选择文档型知识库 / 文档 / 文件夹），显示引用文档数。
  - 资产列表：按类型、状态筛选；显示版本、更新时间、来源缺失 / 已过期徽标、上线 / 下线操作。
  - 导出入口：导出 ZIP、JSON、YAML。

#### 2.5.3 Schema 审阅页（P0）

- 结构化编辑对象类型、属性（名称、类型、是否必填、枚举、描述）、关系（起点、终点、基数、描述）与约束。
- 支持从 Schema 文件导入还原，导出 JSON / YAML（TTL 放 P1）。
- 操作：保存草稿、发布并开始构建、创建新资产 / 更新已有资产。
- 已发布 Schema 需先下线再编辑；重新发布后按稳定键重建实例，保留人工编辑与审阅状态，旧版本留历史。

#### 2.5.4 实例审阅页（P0）

- 两个页签：对象实例、关系实例。
- 列表展示：名称、类型、属性摘要、来源文档、置信度、审阅状态（待审阅 / 已通过 / 已驳回）、冲突标记。
- 支持筛选（类型、状态、来源文档）、批量通过、一键通过当前筛选范围。
- 编辑属性进入草稿态，保存草稿后才可审阅；支持查看来源 chunk 与原文定位。
- **冲突展示**：带冲突的实例显示「冲突」标签，展开可对比冲突值与各自证据；人工编辑优先。
- 审阅完成后点击「发布」，仅已通过实例写入不可变快照并生成资产新版本。

#### 2.5.5 资产管理（P0）

- 列表：名称、类型、状态（草稿 / 已发布 / 已下线）、版本、来源空间、来源状态、更新时间。
- 操作：查看、编辑草稿、发布、下线、版本历史、回滚、导出 ZIP / JSON / YAML、删除。
- **来源状态徽标**：源文档删除或更新后显示「来源缺失 / 已过期」，并列出受影响文档；不自动改写已发布资产。
- 版本历史抽屉：版本列表、变更说明、统计、回滚到指定版本（回滚生成新草稿，不直接覆盖线上）。

#### 2.5.6 P1 / P2 页面（不在 P0）

- P1：图谱探索视图（复用 `wikiGraphLayout.ts` 的布局与交互）、Skill 面板（轻量指令包、下载、技能目录注册）。
- P2：Skill 自动安装状态、组织共享配置、质量报告页。

### 2.6 与现有模块的关系

| 现有模块 | 关系 |
| --- | --- |
| 知识库 / Wiki | P0 只读引用文档型知识库的文档 / 文件夹；Wiki 仅提供跳转入口，不做资产、不建索引；P1 再评估 Wiki 页面作为编译输入 |
| 知识图谱 / GraphRAG | P0 不触碰；P1 知识图谱模板走独立 PostgreSQL 抽取与存储管线，不复用 Neo4j 抽取服务；P2 可选同步 Neo4j |
| Agent | P1 新增编译查询工具；P0 仅通过导出 ZIP 给外部 Agent 使用 |
| 技能 / 沙箱 | P0 只导出 ZIP；P1 轻量指令包与技能目录注册；P2 复用现有安装链路自动安装 |
| MCP / OpenAPI | P1 新增 compile 工具组与查询 API；P0 仅 REST 管理与导出接口 |
| 权限 / 审计 | 资产继承全部源知识库读权限；空间复用 workspace / private；操作接入现有 RBAC、审计日志与多租户隔离 |

---

## 三、技术方案

### 3.1 总体架构（P0）

```mermaid
flowchart TB
  FE[前端 知识编译页面] --> H[CompileHandler<br/>/api/v1/compile/*]
  H --> S[CompileService]
  S --> R[CompileRepository]
  S --> Q[任务队列<br/>maintenance 池 / QueueCompile<br/>compile:plan · compile:build]
  Q --> W[Compile Worker]
  W --> LLM[模型服务<br/>结构化输出]
  W --> KB[知识库 chunks / source_locator]
  R --> PG[(PostgreSQL<br/>compile_* 工作区与快照表)]
  S --> AUD[审计日志]
  S --> EXP[ZIP / JSON / YAML 导出]
```

P1 追加：独立 PG 图谱管线、Agent / MCP 工具、轻量 Skill 指令包；P2 追加：Neo4j 同步、Skill 自动安装。

### 3.2 数据模型

所有表带 `tenant_id` 与软删（按现有约定）。**迁移必须双套同时新增**：

- `migrations/versioned/000211_compile_*.up.sql / .down.sql`（PG / ParadeDB 共用，当前最新 `000210`）
- `migrations/sqlite/000108_compile_*.up.sql / .down.sql`（Lite，当前最新 `000107`）
- 同步更新 `internal/database/migration_sqlite_versioned_schema_test.go` 的表名清单与 `expectedSQLiteMigrationVersion`（107 → 108）
- 编号冲突由 `migration_source_test.go` / `migration_versions_test.go` 校验

**P0 共 9 张表**：`compile_spaces`、`compile_sources`、`compile_runs`、`compile_assets`、`compile_asset_revisions`、`compile_entities`、`compile_relations`、`compile_entity_revisions`、`compile_relation_revisions`。`compile_skills` 放 P1。

#### compile_spaces

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | varchar(36) PK | 空间 ID |
| tenant_id | bigint | 租户隔离 |
| name / description | varchar / text | 名称、描述 |
| visibility | varchar(16) | workspace / private（复用知识库可见性模式） |
| default_model_id | varchar(64) | 默认编译模型（空则用系统默认） |
| created_by | varchar(64) | 创建人 |
| created_at / updated_at / deleted_at | timestamp | 时间与软删 |

#### compile_sources

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | varchar(36) PK | 引用 ID |
| tenant_id / space_id | bigint / varchar(36) | 归属 |
| mode | varchar(16) | P0 固定 once；continuous 为 P1 预留 |
| kb_id | varchar(36) | 文档型知识库 |
| scope_type | varchar(16) | kb / folder / knowledge |
| scope_ids | jsonb | 文件夹或文档 ID 列表 |
| last_synced_at | timestamp | P1 增量使用 |
| watermark | jsonb | P1 增量水位，P0 为空 |
| status | varchar(16) | active / paused / error |

#### compile_runs

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | varchar(36) PK | 任务 ID |
| tenant_id / space_id | bigint / varchar(36) | 归属 |
| type | varchar(16) | plan / build（P1 增加 skill） |
| template | varchar(32) | ontology（P1 增加 graph） |
| prompt | text | 自然语言目标 |
| input_schema | jsonb | 上传或引用的 Schema |
| source_snapshot | jsonb | 本次任务的文档范围快照 |
| target_asset_id | varchar(36) | 更新已有资产时的目标 |
| model_id | varchar(64) | 使用模型 |
| status | varchar(16) | queued / running / succeeded / failed / cancelled |
| progress | jsonb | 阶段、总数、完成数、失败数、当前步骤 |
| error | text | 失败原因 |
| created_by / started_at / finished_at | — | 审计与耗时 |

#### compile_assets

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | varchar(36) PK | 资产 ID |
| tenant_id / space_id | bigint / varchar(36) | 归属 |
| kind | varchar(32) | ontology_schema / ontology（P1 增加 knowledge_graph） |
| schema_asset_id | varchar(36) | ontology 实例资产关联的 ontology_schema 资产 ID |
| name / description | varchar / text | 名称、描述 |
| status | varchar(16) | draft / published / offline |
| current_version | int | 当前版本 |
| content | jsonb | Schema 内容或实例资产元数据；不存全量实例 |
| stats | jsonb | 对象数、关系数、覆盖率 |
| source_refs | jsonb | 来源知识库 / 文档范围 |
| source_state | jsonb | 来源缺失 / 已过期状态与受影响文档列表 |
| published_at / created_by / updated_at | — | 审计 |

#### compile_asset_revisions

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | varchar(36) PK | 版本记录 ID |
| tenant_id / asset_id | bigint / varchar(36) | 归属 |
| version | int | 版本号（资产内唯一） |
| content | jsonb | Schema 快照或实例资产的元数据 / 统计 |
| change_summary | text | 变更说明 |
| created_by | varchar(64) | 操作人 |
| created_at | timestamp | 时间 |

#### compile_entities / compile_relations（工作区，唯一真源）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | varchar(36) PK | 实例 ID |
| tenant_id / asset_id | bigint / varchar(36) | 归属资产 |
| stable_key | varchar(512) | 实体 = 类型 + 规范化名称；关系 = 类型 + 源 / 目标稳定键 |
| entity_type / relation_type | varchar(128) | 对应 Schema 类型 |
| name / label | varchar(512) | 名称 |
| aliases | jsonb | 别名列表 |
| properties | jsonb | 当前属性值（人工编辑优先） |
| draft_properties | jsonb | 审阅中的属性草稿；为空表示无草稿 |
| conflicts | jsonb | 冲突属性与候选值 / 证据 |
| source_entity_id / target_entity_id | varchar(36) | 关系端点（关系表） |
| source_refs / chunk_refs | jsonb | 来源文档与切片证据 |
| confidence | numeric | 置信度 |
| review_status | varchar(16) | pending / approved / rejected |
| review_note | text | 审阅备注 |
| created_at / updated_at | timestamp | 时间 |

#### compile_entity_revisions / compile_relation_revisions（发布快照，不可变）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | varchar(36) PK | 快照行 ID |
| tenant_id / asset_id / revision_id | bigint / varchar(36) / varchar(36) | 归属与版本 |
| stable_key / entity_type / relation_type | varchar | 稳定键与类型 |
| name / label / properties | — | 发布时的最终值 |
| source_entity_key / target_entity_key | varchar(512) | 关系端点稳定键 |
| source_refs / chunk_refs | jsonb | 证据 |
| confidence | numeric | 置信度 |
| created_at | timestamp | 时间 |

索引：`(revision_id, entity_type)`、`(revision_id, stable_key)`、`(revision_id, relation_type)`。

#### compile_skills（P1）

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| id | varchar(36) PK | 记录 ID |
| tenant_id / space_id | bigint / varchar(36) | 归属 |
| name / description | varchar(255) / text | Skill 名与描述 |
| asset_ids | jsonb | 关联资产与版本 |
| version | varchar(64) | Skill 版本 |
| bundle_path / sha256 | varchar / varchar(64) | 包存储位置与校验 |
| catalog_id | varchar(36) | 技能目录 ID |
| status | varchar(16) | building / ready / failed |
| created_by / created_at | — | 审计 |

### 3.3 后端模块与代码落点

新增独立包，避免把编译逻辑塞进 `wiki_page.go`：

```
internal/
  types/
    compile.go                 # 实体、请求响应、枚举、状态机
  application/
    service/compile/
      service.go               # 空间 / 来源 / 资产 / 版本 编排
      plan.go                  # Plan：模板 + 提示词 + Schema 生成
      build.go                 # Build：Map/Reduce 抽取、稳定键合并、冲突
      review.go                # 审阅、属性草稿、发布快照
      export.go                # ZIP / JSON / YAML 导出
      templates/ontology/      # 本体语义提示词与 Schema 校验
    repository/
      compile_space.go
      compile_source.go
      compile_run.go
      compile_asset.go
      compile_entity.go
  handler/
    compile.go                 # REST 接口
  router/
    routes_compile.go          # 路由、RBAC 与 API Key 能力
  container/container.go       # DI 装配
  types/task.go                # 新增 QueueCompile 与 compile:plan / compile:build
  router/task.go               # 注册任务处理器
  router/sync_task.go          # Lite / 同步执行器注册（必须）
migrations/
  versioned/000211_compile_*.sql
  sqlite/000108_compile_*.sql
```

**任务队列（复用 maintenance 池，不新建 worker 池）**

- `internal/types/task.go`：在 `queueDefinitions` 中为 `WorkerPoolMaintenance` 增加 `QueueCompile`（类似 `QueueMeeting` 的独立队列复用模式）；新增 `TypeCompilePlan = "compile:plan"`、`TypeCompileBuild = "compile:build"` 及 payload。
- `internal/router/task.go`：在 `mux.HandleFunc` 注册两个任务处理器；无需新增 asynq server。
- `internal/router/sync_task.go`：在 `RegisterSyncHandlers` 注册，保证 Lite 模式可用。
- 进度：写 `compile_runs.progress`，前端轮询 `GET /api/v1/compile/runs/:id`（沿用现有 `setInterval` 轮询模式，无需 Redis 进度键）。

**复用点**

- **文档与切片**：按 `knowledge_id` 读取现有 chunks 与 `source_locator`；抽取结果写 `source_refs` / `chunk_refs`；只允许文档型知识库。
- **模型调用**：使用现有 chat 模型服务与结构化输出能力；写入 Langfuse trace（token、耗时）。
- **权限**：读接口 `Viewer` + API Key `retrieve`；写接口 `Contributor+` + API Key `ingest`；读取源知识库复用 `KBAccessRead` 思路；路由通过 `apiKeyGroup` 声明，满足默认拒绝中间件。
- **审计**：注入 `interfaces.AuditLogService`，在业务成功后调用 `Log`；在 `types/audit_log.go` 新增 `compile.*` 动作常量（`service/compile` 子包不能调用 `service` 包私有 helper）。
- **不修改**：现有 Wiki ingest、Wiki 检索、Neo4j 图谱抽取、技能安装链路在 P0 均不改动。

### 3.4 编译流水线（P0）

#### 3.4.1 Plan 阶段

1. 读取模板（ontology）、自然语言目标、引用知识范围、上传的提示词 / Schema。
2. 采样知识内容（文档摘要、目录结构、代表性 chunk；控制 token 预算）。
3. 调用模型生成 Schema 提案，强制 JSON Schema 输出；解析失败时做一次修复重试。
4. 校验：对象 / 关系引用完整性、类型合法性、命名规范、层级深度上限；不合法字段剔除并记录告警。
5. 保存为 `ontology_schema` 草稿资产（版本 0），任务卡片返回「审阅」入口。
6. 人工审阅后「发布并开始构建」：`ontology_schema` 资产发布新版本，同时创建或更新关联的 `ontology` 实例资产（`schema_asset_id` 指向 Schema 资产），触发 Build 任务（`target_asset_id` 指向实例资产）。

Schema 提案示例：

```json
{
  "objects": [
    {
      "name": "Device",
      "label": "设备",
      "description": "生产设备或车辆设备",
      "attributes": [
        { "name": "model", "label": "型号", "type": "string", "required": true },
        { "name": "status", "label": "状态", "type": "enum", "enum": ["运行", "停机", "维修"] }
      ]
    }
  ],
  "relations": [
    {
      "name": "located_in",
      "label": "位于",
      "from": "Device",
      "to": "Workshop",
      "cardinality": "many_to_one",
      "description": "设备所在车间"
    }
  ]
}
```

#### 3.4.2 Build 阶段

参考 [wiki_ingest.go](../../internal/application/service/wiki_ingest.go) 的批处理与并发控制：

1. **任务准备**：冻结引用知识快照（文档 ID 列表 + 版本 / 更新时间）；按文档分批（批次大小可配置）。
2. **Map**：按文档并发抽取候选对象实例、关系实例与证据片段；Prompt 携带 Schema 约束与示例；每条结果必须带 `source_refs` 与 `chunk_refs`。
3. **Reduce**：
   - 实体稳定键 = `类型 + 规范化名称`（大小写、空白、全角 / 半角归一；别名归并）。
   - 关系稳定键 = `关系类型 + 源稳定键 + 目标稳定键`。
   - 属性冲突：人工编辑优先；否则取证据数最多或置信度最高的值，冲突候选写入 `conflicts` 并进入待审。
4. **入库**：实例写入 `compile_entities` / `compile_relations`，初始 `review_status=pending`；更新任务进度。
5. **容错**：单文档失败可重试；批次可取消；任务失败保留已完成实例，重试时跳过已成功文档。
6. **重建**：P0 仅支持手动重建（一次性引用）；重建按稳定键合并，保留已通过状态与人工编辑；P1 再增加持续导入自动增量（监听 / 水位扫描，仅处理变更文档）。

#### 3.4.3 Review 与发布阶段

- 审阅操作仅改变 `review_status`；属性编辑先写 `draft_properties`，保存草稿后才可审阅；人工编辑优先于模型抽取。
- 一键通过仅对当前筛选范围内 `pending` 实例生效。
- 发布：只将 `approved` 实例复制到 `compile_entity_revisions` / `compile_relation_revisions`（带新 `revision_id`，归属 `ontology` 实例资产）；`pending` / `rejected` 保留在工作区；`compile_asset_revisions` 只存该实例资产的元数据与统计；`current_version` 自增，状态置为 `published`。
- Schema 演进：已发布 Schema 先下线再编辑；重新发布后按稳定键重建实例，保留人工编辑与审阅状态，旧版本留历史。
- 来源变化：源文档删除或更新后，已发布资产保持不可变快照，更新 `compile_assets.source_state` 并展示「来源缺失 / 已过期」；不自动改写或删除已发布版本。
- 回滚：回滚到历史版本生成新草稿，不直接覆盖线上。

#### 3.4.4 导出阶段（P0）

- **ZIP 导出**（自包含技能包，不含脚本）：

```text
compile-<space-slug>-<asset-slug>/
  SKILL.md                      # frontmatter: name / description / slug；正文：数据结构、读取方式、引用要求
  manifest.json                 # 资产清单、版本、来源空间、生成时间
  schema.json                   # 本体 Schema
  schema.yaml
  entities.jsonl                # 已发布对象实例（来自快照表）
  relations.jsonl               # 已发布关系实例（来自快照表）
```

- 直接导出 JSON（Schema + 已发布实例 + 来源引用）与 YAML（Schema）。
- TTL 导出放 P1。

### 3.5 API 设计

| 方法 | 路径 | 说明 | 权限 | 阶段 |
| --- | --- | --- | --- | --- |
| GET/POST | `/api/v1/compile/spaces` | 空间列表 / 创建 | Viewer / Contributor+ | P0 |
| GET/PATCH/DELETE | `/api/v1/compile/spaces/:id` | 空间详情 / 更新 / 删除 | Viewer / Owner+ | P0 |
| GET/POST | `/api/v1/compile/spaces/:id/sources` | 引用知识列表 / 添加（仅文档型 KB） | Viewer / Contributor+ | P0 |
| DELETE | `/api/v1/compile/sources/:source_id` | 移除引用 | Contributor+ | P0 |
| POST | `/api/v1/compile/spaces/:id/runs` | 创建任务（plan / build） | Contributor+ | P0 |
| GET | `/api/v1/compile/runs/:id` | 任务状态与进度 | Viewer+ | P0 |
| POST | `/api/v1/compile/runs/:id/cancel` | 取消任务 | Contributor+ | P0 |
| GET | `/api/v1/compile/spaces/:id/assets` | 资产列表 | Viewer+ | P0 |
| GET/PATCH/DELETE | `/api/v1/compile/assets/:id` | 资产详情 / 草稿编辑 / 删除 | Viewer+ / Contributor+ | P0 |
| POST | `/api/v1/compile/assets/:id/publish` | 发布（创建新资产或更新已有） | Contributor+ | P0 |
| POST | `/api/v1/compile/assets/:id/offline` | 下线 | Contributor+ | P0 |
| GET | `/api/v1/compile/assets/:id/revisions` | 版本历史 | Viewer+ | P0 |
| POST | `/api/v1/compile/assets/:id/revert` | 回滚到指定版本（生成草稿） | Contributor+ | P0 |
| GET | `/api/v1/compile/assets/:id/export?format=zip\|json\|yaml` | 导出 | Viewer+ | P0 |
| GET | `/api/v1/compile/assets/:id/entities` / `relations` | 工作区实例列表（筛选、分页） | Viewer+ | P0 |
| PATCH | `/api/v1/compile/entities/:id` / `relations/:id` | 编辑属性草稿 | Contributor+ | P0 |
| POST | `/api/v1/compile/assets/:id/review` | 批量 / 一键审阅 | Contributor+ | P0 |
| POST | `/api/v1/compile/sources/:source_id/sync` | 触发增量同步 | Contributor+ | P1 |
| GET | `/api/v1/compile/assets/:id/export?format=ttl` | TTL 导出 | Viewer+ | P1 |
| POST | `/api/v1/compile/assets/:id/query` | 资产查询（Agent / MCP 共用） | Viewer+（API Key 走 retrieve） | P1 |
| GET/POST | `/api/v1/compile/spaces/:id/skills` | Skill 列表 / 生成 | Viewer+ / Contributor+ | P1 |
| GET | `/api/v1/compile/skills/:id/download` | 下载 Skill ZIP | Viewer+ | P1 |
| POST | `/api/v1/compile/skills/:id/install` | 安装到沙箱配置 | Admin | P2 |

RBAC 与 API Key 约定：

- 读接口 `Viewer` + API Key `retrieve`；写接口 `Contributor+`（空间归属校验）+ API Key `ingest`。
- 读取源知识库内容复用 `KBAccessRead` / `KBAccessWrite` 思路。
- **资产查询 / 导出 / 读取**校验调用者对**全部源知识库**的读权限；私有知识库只能进入私有编译空间。
- 所有路由通过 `apiKeyGroup` 显式声明能力，满足默认拒绝中间件；新增路由需同步 `router_api_key_capabilities_test.go` 等测试。

### 3.6 资产消费

#### 3.6.1 P0：ZIP / JSON / YAML 导出

- ZIP 为自包含技能包，外部 Agent 手动安装或读取 `assets` 数据文件。
- `SKILL.md` 说明数据结构、字段含义、引用来源要求；不携带查询脚本（Q25）。

#### 3.6.2 P1：Agent 工具、MCP 与轻量 Skill

- 内置 Agent 工具：`compile_list_assets`、`compile_get_schema`、`compile_query_entities`、`compile_query_relations`。
- MCP `compile` 工具组：`compile_list_assets`、`compile_query_asset`。
- 轻量 Skill 指令包：仅 `SKILL.md` 说明调用 MCP / REST 工具；需要离线数据时再导出 P0 自包含 ZIP。
- 技能目录注册与下载；自动安装放 P2。

#### 3.6.3 导出格式

- **ZIP**：见 3.4.4，仅含 6 个文件，不含脚本与 Wiki 目录。
- **JSON**：Schema + 已发布实例 + 来源引用。
- **YAML**：Schema 可读配置。
- **TTL（P1）**：Schema 与实例转为 RDF Turtle。

### 3.7 权限、多租户与审计

- 所有查询强制 `tenant_id` 过滤；跨租户访问返回 404。
- 空间可见性复用 workspace / private；私有空间仅创建者可见；P0 不做组织共享。
- 资产继承全部源知识库读权限：查询、导出、读取实例前校验调用者对全部源 KB 的读权限；私有 KB 只能进入私有空间。
- 资产发布 / 下线、Schema 修改、实例审阅记录操作人与时间；接入现有 `AuditLogService`。
- 删除空间：级联清理来源、任务、资产、版本、工作区实例与快照；P1 起同时清理 Skill 记录。
- 源文档删除 / 更新：只标记 `source_state` 并提示重编，不自动删除已发布资产。

### 3.8 前端实现

**P0 目录**

```
frontend/src/views/compile/
  CompileSpaces.vue             # 空间列表
  CompileSpaceView.vue          # 三栏会话页
  components/
    CompileComposer.vue         # 模板选择、目标输入、@知识、文件上传
    CompileTaskCard.vue         # 任务进度与产物卡片
    SchemaEditor.vue            # 对象/属性/关系编辑
    InstanceReviewTable.vue     # 对象/关系实例审阅（含冲突标签）
    AssetList.vue               # 资产列表（含来源状态徽标）
    AssetRevisionDrawer.vue     # 版本历史与 diff
frontend/src/api/compile/       # API 客户端与类型
```

**入口改造**：`router/index.ts`、`stores/menu.ts`、`components/menu.vue`（`TOP_MENU_PATHS`、图标、点击跳转）、i18n（`menu.compile`、`compile.*`，至少 zh-CN / en-US）、capability 配置（如需）。

**复用**：修订抽屉交互（`WikiRevisionDrawer.vue`）、会话流与上传组件、现有对话页轮询模式。

**P1**：`CompileGraphView.vue`（复用 `wikiGraphLayout.ts` / `wikiGraphViewport.ts`）、`CompileSkillPanel.vue`。

---

## 四、分期实施

> 分期按能力依赖排序，不绑定具体工期。

### P0：本体语义最小闭环

**范围**

- 数据库迁移：versioned `000211` + sqlite `000108`，9 张 P0 表；更新 SQLite 迁移测试。
- 编译空间 CRUD（workspace / private）、引用知识（仅文档型知识库的文档 / 文件夹，一次性引用）、任务框架与进度。
- 模板：本体语义（Plan 生成 Schema 提案 + Schema 编辑 + 发布 + Build 抽取 + 实例审阅 + 冲突裁决）。
- 发布：不可变快照表、资产版本、下线 / 回滚、来源缺失 / 已过期标记。
- 导出：ZIP（6 文件，无脚本）、JSON、YAML。
- 前端：空间列表、空间详情三栏、Schema 编辑、实例审阅、资产列表与版本抽屉。
- 任务队列：复用 maintenance 池 + `QueueCompile`，注册 Redis 与 Lite 两套处理器。

**验收标准**

1. 可创建空间、绑定文档型知识库的文档 / 文件夹，输入自然语言目标后生成 Schema 提案。
2. Schema 可编辑、发布并触发 Build；实例均带来源文档与 chunk 证据（证据覆盖率 100%）。
3. 实例全量待审；支持筛选后批量 / 一键通过；属性编辑保存草稿后才能审阅；冲突标签可见。
4. 仅已通过实例进入发布快照；可查看版本历史并回滚为草稿；已发布资产不可被工作区重建改写。
5. Schema 下线编辑重新发布后，按稳定键重建并保留人工编辑 / 审阅状态，旧版本留历史。
6. 源文档删除 / 更新后，资产显示「来源缺失 / 已过期」及受影响文档，不自动删除。
7. 资产查询 / 导出校验调用者对全部源知识库的读权限；私有知识库只能进入私有空间；跨租户 404。
8. 任务可取消、失败可重试、进度可见；Lite 与标准模式均可运行。
9. 导出 ZIP 恰好包含 `SKILL.md`、`manifest.json`、`schema.json`、`schema.yaml`、`entities.jsonl`、`relations.jsonl`。
10. 价值基线：Schema 覆盖率 = 被至少一个对象 / 关系覆盖的源文档数 ÷ 引用文档总数；每空间抽样 50 条实例（覆盖主要对象与关系类型），2 名评审人独立标注，记录准确率与单条审阅耗时。

### P1：图谱、消费与效率

**范围**

- 独立 PostgreSQL 知识图谱模板（抽取、存储、审阅；不依赖 Neo4j）与图谱探索视图。
- 持续导入自动增量：监听或水位扫描，仅处理变更文档；保留 `mode=continuous` 与水位。
- Agent 内置工具与 MCP `compile` 工具组；资产查询 API。
- 轻量 Skill 指令包 + 技能目录注册 / 下载；TTL 导出。
- 高置信度自动通过开关（默认关）；实例合并 / 拆分。
- 评估 Wiki 页面作为编译输入。

**验收标准**

1. 图谱模板可独立运行（无需 Neo4j），图谱视图可展示节点、关系、属性并联动实例列表。
2. 源文档新增 / 更新后增量构建正确，未变更文档不重复编译。
3. Agent 与 MCP 工具可查询已发布资产，权限与源知识库范围校验生效。
4. 轻量 Skill 指令包可注册、下载并被 Agent 使用；TTL 导出可用。
5. 自动通过开关默认关闭；开启后仅高置信度实例自动通过，其余仍待审。
6. 合并 / 拆分可操作并写入审计，关系端点随合并正确重连。

### P2：深化与集成

**范围**

- 知识图谱与 Neo4j / GraphRAG 联动（可选同步与检索加权）。
- Skill 自动安装到沙箱配置（复用现有安装链路，依赖 installer 模型与快照重建）。
- Wiki 作为编译输入与语义检索（优先升级 Wiki 检索本身）。
- 组织共享、质量报告页、行业模板与预置 Schema、SOP / 会议 / 工作台引用入口。

**验收标准**

1. 可选开启 Neo4j 同步后，GraphRAG 可检索编译图谱。
2. Skill 自动安装成功后 Agent 可在沙箱内使用；失败可回退。
3. 质量报告可按资产展示关键指标与低质量实例清单。
4. 至少 2 个行业模板可一键创建空间并生成初始 Schema。

---

## 五、质量评估与验收指标

| 维度 | 指标 | 阶段 | 目标 / 说明 |
| --- | --- | --- | --- |
| 流程完整性 | 端到端链路成功率 | P0 | 建空间 → 绑定 → Plan → Schema 审阅 → Build → 实例审阅 → 发布 → 导出 全链路可完成 |
| Schema 质量 | Schema 覆盖率 | P0 | 被至少一个对象 / 关系覆盖的源文档数 ÷ 引用文档总数；记录基线 |
| 实例质量 | 来源证据覆盖率 | P0 | 已发布实例 `source_refs` 与 `chunk_refs` 非空率 100% |
| 实例质量 | 抽样准确率 | P0 | 每空间抽样 50 条（覆盖主要对象与关系类型），2 名评审人独立标注 |
| 审阅效率 | 单条审阅耗时 / 批量操作 | P0 | 记录单条审阅耗时基线；批量 / 一键通过可用，属性草稿不丢失 |
| 版本正确性 | 发布 / 回滚一致性 | P0 | 回滚生成草稿，不直接覆盖线上；快照表不可变 |
| 来源一致性 | 来源缺失 / 过期标记 | P0 | 源文档删除 / 更新后标记准确，已发布资产不被自动改写 |
| 增量正确性 | 变更文档触发率 | P1 | 新增 / 更新文档被增量处理，未变更文档不重复编译 |
| 图谱质量 | 图谱连通度 / 类型覆盖 | P1 | 抽样评估，支持人工修订 |
| 消费效果 | Agent 引用率 | P1 | 问答命中编译资产的回答带来源引用 |
| 稳定性 | 任务可取消、失败可重试 | P0 | 单文档失败不影响整批；重试跳过已完成 |
| 安全 | 租户与权限隔离 | P0 | 跨租户 404；资产校验全部源知识库读权限；私有空间隔离 |

### P4 验证基线与结果（2026-12-23）

| 项目 | 基线 / 验证结果 |
| --- | --- |
| 标准模式 / Lite 编译全链路 | `scripts/compile_e2e/run_standard.ps1`、`run_lite.ps1` 通过（含 Wiki 语义检索与重建索引步骤） |
| 浏览器级回归 | `scripts/compile_e2e/run_browser.ps1` 7 组核心场景通过（空间列表、Schema 导入、上传、证据/冲突/合并拆分、图谱、共享、Skill、引用跳转） |
| Wiki 全量向量索引 | 321 页大库中最早语义相关页面可召回；固定评测集 `keyword=3/4 → hybrid=4/4`；更新/归档/删除无幽灵结果，重建可恢复 |
| 编译图谱检索加权 | `COMPILE_GRAPH_BOOST=1.5` 时无重排编译切片 `0 → 0.75`、有重排 `0.6 → 0.9` 并提升排序；关闭或无编译节点行为不变 |
| 消费效果指标 | 查询/工具埋点实时聚合；Agent 引用率口径可复算（单测命中引用 1/2 轮 = 0.5）；租户隔离与来源筛选通过 |
| 真实文件解析 | DOCX 提取 `Fixture Document` / `Plain paragraph`，PDF 提取 `Compile material: Product A price 100 CNY`；HTTP multipart 上传 E2E 通过（链接 anydoc 构建） |
| 模型桩与评测 | 标准 / Lite / 浏览器回归共用 loopback OpenAI 兼容嵌入与对话桩；GraphRAG 实体抽取、编译图谱召回与加权回归用例通过 |

---

## 六、风险与应对

| 风险 | 影响 | 应对 |
| --- | --- | --- |
| 模型输出 Schema / 实例不稳定 | 提案不可用、实例噪声大 | JSON Schema 强约束 + 解析修复重试 + 人工审阅 + 证据引用 + 抽样评估 |
| 编译成本与耗时高 | 大批量文档编译慢、Token 消耗大 | 分批并发、Map/Reduce 控制、内容采样、模型可配置、任务上限与取消 |
| 双套迁移遗漏 | Lite 启动失败或 CI 失败 | versioned 与 sqlite 同时新增迁移，更新 SQLite 表名与版本断言测试 |
| 图谱复用假设错误 | 方案承诺与代码事实冲突 | P1 独立 PG 管线，不依赖 Neo4j；P2 再做可选同步 |
| Skill 安装链路重 | 误估交付成本 | P0 只导出 ZIP；P1 轻量指令包 + 目录注册；P2 自动安装 |
| 权限继承缺失 | 跨用户越权泄露 | 资产校验全部源 KB 读权限；私有 KB 只能进私有空间 |
| 命名冲突 | 与 artifacts 混淆 | 统一 `compile` / `compile-assets` / `compile_assets` 前缀 |
| 范围膨胀 | P0 迟迟无法验证价值 | P0 仅本体语义最小闭环；图谱、数据语义、自动增量、合并拆分后置 |
| 前端入口遗漏 | 菜单不渲染 | 按清单同步修改 router、menu store、menu 组件、i18n 与测试 |

---

## 七、已确认决策（Q1–Q27）

| 编号 | 决策项 | 结论 |
| --- | --- | --- |
| Q1 | 产品入口 | 一级入口「知识编译」+ 知识库快捷入口 |
| Q2 | P0 范围 | 本体语义最小闭环；LLM Wiki 只读引用；Skill 仅导出 ZIP；图谱、数据语义后置 |
| Q3 | 权限继承 | 资产继承全部源知识库读权限；私有知识库只能进入私有编译空间 |
| Q4 | 命名与路由 | 统一 `compile` / `compile-assets` / `compile_assets` |
| Q5 | 队列与 Worker 池 | 复用 `WorkerPoolMaintenance` + 新增 `QueueCompile`，不新建 worker 池 |
| Q6 | 数据模型主从 | 实例表为工作区唯一真源；发布生成不可变快照；重建按稳定键合并并保留人工审阅 / 编辑 |
| Q7 | 图谱技术路线 | 独立 PostgreSQL 抽取与存储管线，不依赖 Neo4j；Neo4j 同步放 P2 |
| Q8 | 数据语义排期 | 移出本方案，作为独立方向 |
| Q9 | Skill 交付形态 | P0 自包含 ZIP 导出；P1 轻量指令包 + MCP；P2 自动安装 |
| Q10 | LLM Wiki 定位 | 不作为独立编译资产，仅引用来源 / 跳转入口 |
| Q11 | P0 引用知识范围 | 仅文档型知识库的文档 / 文件夹 |
| Q12 | 稳定键与重建合并 | 实体 = 类型 + 规范化名称（含别名）；关系 = 类型 + 源 / 目标键；人工编辑优先 |
| Q13 | 审阅强制程度 | P0 全量待审 + 批量 / 一键；P1 增加高置信度自动通过开关（默认关） |
| Q14 | P0 价值验证指标 | 功能闭环 + Schema 覆盖率、证据覆盖率 100%、抽样准确率与审阅耗时基线 |
| Q15 | Schema 演进 | 先下线再编辑，重新发布后按稳定键重建；旧版本留历史 |
| Q16 | 属性冲突裁决 | 人工编辑优先；否则取证据数最多或置信度最高的值；冲突值记录并进入待审 |
| Q17 | 合并 / 拆分 | P0 不做，放 P1 |
| Q18 | P0 页面范围 | 空间列表 + 空间详情三栏 + Schema 编辑 + 实例审阅 + 资产列表 / 版本 / 导出 ZIP；不含图谱视图、Skill 面板、MCP 设置 |
| Q19 | 源文档删除 / 变更 | 已发布资产保持不可变快照，标记「来源缺失 / 已过期」，不自动删除 |
| Q20 | Wiki 在编译空间的交互 | P0 仅跳转入口，不作为编译输入；P1 再评估 |
| Q21 | 空间可见性与共享 | 复用 workspace / private；P0 不做组织共享 |
| Q22 | P1 / P2 拆分 | P1 = 独立 PG 图谱 + Agent/MCP + 轻量 Skill 指令包 + 自动通过开关 + 合并拆分 + TTL；P2 = Neo4j 同步、Skill 自动安装、Wiki 输入与语义检索、组织共享 |
| Q23 | 冲突与过期的 UI | 审阅页「冲突」标签与冲突值对比；资产列表 / 详情「来源缺失 / 已过期」徽标与受影响文档；不新增独立页面 |
| Q24 | P0 验收抽样口径 | 每空间抽样 50 条实例，2 名评审人独立标注；Schema 覆盖率按被覆盖源文档数 ÷ 引用文档总数 |
| Q25 | P0 Skill ZIP 内容 | 仅 `SKILL.md`、`manifest.json`、`schema.json`、`schema.yaml`、`entities.jsonl`、`relations.jsonl`；不带脚本 |
| Q26 | 发布快照存储形态 | 已通过实例复制到带 `revision_id` 的快照表；资产版本只存元数据与统计 |
| Q27 | P0 持续导入程度 | P0 仅一次性引用 + 手动重建；自动增量放 P1（保留字段） |
