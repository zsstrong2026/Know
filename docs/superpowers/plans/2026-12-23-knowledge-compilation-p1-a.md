# 知识编译 P1-A（资产消费与审阅效率）Implementation Plan & 验证记录

> 日期：2026-12-23
> 关联方案：[knowledge-compilation-plan.md](../../design/knowledge-compilation-plan.md)（Q1–Q27）
> 前置阶段：[P0 实施计划](./2026-12-23-knowledge-compilation-p0.md)

**Goal:** 打通编译资产的消费链路并降低审阅成本：已发布资产查询 API、TTL 导出、轻量 Skill 指令包（目录注册 / 下载）、高置信度自动通过开关（默认关）、内置 Agent 工具与 MCP `compile` 工具组。

**Architecture:** 所有对外查询只读取已发布版本快照（`compile_entity_revisions` / `compile_relation_revisions`），并复用现有 `requireAsset` 的源知识库读权限与空间可见性校验；轻量 Skill 只含 `SKILL.md`，通过容器注入的 `SkillRegistrar` 适配器注册到现有 `tenant_skill_catalog`（避免与技能服务构造期循环依赖）；自动通过开关落在 `compile_spaces`，在 Build Reduce 阶段按「置信度阈值 + 无质量提示 + 无属性冲突」判定。

---

## 任务清单

- [x] **Task1 迁移与类型**
  - 迁移：`migrations/versioned/000213_compile_p1a.*`（`compile_spaces.auto_approve_enabled` / `auto_approve_threshold` + `compile_skills` 表）、`migrations/sqlite/000110_compile_p1a.*`；SQLite 迁移测试升至 110。
  - 类型：`CompileSpace` 新字段、`CompileSkill`、`CompileQueryRequest/Response`、`GenerateCompileSkillRequest`；新增审计动作 `compile.skill_generated`。
  - 仓储：`compile_skill.go`（Create/Get/ListBySpace/FindByAsset/Update/Delete/DeleteBySpace），空间级联删除包含 `compile_skills`。
- [x] **Task2 资产查询 API**
  - `ListPublishedAssets(ctx, kind)`：遍历调用者可见空间，仅返回已发布且源知识库 ACL 通过的资产。
  - `QueryAsset(ctx, assetID, req)`：按 `entity_type` / `relation_type` / `query` / `entity_keys` / `limit` 过滤已发布快照，可选 `include_schema`。
  - 路由：`POST /api/v1/compile/assets/:id/query`（Viewer+ / retrieve）。
- [x] **Task3 TTL 导出**
  - `export.go` 新增 `format=ttl`；`ttl.go` 将 Schema 映射为 `rdfs:Class` / `rdf:Property`，实体映射为资源，关系映射为三元组；IRI 局部名百分号编码，字面量转义。
- [x] **Task4 轻量 Skill 指令包 + 目录注册 / 下载**
  - `skill.go`：`GenerateSkill` 生成只含 `SKILL.md` 的 ZIP（说明 MCP / REST 工具调用），注册到技能目录并记录 `compile_skills`（同一资产重复生成时更新）；`DownloadSkill` 下载 ZIP；`ListSkills` 列出记录。
  - 容器注入 `compileSkillRegistrar`（`SetSkillRegistrar`，避开与 `TenantSkillService → AgentService → CompileService` 的构造期循环依赖）。
  - 路由：`GET/POST /api/v1/compile/spaces/:id/skills`、`GET /api/v1/compile/skills/:skill_id/download`。
- [x] **Task5 高置信度自动通过开关（默认关）**
  - 空间创建 / 更新支持 `auto_approve_enabled`、`auto_approve_threshold`（校验 `(0,1]`，默认 0.85）。
  - Build Reduce：`shouldAutoApprove` 要求开关开启、置信度 ≥ 阈值、无质量提示、无属性冲突；仅对新建或原为 `pending` 且无人工草稿的实例生效，自动通过写入 `review_note = 高置信度自动通过`。
- [x] **Task6 Agent 内置编译工具**
  - `compile_list_assets`、`compile_get_schema`、`compile_query_entities`、`compile_query_relations`；注册进 `AgentService`，补充 `definitions.go`、`capabilities.go`、`modelcontext/tool_policy.go` 与前端 `tool-capabilities.ts`。
- [x] **Task7 MCP `compile` 工具组**
  - 目录新增 `compile` 分组与 `compile_list_assets` / `compile_query_asset`（只读，能力映射 `retrieve`）；`tools_compile.go` 处理器；容器注入 `RegisterCompileTools`；6 个语言包补齐分组与工具文案。
- [x] **Task8 前端**
  - 资产卡片新增「导出 TTL」；空间页新增高置信度自动通过开关与阈值输入；新增 `CompileSkillPanel.vue`（选择已发布实例资产生成指令包、列表与下载）。
- [x] **Task9 测试与端到端验证**

## 关键文件

- 迁移：`migrations/versioned/000213_compile_p1a.up.sql` / `.down.sql`、`migrations/sqlite/000110_compile_p1a.up.sql` / `.down.sql`
- 后端：`internal/application/service/compile/{query,ttl,skill}.go`、`internal/application/repository/compile_skill.go`、`internal/agent/tools/compile_tools.go`、`internal/mcpserver/tools_compile.go`、`internal/container/compile_skill.go`
- 前端：`frontend/src/views/compile/components/CompileSkillPanel.vue`、`CompileSpaceView.vue`、`AssetList.vue`、`frontend/src/api/compile/*`

## 验证记录

### 单元测试

- `go test ./internal/application/service/compile/...`：通过（新增 TTL、自动通过判定、轻量 Skill ZIP、快照过滤用例）。
- `go test ./internal/mcpserver/`、`./internal/types/`、`./internal/router/`：通过（目录与设置页一致、能力映射、路由能力声明）。
- `go test ./internal/agent/tools/ -run "TestCompile|TestAvailableToolDefinitionsDeclareModelHandlePolicies|TestBuildAgentToolCatalog"`：通过。
- `go test ./internal/database/ -run TestSQLiteMigrationsCreateVersionedSchema`：通过（SQLite 迁移版本 110）。
- `go test ./internal/handler/`：通过（顺带修正 P0 遗留断言：maintenance 池队列数 3 → 4）。
- 前端：`npm run type-check` 无 compile 相关报错；`npm run check-i18n` 语言包键一致（仅存在既有的 `sop.create.tpl.createFailed` 缺失，与本次无关）。

### Lite 端到端验证（Docker + SQLite）

1. 迁移：启动日志 `Current migration version: 108` → `Database migrated from version 108 to 110`。
2. 空间开关：`PATCH /compile/spaces/:id` 设置 `auto_approve_enabled=true, auto_approve_threshold=0.9` 成功回显，关闭后回到 `false`；默认创建空间为 `false / 0.85`。
3. TTL 导出：`GET /compile/assets/:id/export?format=ttl` 返回 14011 字节 Turtle，包含 `@prefix`、`rdfs:Class`、`rdf:Property`、实体与关系三元组。
4. 资产查询：`POST /compile/assets/:id/query`（`include_schema=true, limit=3`）返回 `entities=10 / relations=9 / schema objects=6`，实体按 limit 截断为 3。
5. 轻量 Skill：`POST /compile/spaces/:id/skills` 生成 `compile-d02863a8` 并返回 `catalog_id`；下载 ZIP 1125 字节，仅含 `compile-d02863a8/SKILL.md`，frontmatter 合法且包含 MCP / REST 调用说明。
6. MCP 端点：创建仅启用 `compile_list_assets` / `compile_query_asset` 的端点；`tools/list` 返回两个只读工具；`compile_list_assets` 返回已发布资产；`compile_query_asset` 返回快照实例。
7. 自动通过实测：新建开启自动通过的空间（阈值 0.85），执行 Plan → 发布 Schema 触发 Build：`entities approved=6（review_note=高置信度自动通过，conf=0.95）`、`pending=1（conf=0.8）`，`relations approved=5`，符合「仅高置信度自动通过，其余仍待审」。

### 尚未覆盖

- 前端页面未做浏览器级点击验证（仅类型检查与 API 级验证）。
- 标准模式（PostgreSQL + Redis）未重新构建镜像做全链路回归；P1-A 新增迁移 000213 需在标准模式启动时应用。
- 轻量 Skill 尚未在沙箱中安装执行（安装链路属 P2，本次只完成目录注册与下载）。
