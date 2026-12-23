# 知识编译 P0（本体语义最小闭环）Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 落地知识编译 P0——编译空间、文档型知识库引用、本体 Schema 提案与审阅、实例抽取与审阅、冲突裁决、不可变快照发布、来源过期标记、ZIP / JSON / YAML 导出，形成可验收的本体语义最小闭环。

**Architecture:** 新增独立的 `compile` 模块（types / repository / service / handler / routes），不改现有 Wiki、图谱与技能安装链路。数据层采用「工作区表 + 发布快照表」：`compile_entities/relations` 是唯一真源，发布时把已通过实例复制到带 `revision_id` 的快照表。任务复用 maintenance Worker 池，新增独立 `QueueCompile`，通过 `compile:plan` / `compile:build` 异步执行。权限上，编译资产继承全部源知识库读权限，空间复用 workspace / private 两档。

**Tech Stack:** Go、Gin、GORM、PostgreSQL / ParadeDB + SQLite 双迁移、asynq、Vue 3 + TypeScript + Pinia + tdesign、Vitest / tsx 单测、`npm run type-check`、`npm run check-i18n`。

**Spec:** [knowledge-compilation-plan.md](../../design/knowledge-compilation-plan.md)

---

## Global Constraints

- **P0 只做本体语义**：不做知识图谱、数据语义、LLM Wiki 资产、Agent / MCP 工具、Skill 面板与自动安装、TTL 导出、高置信度自动通过、实例合并 / 拆分、持续导入自动增量、组织共享。
- **迁移双份、编号先确认**：Postgres/ParadeDB `migrations/versioned/000211_*`（当前最大 000210）；SQLite `migrations/sqlite/000108_*`（当前最大 000107）。写前确认编号未被占用；同时更新 `migration_sqlite_versioned_schema_test.go` 的表名清单与 `expectedSQLiteMigrationVersion`（107 → 108）。
- **命名统一**：路由 `/api/v1/compile/*`、表 `compile_*`、前端路径 `/knowledge/compile`、中文名「编译资产」；不使用 `artifacts` / `assets` 独立前缀，避免与现有产物概念冲突。
- **权限继承**：资产查询 / 导出 / 读取实例必须校验调用者对**全部源知识库**的读权限；私有知识库只能进入私有编译空间；跨租户返回 404；空间仅 workspace / private 两档。
- **只读引用**：编译空间不改源文档、不改 chunk、不改 Wiki；引用范围仅文档型知识库（`type=document`）的文档 / 文件夹。
- **工作区与快照分离**：`compile_entities/relations` 只放草稿与待审；发布只将 `approved` 实例复制到 `compile_entity_revisions/compile_relation_revisions`；资产版本 `compile_asset_revisions` 只存元数据与统计。
- **稳定键**：实体 = `类型 + 规范化名称`（大小写、空白、全角 / 半角归一，别名归并）；关系 = `关系类型 + 源稳定键 + 目标稳定键`；重建按稳定键合并，保留人工编辑与审阅状态；人工编辑优先于模型抽取。
- **审阅规则**：P0 全量待审；属性编辑写 `draft_properties`，保存草稿后才可审阅；批量 / 一键通过仅作用于当前筛选范围内 `pending` 实例。
- **Schema 演进**：已发布 Schema 先下线再编辑；重新发布后按稳定键重建，旧版本留历史；回滚生成草稿，不覆盖线上。
- **来源变化**：源文档删除 / 更新后只更新 `compile_assets.source_state` 并展示「来源缺失 / 已过期」，不自动改写或删除已发布资产。
- **P0 ZIP 内容固定**：仅 `SKILL.md`、`manifest.json`、`schema.json`、`schema.yaml`、`entities.jsonl`、`relations.jsonl`，不含脚本、不含 Wiki 目录。
- **任务队列**：复用 `WorkerPoolMaintenance`，新增 `QueueCompile = "compile"`；任务类型 `compile:plan`、`compile:build`；Redis 与 Lite 同步执行器都必须注册。
- **路由守卫**：所有新路由通过 `apiKeyGroup` 显式声明能力（读 `retrieve`、写 `ingest`），满足默认拒绝中间件；角色读 `Viewer`、写 `Contributor+`、空间更新 / 删除 `Owner+`。
- **审计**：新增 `compile.*` 动作常量，注入 `interfaces.AuditLogService`；审计失败只记日志，不影响业务。
- **测试环境**：后端单测 `go test ./internal/...` 可在宿主机运行；完整后端二进制构建受 Windows 链接限制，端到端验证走 Docker。前端 `npm test`、`npm run type-check`、`npm run check-i18n`。

---

## File Structure

**新建**

- `migrations/versioned/000211_compile.up.sql` / `.down.sql`
- `migrations/sqlite/000108_compile.up.sql` / `.down.sql`
- `internal/types/compile.go`
- `internal/types/interfaces/compile.go`
- `internal/application/repository/compile_space.go`
- `internal/application/repository/compile_source.go`
- `internal/application/repository/compile_run.go`
- `internal/application/repository/compile_asset.go`
- `internal/application/repository/compile_entity.go`
- `internal/application/service/compile/service.go`
- `internal/application/service/compile/plan.go`
- `internal/application/service/compile/build.go`
- `internal/application/service/compile/review.go`
- `internal/application/service/compile/export.go`
- `internal/application/service/compile/stablekey.go`
- `internal/application/service/compile/templates/ontology/plan.md`
- `internal/application/service/compile/*_test.go`
- `internal/handler/compile.go`
- `internal/handler/compile_test.go`
- `internal/router/routes_compile.go`
- `frontend/src/api/compile/index.ts`
- `frontend/src/api/compile/types.ts`
- `frontend/src/views/compile/CompileSpaces.vue`
- `frontend/src/views/compile/CompileSpaceView.vue`
- `frontend/src/views/compile/components/CompileComposer.vue`
- `frontend/src/views/compile/components/CompileTaskCard.vue`
- `frontend/src/views/compile/components/SchemaEditor.vue`
- `frontend/src/views/compile/components/InstanceReviewTable.vue`
- `frontend/src/views/compile/components/AssetList.vue`
- `frontend/src/views/compile/components/AssetRevisionDrawer.vue`
- `frontend/src/views/compile/*.test.ts`（纯逻辑单测）

**修改**

- `internal/types/task.go` — `QueueCompile`、任务类型、payload
- `internal/types/audit_log.go` — `compile.*` 动作常量
- `internal/router/router.go` — `RouterParams` 增加 `CompileHandler`，调用 `RegisterCompileRoutes`
- `internal/router/task.go` — `AsynqTaskParams` 与 `mux.HandleFunc`
- `internal/router/sync_task.go` — `SyncTaskParams` 与 `RegisterSyncHandlers`
- `internal/container/container.go` — repository / service / handler Provide
- `internal/database/migration_sqlite_versioned_schema_test.go` — 表名清单与版本常量
- `internal/router/router_api_key_capabilities_test.go`、`internal/router/operations_test.go`、`internal/types/task_queue_test.go` — 新路由 / 队列断言
- `frontend/src/router/index.ts` — 新路由
- `frontend/src/stores/menu.ts` — 菜单项
- `frontend/src/components/menu.vue` — `TOP_MENU_PATHS`、图标、点击跳转
- `frontend/src/i18n/locales/zh-CN/*`、`en-US/*` — `menu.compile` 与 `compile.*`
- `frontend/src/views/knowledge/KnowledgeBase.vue`、`frontend/src/views/knowledge/wiki/WikiBrowser.vue` — 「去编译空间」跳转入口（只加跳转，不改逻辑）

---

## Task 1: 数据库迁移（PostgreSQL + SQLite）

**Files:**
- Create: `migrations/versioned/000211_compile.up.sql`、`.down.sql`
- Create: `migrations/sqlite/000108_compile.up.sql`、`.down.sql`
- Modify: `internal/database/migration_sqlite_versioned_schema_test.go`

- [ ] **Step 1: 确认空号**

  检查 `migrations/versioned` 最大编号为 `000210`、`migrations/sqlite` 最大编号为 `000107`；若被占用则顺延，并同步更新本计划与测试常量。

- [ ] **Step 2: 写 versioned up 迁移**

  建 9 张表：`compile_spaces`、`compile_sources`、`compile_runs`、`compile_assets`、`compile_asset_revisions`、`compile_entities`、`compile_relations`、`compile_entity_revisions`、`compile_relation_revisions`。字段按设计文档 3.2；要求：
  - 所有表带 `tenant_id bigint NOT NULL`、`created_at timestamptz NOT NULL`、`updated_at timestamptz NOT NULL`（快照表可只留 `created_at`），可软删表带 `deleted_at timestamptz`。
  - `compile_spaces` 带 `visibility varchar(16) NOT NULL DEFAULT 'workspace'`。
  - `compile_sources` 带 `mode`、`scope_type`、`scope_ids jsonb`、`last_synced_at`、`watermark jsonb`、`status`。
  - `compile_runs` 带 `type`、`template`、`prompt`、`input_schema jsonb`、`source_snapshot jsonb`、`target_asset_id`、`model_id`、`status`、`progress jsonb`、`error`、`started_at`、`finished_at`。
  - `compile_assets` 带 `kind`、`schema_asset_id`、`status`、`current_version`、`content jsonb`、`stats jsonb`、`source_refs jsonb`、`source_state jsonb`、`published_at`。
  - `compile_asset_revisions` 唯一索引 `(asset_id, version)`。
  - `compile_entities` 带 `stable_key`、`entity_type`、`name`、`label`、`aliases jsonb`、`properties jsonb`、`draft_properties jsonb`、`conflicts jsonb`、`source_refs jsonb`、`chunk_refs jsonb`、`confidence numeric`、`review_status`、`review_note`；唯一索引 `(tenant_id, asset_id, stable_key)`。
  - `compile_relations` 结构同上，另带 `source_entity_id`、`target_entity_id`；唯一索引 `(tenant_id, asset_id, stable_key)`。
  - `compile_entity_revisions` / `compile_relation_revisions` 带 `revision_id`、`stable_key`、类型、最终值、证据；索引 `(revision_id, entity_type)`、`(revision_id, stable_key)`、`(revision_id, relation_type)`。
  - 常用列表索引：`(tenant_id, space_id, deleted_at)`、`(tenant_id, space_id, created_at DESC)`、`(tenant_id, asset_id, review_status)`。

- [ ] **Step 3: 写 versioned down 迁移**

  按依赖逆序 `DROP TABLE IF EXISTS` 9 张表。

- [ ] **Step 4: 写 sqlite 迁移**

  SQLite 使用 TEXT 存 JSON / 时间，遵循现有 `migrations/sqlite` 风格；表与索引口径与 versioned 一致（SQLite 不支持 `jsonb` / `timestamptz`，用 `TEXT`）。down 迁移逆序删表。

- [ ] **Step 5: 更新 SQLite schema 测试**

  把 9 张表加入 `versionedSQLiteTables`；`expectedSQLiteMigrationVersion` 改为 108 并更新注释。

- [ ] **Step 6: 验证迁移测试**

  Run: `go test ./internal/database/...`
  Expected: 迁移加载、版本唯一性、SQLite schema 与回滚测试全部通过。

---

## Task 2: 类型、接口与仓储层

**Files:**
- Create: `internal/types/compile.go`、`internal/types/interfaces/compile.go`
- Create: `internal/application/repository/compile_space.go`、`compile_source.go`、`compile_run.go`、`compile_asset.go`、`compile_entity.go`

- [ ] **Step 1: 定义枚举与模型**

  在 `internal/types/compile.go` 定义：
  - 常量：`CompileSpaceVisibilityWorkspace = "workspace"`、`CompileSpaceVisibilityPrivate = "private"`；`CompileRunTypePlan = "plan"`、`CompileRunTypeBuild = "build"`；`CompileRunStatusQueued/Running/Succeeded/Failed/Cancelled`；`CompileTemplateOntology = "ontology"`；`CompileAssetKindOntologySchema = "ontology_schema"`、`CompileAssetKindOntology = "ontology"`；`CompileAssetStatusDraft/Published/Offline`；`CompileReviewStatusPending/Approved/Rejected`；`CompileSourceModeOnce = "once"`、`CompileSourceModeContinuous = "continuous"`（P1 预留）；`CompileScopeTypeKB/Folder/Knowledge`。
  - GORM 模型：`CompileSpace`、`CompileSource`、`CompileRun`、`CompileAsset`、`CompileAssetRevision`、`CompileEntity`、`CompileRelation`、`CompileEntityRevision`、`CompileRelationRevision`，字段与迁移一一对应。
  - 值对象：`CompileSchema`（`Objects []CompileObjectSchema`、`Relations []CompileRelationSchema`）、`CompileObjectSchema`（`Name/Label/Description/Attributes`）、`CompileAttributeSchema`（`Name/Label/Type/Required/Enum/Description`）、`CompileRelationSchema`（`Name/Label/From/To/Cardinality/Description`）、`CompileConflict`（`Attribute`、`Chosen`、`Candidates`）、`CompileProgress`（`Stage/Total/Done/Failed/CurrentStep`）、`CompileSourceState`（`MissingDocs/UpdatedDocs/CheckedAt`）。
  - 请求响应：空间 CRUD、来源添加、创建任务、任务详情、资产列表 / 详情 / 发布 / 下线、实例列表、属性草稿更新、批量审阅、导出参数。

- [ ] **Step 2: 定义接口**

  在 `internal/types/interfaces/compile.go` 定义 `CompileService` 与各 Repository 接口。`CompileService` 至少包含：
  - 空间：`ListSpaces`、`CreateSpace`、`GetSpace`、`UpdateSpace`、`DeleteSpace`
  - 来源：`ListSources`、`AddSource`、`RemoveSource`
  - 任务：`CreateRun`、`GetRun`、`CancelRun`、`ProcessTask(ctx, *asynq.Task) error`
  - 资产：`ListAssets`、`GetAsset`、`UpdateAssetDraft`、`DeleteAsset`、`PublishAsset`、`OfflineAsset`、`ListRevisions`、`RevertAsset`
  - 实例：`ListEntities`、`ListRelations`、`UpdateEntityDraft`、`UpdateRelationDraft`、`ReviewInstances`
  - 导出：`ExportAsset`（`zip|json|yaml`）

- [ ] **Step 3: 实现仓储**

  按现有 GORM 仓储风格实现，所有查询强制 `tenant_id`；软删表过滤 `deleted_at IS NULL`；列表分页上限 200；发布快照写入使用事务；`Publish` 需要事务内更新 `compile_assets.current_version/status` 并插入版本与快照行。

- [ ] **Step 4: 仓储单测**

  覆盖：租户隔离、软删过滤、版本号唯一、快照按 `revision_id` 查询、分页上限。

- [ ] **Step 5: 运行单测**

  Run: `go test ./internal/application/repository/... -run Compile`

---

## Task 3: 任务队列与 Lite 注册

**Files:**
- Modify: `internal/types/task.go`、`internal/router/task.go`、`internal/router/sync_task.go`
- Modify: `internal/types/task_queue_test.go`

- [ ] **Step 1: 新增队列与任务类型**

  `internal/types/task.go`：
  - 常量 `QueueCompile = "compile"`（注释说明与 `QueueMeeting` 一样复用 maintenance 池、独立队列）。
  - `queueDefinitions` 增加 `{Name: QueueCompile, Pool: WorkerPoolMaintenance, Weight: 1, TaskTypes: []string{TypeCompilePlan, TypeCompileBuild}}`。
  - 任务类型 `TypeCompilePlan = "compile:plan"`、`TypeCompileBuild = "compile:build"`。
  - Payload：`CompileTaskPayload{TracingContext; TenantID uint64; RunID string; SpaceID string; ActorUserID string}`。

- [ ] **Step 2: 注册 Redis 路径**

  `internal/router/task.go`：`AsynqTaskParams` 增加 `CompileService interfaces.CompileService`；`RunAsynqServer` 的 mux 注册：
  - `mux.HandleFunc(types.TypeCompilePlan, params.CompileService.ProcessTask)`
  - `mux.HandleFunc(types.TypeCompileBuild, params.CompileService.ProcessTask)`
  不新增 asynq server，不修改 `runPool`。

- [ ] **Step 3: 注册 Lite 路径**

  `internal/router/sync_task.go`：`SyncTaskParams` 增加 `CompileService interfaces.CompileService`；`RegisterSyncHandlers` 注册两个任务类型。

- [ ] **Step 4: 队列测试**

  确认 `QueueForTaskType(TypeCompilePlan) == (QueueCompile, true)`、队列唯一且可消费；补充到 `task_queue_test.go`。

- [ ] **Step 5: 运行测试**

  Run: `go test ./internal/types/... -run TaskQueue`

---

## Task 4: 编译空间、引用知识与权限

**Files:**
- Create: `internal/application/service/compile/service.go`
- Modify: `internal/types/audit_log.go`

- [ ] **Step 1: 新增审计动作**

  在 `internal/types/audit_log.go` 常量块增加：`compile.space_created`、`compile.space_updated`、`compile.space_deleted`、`compile.source_added`、`compile.source_removed`、`compile.schema_published`、`compile.asset_published`、`compile.asset_offline`、`compile.asset_exported`、`compile.review_updated`。

- [ ] **Step 2: 实现空间 CRUD**

  - `ListSpaces`：按 `tenant_id` 查询；private 空间只返回创建者自己的；workspace 空间按可见性返回。
  - `CreateSpace`：校验名称非空、长度上限；默认 `visibility=workspace`；写审计。
  - `UpdateSpace` / `DeleteSpace`：校验调用者 `Owner+` 或创建者；private 空间仅创建者；删除事务内级联清理来源、任务、资产、版本、实例与快照；写审计。

- [ ] **Step 3: 实现来源管理**

  - `AddSource`：只接受 `kb.type == document` 的知识库；`scope_type` 支持 `kb` / `folder` / `knowledge`；校验目标文档属于该 KB 且属于当前租户；把文件夹解析为文档 ID 列表存入 `scope_ids`；P0 只允许 `mode=once`，传 `continuous` 返回 400；写审计。
  - `RemoveSource`：写审计；不删除已发布资产，只更新来源状态。
  - `assertSourceKBAccess(ctx, spaceID, caller)`：逐个源知识库复用 `internal/application/access.ResolveKB`（或现有 KBAccess 解析逻辑）校验调用者读权限；任一源 KB 无权限则返回 403 / 404（按现有约定，避免泄露存在性）；私有 KB 进入 workspace 空间时创建阶段即拒绝。

- [ ] **Step 4: 单测**

  覆盖：private 空间隔离、非文档型 KB 拒绝、跨租户 404、跨源 KB 权限校验、删除级联。

- [ ] **Step 5: 运行测试**

  Run: `go test ./internal/application/service/compile/... -run 'Space|Source'`

---

## Task 5: Plan 流水线（Schema 提案）

**Files:**
- Create: `internal/application/service/compile/plan.go`、`templates/ontology/plan.md`

- [ ] **Step 1: 写模板提示词**

  `templates/ontology/plan.md` 使用 `go:embed` 加载；要求模型只输出 JSON：`{objects:[...], relations:[...]}`，字段符合 `CompileSchema`；给出对象 / 属性 / 关系示例；禁止输出解释文字。

- [ ] **Step 2: 实现 Plan 任务**

  - 读取空间、模板、prompt、引用知识范围、上传的 `input_schema`。
  - 采样：按文档读取摘要 / 目录 / 代表性 chunk，控制 token 预算（参考现有摘要 / Wiki 采样方式）。
  - 模型：`modelService.GetChatModel(ctx, modelID)`；`modelID` 取 `space.DefaultModelID`，为空回退知识库 `summary_model_id` 或租户默认 chat 模型；调用 `Chat`，写入 Langfuse trace。
  - 解析：强制 JSON；解析失败时追加修复提示重试一次；仍失败则任务失败并写 `error`。
  - 校验：对象 / 关系引用完整、属性类型合法（string / number / integer / boolean / enum / date）、名称非空、关系 from/to 必须存在于 objects；不合法项剔除并记 warning。
  - 落库：创建或更新 `ontology_schema` 草稿资产（`status=draft`、`current_version=0` 或草稿版本），写 `compile_runs.progress` 与 `status=succeeded`。
  - 取消：每个阶段检查 `compile_runs.status == cancelled` 后提前退出。

- [ ] **Step 3: 单测**

  使用 stub 模型返回合法 JSON、非法 JSON、缺字段 JSON，验证解析修复、校验剔除、草稿资产落库、取消行为。

- [ ] **Step 4: 运行测试**

  Run: `go test ./internal/application/service/compile/... -run Plan`

---

## Task 6: Build 流水线（实例抽取、稳定键与冲突）

**Files:**
- Create: `internal/application/service/compile/build.go`、`stablekey.go`

- [ ] **Step 1: 实现稳定键归一化**

  `stablekey.go`：`NormalizeName(s)` 去首尾空白、全角转半角、合并连续空白、转小写；`EntityStableKey(entityType, name)`；`RelationStableKey(relationType, sourceKey, targetKey)`；别名列表归一化。补单测覆盖中文、大小写、全半角、空白与别名。

- [ ] **Step 2: 实现 Build 任务**

  - 任务准备：读取 `target_asset_id` 对应的 `ontology` 资产与 `schema_asset_id` 的 Schema；冻结引用文档列表（`compile_sources` 解析出的 knowledge_id 列表）；按批次切分（可配置批次大小，默认保守值）。
  - Map：按文档并发读取 chunks，调用模型按 Schema 抽取 `{entities:[...], relations:[...]}`；每条必须带 `source_refs` 与 `chunk_refs`；无证据的结果丢弃并记 warning。
  - Reduce：按稳定键合并；合并别名；属性冲突按 Q16 规则（人工编辑优先；否则证据数最多 / 置信度最高；冲突候选写入 `conflicts`）；关系端点解析为实体稳定键。
  - 落库：upsert `compile_entities` / `compile_relations`；新实例 `review_status=pending`；重建时保留已有 `approved` / `rejected` 状态、`properties` 中的人工编辑与 `draft_properties`；更新 `compile_runs.progress`。
  - 容错：单文档失败记录并继续，批次可取消；任务失败保留已完成实例；重试跳过已成功文档（可用 `compile_runs.progress` 记录已完成文档 ID）。
  - 结束时更新 `ontology` 资产 `stats` 与 `source_state`。

- [ ] **Step 3: 单测**

  覆盖：稳定键合并、别名归并、冲突裁决、人工编辑保留、重建保留审阅状态、无证据丢弃、单文档失败继续、取消退出。

- [ ] **Step 4: 运行测试**

  Run: `go test ./internal/application/service/compile/... -run 'Build|StableKey'`

---

## Task 7: 审阅、发布快照、Schema 演进与来源状态

**Files:**
- Create: `internal/application/service/compile/review.go`
- Modify: `internal/application/repository/compile_asset.go`、`compile_entity.go`

- [ ] **Step 1: 审阅接口**

  - `UpdateEntityDraft` / `UpdateRelationDraft`：只写 `draft_properties`；校验属性名属于 Schema；不直接改 `properties`。
  - `ReviewInstances`：支持按 ID 列表或筛选范围批量审阅；仅允许 `pending` → `approved` / `rejected`；通过时把 `draft_properties` 合并进 `properties` 并清空草稿；写审计 `compile.review_updated`。
  - 一键通过仅作用于筛选范围内 `pending`。

- [ ] **Step 2: 发布与快照**

  - `PublishAsset`：校验资产为 `draft` 或有变更；事务内把 `approved` 实体 / 关系复制到 `compile_entity_revisions` / `compile_relation_revisions`（生成新 `revision_id`），写入 `compile_asset_revisions`（元数据 + 统计），`current_version++`，`status=published`；`pending` / `rejected` 留在工作区。
  - `OfflineAsset`：状态置 `offline`，写审计；不删除快照。
  - `RevertAsset`：读取指定历史版本元数据，生成新的草稿版本（不覆盖线上）；实例数据从对应快照表复制回工作区或标记待重编（P0 至少保证版本记录与线上不可变）。

- [ ] **Step 3: Schema 演进**

  - 已发布 `ontology_schema` 必须先 `OfflineAsset` 才允许 `UpdateAssetDraft`。
  - 重新发布 Schema 后，创建 `build` 任务并指向关联的 `ontology` 实例资产；重建按稳定键合并，保留人工编辑与审阅状态，旧版本留历史。

- [ ] **Step 4: 来源状态**

  - `RefreshSourceState(ctx, assetID)`：按 `source_refs` 检查源文档是否存在、`updated_at` 是否晚于资产发布时间；更新 `compile_assets.source_state`（`missing_docs` / `updated_docs` / `checked_at`）。
  - 在资产详情、列表（按需批量）与导出前调用；不自动改写已发布快照。

- [ ] **Step 5: 单测**

  覆盖：仅 approved 进入快照、快照不可变、版本号递增、下线后编辑、回滚生成草稿、Schema 重建保留人工编辑、来源缺失 / 过期标记。

- [ ] **Step 6: 运行测试**

  Run: `go test ./internal/application/service/compile/... -run 'Review|Publish|Schema|SourceState'`

---

## Task 8: 导出（ZIP / JSON / YAML）

**Files:**
- Create: `internal/application/service/compile/export.go`

- [ ] **Step 1: 实现 ZIP 导出**

  - 输入：已发布 `ontology` 资产的最新版本（快照表数据）与关联 `ontology_schema` 的最新已发布版本。
  - 生成固定 6 个文件：`SKILL.md`、`manifest.json`、`schema.json`、`schema.yaml`、`entities.jsonl`、`relations.jsonl`；不生成脚本、不生成 Wiki 目录。
  - `SKILL.md` frontmatter 使用合法 `name` / `description` / `slug`（满足 `internal/agent/skills` 校验：≤64 / ≤1024 rune、无 XML 标签、名称仅字母数字 `_` `-`）；正文说明数据结构、字段含义、来源引用与读取方式。
  - `manifest.json` 记录资产 ID、版本、来源空间、生成时间、文件清单。
  - `entities.jsonl` / `relations.jsonl` 每行一条 JSON，来自快照表。
  - ZIP 写入对象存储或临时文件，按现有导出下载方式返回；写审计 `compile.asset_exported`。

- [ ] **Step 2: 实现 JSON / YAML 导出**

  - JSON：Schema + 已发布实例 + 来源引用。
  - YAML：Schema（对象 / 属性 / 关系）可读配置。

- [ ] **Step 3: 单测**

  校验 ZIP 条目恰好 6 个、文件名正确、`SKILL.md` 通过 `skills.ParseSkillFile` 校验、JSONL 行数与快照表一致、YAML 可解析、无脚本与 Wiki 文件。

- [ ] **Step 4: 运行测试**

  Run: `go test ./internal/application/service/compile/... -run Export`

---

## Task 9: HTTP Handler、路由、DI 与测试

**Files:**
- Create: `internal/handler/compile.go`、`internal/handler/compile_test.go`、`internal/router/routes_compile.go`
- Modify: `internal/router/router.go`、`internal/container/container.go`、`internal/router/router_api_key_capabilities_test.go`、`internal/router/operations_test.go`

- [ ] **Step 1: 实现 Handler**

  按设计文档 3.5 的 P0 接口实现；统一使用现有错误响应与日志风格；所有请求从 ctx 取 `tenant_id` 与调用者身份；不在路径 / query / body 接受 `tenant_id` 或 owner。

- [ ] **Step 2: 注册路由**

  `RegisterCompileRoutes` 使用与 Wiki 相同的分组模式：

  ```go
  compile := g.apiKeyGroup(r.Group("/compile"), apiKeyIngest(apiKeyFullAccess()))
  compileRead := compile.With(apiKeyRetrieve(apiKeyFullAccess()))
  ```

  - 读接口：`g.Viewer()` + `compileRead`。
  - 写接口：`g.Contributor()`（空间更新 / 删除用 `g.Owner()`）+ `compile`。
  - 空间删除、发布 / 下线、审阅等接口在 service 内再做可见性与源 KB 权限校验。
  - 在 `router.go` 的 `RouterParams` 增加 `CompileHandler *handler.CompileHandler`，并调用 `RegisterCompileRoutes`。

- [ ] **Step 3: DI 装配**

  `container.go` 中 Provide 5 个 repository、`compile.NewService`、`handler.NewCompileHandler`；确保 `SyncTaskParams` / `AsynqTaskParams` 能注入 `CompileService`。

- [ ] **Step 4: Swagger 与路由测试**

  给 Handler 加 swagger 注释；更新 `router_api_key_capabilities_test.go`（新增 compile 路由的读写能力断言）、`operations_test.go`（注册新 handler），并运行 `swagger_contract_test` 确认同步。

- [ ] **Step 5: 运行测试**

  Run: `go test ./internal/handler/... ./internal/router/... -run 'Compile|APIKey|Operations|Swagger'`

---

## Task 10: 前端 API、类型与 i18n

**Files:**
- Create: `frontend/src/api/compile/index.ts`、`frontend/src/api/compile/types.ts`
- Modify: `frontend/src/i18n/locales/zh-CN/*`、`en-US/*`

- [ ] **Step 1: 定义类型与 API**

  覆盖设计文档 3.5 的全部 P0 接口；类型与后端响应一致（空间、来源、任务进度、资产、版本、实例、Schema、冲突、来源状态、导出参数）。

- [ ] **Step 2: 新增 i18n**

  在 zh-CN 与 en-US 增加 `menu.compile` 与 `compile.*`（列表、表单、模板说明、审阅状态、冲突、来源缺失 / 已过期、导出、确认文案）；其余语言按仓库策略 fallback 英文。

- [ ] **Step 3: 校验**

  Run: `cd frontend && npm run check-i18n`

---

## Task 11: 前端页面与入口

**Files:**
- Modify: `frontend/src/router/index.ts`、`frontend/src/stores/menu.ts`、`frontend/src/components/menu.vue`
- Modify: `frontend/src/views/knowledge/KnowledgeBase.vue`、`frontend/src/views/knowledge/wiki/WikiBrowser.vue`
- Create: `frontend/src/views/compile/*`

- [ ] **Step 1: 接入一级入口**

  - `router/index.ts`：新增 `compile` 路由与 `compile/:spaceId` 子路由（组件懒加载）。
  - `stores/menu.ts`：在 `knowledgeBase` 之后增加 `{ titleKey: 'menu.compile', icon: 'compile', path: 'compile' }`。
  - `components/menu.vue`：把 `'compile'` 加入 `TOP_MENU_PATHS`，补充图标映射与点击跳转。
  - 知识库详情与 Wiki 页面增加「去编译空间」跳转按钮（只跳转，不改现有逻辑）。

- [ ] **Step 2: 空间列表页**

  卡片 / 表格展示空间名、描述、可见性、引用数、资产数、最近编译时间；支持新建、编辑、删除（二次确认）；空态引导。

- [ ] **Step 3: 空间详情三栏**

  - 左栏 `CompileComposer`：模板仅「本体语义」；目标输入；`@` 引用文档型知识库 / 文档；提示词 / Schema 文件上传（≤5 个、≤20MB）。
  - 中栏 `CompileTaskCard`：任务进度轮询（沿用 `setInterval` 模式，完成后停表）；Schema 提案卡片进入 `SchemaEditor`；构建完成后进入实例审阅；支持取消。
  - 右栏：引用知识（一次性添加 / 移除）、资产列表、导出入口。

- [ ] **Step 4: Schema 编辑页**

  对象 / 属性 / 关系结构化编辑；校验必填与引用；保存草稿；发布并构建（创建或更新关联实例资产）；已发布 Schema 显示「先下线再编辑」。

- [ ] **Step 5: 实例审阅页**

  对象 / 关系两个页签；筛选（类型、状态、来源文档）；列表显示冲突标签与来源；属性编辑草稿保存；批量 / 一键通过；发布按钮；冲突值对比展开。

- [ ] **Step 6: 资产列表与版本抽屉**

  状态、版本、来源状态徽标；发布 / 下线 / 版本历史 / 回滚 / 导出 ZIP·JSON·YAML / 删除；版本抽屉展示元数据与统计（P0 不做内容 diff，仅展示版本信息）。

- [ ] **Step 7: 前端校验**

  Run: `cd frontend && npm test && npm run type-check && npm run check-i18n`

---

## Task 12: 端到端验证与 P0 验收

**Files:**
- 无新增（验证任务）

- [ ] **Step 1: 后端全量相关测试**

  Run:
  - `go test ./internal/database/... ./internal/types/... ./internal/application/repository/... ./internal/application/service/compile/... ./internal/handler/... ./internal/router/...`
  Expected: 全部通过；迁移版本测试通过。

- [ ] **Step 2: Docker 端到端冒烟**

  在 Docker 环境启动标准栈，按以下链路验证并记录结果：
  1. 创建 workspace 与 private 空间各一个；验证 private 空间对其他成员不可见。
  2. 绑定文档型知识库的文档 / 文件夹；验证 FAQ / Wiki 类型知识库被拒绝。
  3. 输入自然语言目标生成 Schema 提案；编辑并发布；验证生成 `ontology` 实例资产并触发 Build。
  4. 等待 Build 完成；检查实例证据覆盖率 100%（`source_refs` / `chunk_refs` 非空）。
  5. 编辑属性草稿 → 保存 → 通过；验证仅 approved 进入快照；验证冲突标签展示。
  6. 发布 → 导出 ZIP；确认恰好 6 个文件、无脚本与 Wiki 目录、`SKILL.md` 可被技能解析。
  7. 下线 Schema → 编辑 → 重新发布 → 重建；验证人工编辑与审阅状态保留、旧版本可查。
  8. 删除或更新源文档；验证资产显示「来源缺失 / 已过期」且线上快照未变。
  9. 用无权用户访问资产 / 导出；验证 403 / 404；跨租户访问返回 404。
  10. Lite 模式启动，重复步骤 3–6，验证同步执行器注册成功。

- [ ] **Step 3: 价值基线采样**

  - Schema 覆盖率 = 被至少一个对象 / 关系覆盖的源文档数 ÷ 引用文档总数。
  - 每空间抽样 50 条实例（覆盖主要对象与关系类型），2 名评审人独立标注，记录准确率与单条审阅耗时。
  - 将结果写入验收记录，作为 P1 自动通过阈值与图谱模板的基线。

- [ ] **Step 4: 更新设计文档链接与验收记录**

  在 `docs/design/knowledge-compilation-plan.md` 头部补充本实施计划链接；在 `docs/` 下记录 P0 验收结果（不新建多余文档，仅追加到本计划末尾或现有验收记录）。

---

## 交付清单（P0）

- [ ] 双套迁移 `000211` / `000108` 与 SQLite schema 测试更新
- [ ] `compile` 模块（types / repository / service / handler / routes / DI）
- [ ] `QueueCompile` + `compile:plan` / `compile:build`（Redis 与 Lite）
- [ ] 本体 Schema 提案、实例抽取、稳定键合并、冲突裁决
- [ ] 全量待审、属性草稿、批量 / 一键审阅
- [ ] 不可变快照发布、版本历史、下线 / 回滚、Schema 演进
- [ ] 来源缺失 / 已过期标记
- [ ] ZIP / JSON / YAML 导出（ZIP 固定 6 文件）
- [ ] 前端空间列表、三栏会话、Schema 编辑、实例审阅、资产列表与版本抽屉
- [ ] 权限继承、租户隔离、审计日志、API Key 能力测试
- [ ] P0 验收链路与价值基线记录

---

## P0 端到端验证记录（2026-12-23）

**环境**：本机 Docker 标准栈（PostgreSQL + Redis + docreader + app + frontend），租户 10000，API Key 全权调用；后端通过 `scripts/quick-update.sh --backend` 构建带 anydoc 的 Linux 二进制热替换，前端通过 `--frontend` 构建 dist 挂载。

**已验证链路**

1. 迁移：启动日志显示 `Database migrated from version 210 to 211`；SQLite 迁移测试通过。
2. 路由注册：未认证访问 `/api/v1/compile/spaces` 返回 401（非 404），确认 compile 路由已注册。
3. 编译空间：创建 workspace 空间与 private 空间成功。
4. 引用知识：为 workspace 空间绑定文档型知识库「产品定价」成功；尝试绑定私有知识库被拒绝（API Key 主体不可见私有 KB）。
5. Plan：输入自然语言目标生成 Schema 提案，产出 12 个对象、14 个关系，保存为 `ontology_schema` 草稿资产。
6. Schema 发布：发布 Schema 后自动创建 `ontology` 实例资产并触发 `compile:build`。
7. Build：18 篇文档全部成功（`done=18 failed=0`），生成 234 个实体、364 个关系；数据库校验证据缺失数为 0（`source_refs` / `chunk_refs` 覆盖率 100%）。
8. 审阅：属性草稿保存成功；单条通过 1 条、批量通过 233 个实体与 364 个关系；通过后人工编辑值 `E2E-001` 生效且草稿清空。
9. 发布：仅 approved 实例写入快照表，版本 v1；快照行数实体 234、关系 364；随后再次发布得到 v2。
10. 导出：ZIP 恰好 6 个文件（`SKILL.md`、`manifest.json`、`schema.json`、`schema.yaml`、`entities.jsonl`、`relations.jsonl`），`entities.jsonl` 234 行，`SKILL.md` frontmatter 合法；JSON 导出约 626 KB；YAML 导出可读。
11. Schema 演进：下线 Schema → 编辑 → 重新发布（v2）→ 触发重建；人工编辑与已通过审阅状态保留（`E2E-001` 仍为 approved）。
12. 来源过期：更新源文档 `updated_at` 后，资产 `source_state.updated_docs` 正确标记该文档，已发布快照保持不变。

**验证中发现并修复的问题**

1. `compile_sources.watermark` 未赋值导致 `NOT NULL` 约束失败：创建引用时写入 `{}`。
2. 推理型模型在 `MaxTokens=4096/8192` 时输出耗尽预算导致内容为空：设置 `Thinking=false`，Plan 预算 16384、Build 预算 32768，并收紧 Build 文档采样与输出数量上限。
3. Build 结束时用旧资产对象 `Save` 覆盖了已发布状态与版本号：新增 `UpdateAssetStats` 定向更新统计 / 来源状态，验证 Build 后资产仍保持 `published` 与正确版本号。

**Lite 模式端到端验证（2026-12-23 补充）**

- 构建：`go build -tags sqlite_fts5 -ldflags "-X handler.Edition=lite"` 产出 `WeKnora-lite`，在独立容器中以 SQLite + 内存队列运行（无 Redis / PostgreSQL / docreader）。
- 启动：SQLite 迁移从 0 直接执行到 108；compile 路由已注册（未认证访问返回 401）。
- 任务执行：`compile:plan` 与 `compile:build` 均由 `SyncTaskExecutor` 在进程内执行，日志出现 `Executing task type=compile:plan` / `Task completed`；Plan 产出 6 个对象、5 个关系，Build 产出 10 个实体、9 个关系。
- 审阅与发布：批量通过 10 个实体与 9 个关系；发布实例资产 v1；快照表 10 条实体快照、9 条关系快照。
- 证据覆盖率：10 个实体均具备 `source_refs` 与 `chunk_refs`（`no_evidence=0`）。
- 导出：ZIP 恰好 6 个文件（`SKILL.md`、`manifest.json`、`schema.json`、`schema.yaml`、`entities.jsonl`、`relations.jsonl`）。
- 说明：测试数据通过直接写入 SQLite 构造（租户、API Key、模型、知识库、文档与 chunk）；模型参数需以 BLOB 写入 SQLite，否则 `ModelParameters.Scan` 不会解析 TEXT 值（这是测试造数注意事项，非编译模块逻辑问题）。

**多用户 JWT 权限隔离验证（2026-12-23 补充）**

- 使用真实 JWT 登录：租户 10000 的 viewer 用户、租户 10001 的 owner 用户。
- 私有空间隔离：viewer 列表不包含他人私有空间；GET 私有空间返回 404；GET 私有空间资产列表返回 404；GET 工作空间返回 200。
- 角色权限：viewer 创建空间返回 403；发布资产返回 403；删除工作空间返回 403。
- 跨租户隔离：租户 10001 用户访问租户 10000 的空间、资产、导出均返回 404；其自身列表与创建空间正常（200 / 201）。
- 资产源知识库 ACL 继承：构造一个来源为私有知识库的资产，viewer GET 返回 404，viewer 与 API Key 的资产列表均不包含该资产，API Key GET 返回 404。
- 发现并修复：`ListAssets` 原先只校验空间可见性，未逐个校验资产源知识库读权限；已改为过滤无源知识库读权限的资产，避免列表泄露私有知识库资产元数据。

**价值基线采样（2026-12-23 补充）**

- 机器辅助基线：50 条分层抽样（35 实体 + 15 关系），Schema 覆盖率 100%（18/18 文档），机器综合准确率 60.0%。
- 正式人工双评审：评审人 A 通过率 90.0%（45/50），评审人 B 通过率 70.0%（35/50），双方一致通过 70.0%；二分类 Cohen's kappa 0.4118。
- 12 条分歧已由第三人按统一口径仲裁：2 条通过、10 条不通过；**最终共识准确率 74.0%**（实体 71.43%、关系 80.0%）。
- 评审人 A 平均单条耗时 2.69 s（中位数 0.87 s）；评审人 B 导出结果未记录耗时。
- 详见 [knowledge-compilation-p0-baseline.md](../../design/knowledge-compilation-p0-baseline.md)，原始结果与仲裁记录归档于 `docs/design/review-packs/results/`。
- P1-0 质量修复复评：Prompt 约束 + 必填/占位/证据/业务校验 + `quality_flags`；机器综合准确率由 60% 提升至 88%（实体 91.43%、关系 80.0%），Schema 覆盖率保持 100%；实例数量 156 实体 / 263 关系。
- P1-0 端点归一化优化复评：别名/唯一包含归一 + 文档级证据上下文 + 关系证据切片补全；机器综合准确率提升至 94.0%（实体 91.43%、关系 100.0%），3 条未通过关系全部通过；剩余 3 条实体失败均为属性匹配比例不足。

**尚未覆盖**

- 评审人 B 的单条审阅耗时（导出 JSON 中 `elapsed_ms` 全为 0）。
- 业务负责人对 12 条仲裁记录的人工签字确认（可选，仲裁已按统一口径完成）。
