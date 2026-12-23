# 知识编译 P2-A（质量报告与行业模板）Implementation Plan & 验证记录

> 日期：2026-12-23
> 关联方案：[knowledge-compilation-plan.md](../../design/knowledge-compilation-plan.md)（P2：组织共享、质量报告页、行业模板与预置 Schema 等）
> 前置阶段：[P1-C 实施计划](./2026-12-23-knowledge-compilation-p1-c.md)

**Goal:** 落地资产质量报告（按资产展示关键指标与低质量实例清单）与内置行业模板（至少 2 个，一键创建空间并生成初始 Schema 草稿）。

**Architecture:** 质量报告直接读取工作区实体 / 关系（无需新表），在服务层汇总审阅进度、证据覆盖率、平均置信度、低置信度 / 冲突 / 质量提示、Schema 覆盖率与来源缺失 / 过期，并按置信度升序返回低质量实例清单；行业模板以内置 Schema 定义在服务层，创建接口复用 `CreateSpace` 后生成 `ontology_schema` 草稿资产并记录审计，前端由空间列表一键进入空间并自动打开生成的 Schema。

---

## 任务清单

- [x] **Task1 质量报告后端**
  - 类型：`CompileQualityReportQuery`、`CompileQualityReport`、`CompileQualityIssue`。
  - 服务：`quality.go` 的 `GetQualityReport(ctx, assetID, query)`；支持 `low_confidence_threshold`（默认 0.85，校验 `(0,1]`）与 `limit`（默认 50，上限 200）；Schema 资产返回对象 / 关系数与引用文档数，实例资产计算审阅进度、证据覆盖率（`source_refs` 与 `chunk_refs` 均非空）、平均置信度、低置信度 / 冲突 / 质量提示数、Schema 覆盖率（被实例引用覆盖的文档 ÷ 资产引用文档）与低质量实例清单（原因：低置信度 / 属性冲突 / 缺少证据 / 质量提示）。
  - 路由：`GET /api/v1/compile/assets/:id/quality-report`（Viewer+ / retrieve）。
- [x] **Task2 行业模板后端**
  - 预置 3 个模板：`product_pricing`（产品与定价）、`customer_support`（客户服务与故障处理）、`project_delivery`（项目交付管理），均含推荐目标、适用场景与完整 Schema（对象、属性、枚举、关系与基数）。
  - 接口：`GET /api/v1/compile/templates`（Viewer+）、`POST /api/v1/compile/templates/:template_id/spaces`（Contributor+）；一键创建空间并生成初始 `ontology_schema` 草稿资产，记录审计 `compile.template_applied`；资产创建失败时回滚空间。
- [x] **Task3 前端**
  - 空间列表 `CompileSpaces.vue` 新增「行业模板 · 一键创建空间」卡片区，展示名称、对象 / 关系数、说明、适用场景与推荐目标；点击后创建并跳转空间详情（携带 `asset` 参数直接打开生成的 Schema）。
  - 空间详情 `CompileSpaceView.vue` 支持读取 `asset` 查询参数自动打开对应资产；资产卡片新增「质量报告」入口。
  - 新增 `CompileQualityReportDrawer.vue`：展示实例总数、审阅进度、证据覆盖率、平均置信度、属性冲突、质量提示、Schema 覆盖率、来源缺失 / 过期、质量提示分布与低质量实例表格（类别、类型、名称、置信度、状态、原因、质量提示 / 冲突）。
- [x] **Task4 测试与验证**

## 关键文件

- 后端：`internal/types/compile.go`、`internal/types/audit_log.go`、`internal/application/service/compile/quality.go`、`internal/application/service/compile/templates.go`、`internal/types/interfaces/compile.go`、`internal/handler/compile.go`、`internal/router/routes_compile.go`
- 测试：`internal/application/service/compile/p2a_test.go`
- 前端：`frontend/src/views/compile/CompileSpaces.vue`、`CompileSpaceView.vue`、`components/CompileQualityReportDrawer.vue`、`components/AssetList.vue`、`frontend/src/api/compile/*`

## 验证记录

### 单元测试

- `go test ./internal/application/service/compile/...`：通过（质量报告指标 / 低质量清单 / limit 与阈值校验、Schema 资产报告、3 个行业模板 Schema 合法性与一键创建空间含自定义名称 / 可见性 / 未知模板校验）。
- `go test ./internal/handler/ ./internal/router/ ./internal/types/...`：通过。
- `go test ./internal/agent/tools/ -run "TestCompile|TestAvailableToolDefinitionsDeclareModelHandlePolicies|TestBuildAgentToolCatalog"`、`go test ./internal/mcpserver/ -run "Compile|Catalog|Tools"`：通过。
- 前端：`npm run type-check` 无 compile 相关报错（仅既有 workbench 报错）。

### Lite 端到端验证（Docker + SQLite，`NEO4J_ENABLE=false`）

1. **模板列表**：`GET /compile/templates` 返回 3 个模板：`product_pricing(4/3)`、`customer_support(4/3)`、`project_delivery(5/4)`。
2. **一键创建空间**：`POST /compile/templates/product_pricing/spaces` 返回 201：空间 + `ontology_schema` 草稿资产（`stats={"objects":4,"relations":3}`）；资产详情中 `schema.objects=4`、`schema.relations=3`；空间资产列表包含「产品与定价 Schema」。
3. **Schema 资产质量报告**：`GET /compile/assets/:id/quality-report` 返回 `asset_kind=ontology_schema`、`schema_objects=4`、`schema_relations=3`、`issues=[]`。
4. **实例资产质量报告**（复用 P1-C 图谱资产）：`GET /compile/assets/:id/quality-report` 返回 `entities=10 / relations=10 / review_progress=1 / evidence_coverage=1 / average_confidence=0.935 / conflict_count=0 / flagged_count=3 / schema_coverage=1/1 / issue_total=3`，低质量清单 3 条关系均因「质量提示」入选；`limit=2&low_confidence_threshold=0.95` 时 `low_confidence_count=6`、`issue_total=9` 且清单截断为 2 条，验证阈值与截断生效。

### 尚未覆盖

- 前端页面未做浏览器级点击验证（仅类型检查与接口级验证）。
- 一键创建空间仅生成初始 Schema 与空间，引用知识需在空间内继续添加；未自动触发 Plan / Build。
- P2-B（组织共享 + Skill 自动安装）、P2-C（Neo4j / GraphRAG 与 Wiki 语义检索）待后续阶段实施。
