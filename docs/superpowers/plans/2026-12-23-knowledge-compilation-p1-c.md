# 知识编译 P1-C（知识图谱模板与图谱探索视图）Implementation Plan & 验证记录

> 日期：2026-12-23
> 关联方案：[knowledge-compilation-plan.md](../../design/knowledge-compilation-plan.md)（Q7：独立 PostgreSQL 抽取与存储管线，不依赖 Neo4j；Neo4j 同步放 P2）
> 前置阶段：[P1-B 实施计划](./2026-12-23-knowledge-compilation-p1-b.md)

**Goal:** 落地独立 PostgreSQL 知识图谱模板（自由实体 / 关系抽取、存储、审阅、发布、导出，不依赖 Neo4j）与图谱探索视图（复用 `wikiGraphLayout.ts` 力导向布局，展示节点 / 关系 / 属性并联动实例列表）。

**Architecture:** 知识图谱作为新的资产类型 `knowledge_graph` 与编译模板 `graph`，复用现有 `compile_entities` / `compile_relations` 工作区与 `compile_entity_revisions` / `compile_relation_revisions` 发布快照表（PostgreSQL / SQLite 通用，不写入 Neo4j）。`graph` 模板跳过 Plan / Schema 步骤，由构建任务直接使用图谱抽取 Prompt；`CreateRun` 在未指定目标时自动创建 / 复用空间内的 `knowledge_graph` 资产。图谱视图接口返回工作区节点、边、属性与度数，前端 `CompileGraphView.vue` 使用 `stepGraphLayout` 迭代布局并通过「在实例列表查看」与实例审阅列表联动。

---

## 任务清单

- [x] **Task1 图谱模板后端**
  - 类型：`CompileTemplateGraph = "graph"`、`CompileAssetKindKnowledgeGraph = "knowledge_graph"`、`CompileGraphQuery/Node/Edge/Response`。
  - 抽取：`templates/graph/build.md` 自由实体 / 关系 Prompt；`extractDocument` 支持无 Schema 模式（跳过 Schema 注入，仍执行端点归一、证据补全与占位 / 证据质量标记）；`reduceBuild` 在 Schema 为空时不过滤实体 / 关系类型。
  - 入口：`CreateRun` 支持 `template=graph`（仅 build），未指定目标时 `ensureGraphAsset` 自动创建 / 复用图谱资产；`runBuild` 按资产类型区分本体 / 图谱。
  - 兼容：发布、回滚、导出（ZIP / JSON / YAML / TTL）、资产查询、轻量 Skill 对 `knowledge_graph` 视为实例资产（Schema 为空）。
- [x] **Task2 图谱数据接口**
  - `GetAssetGraph(ctx, assetID, filter)`：按状态筛选工作区实体 / 关系，计算节点度数，仅保留两端在节点集合内的边，支持 `limit` 截断；`GET /api/v1/compile/assets/:id/graph`（Viewer+ / retrieve）。
- [x] **Task3 前端**
  - `CompileComposer.vue`：新增「本体语义 / 知识图谱」模板切换，图谱模式无需 Schema 与必填目标。
  - `CompileSpaceView.vue`：中间区新增「实例审阅 / 图谱视图」切换，图谱资产默认进入图谱视图；点击「在实例列表查看」联动实例审阅。
  - `CompileGraphView.vue`：复用 `wikiGraphLayout.ts`（`stepGraphLayout`、`graphNodeRadius`、`initialGraphViewport`）渲染 SVG 力导向图，按实体类型着色、按度数缩放节点；节点 / 边详情展示属性、置信度、质量提示与关联关系。
  - `InstanceReviewTable.vue`：新增类型与关键词筛选，支持图谱定位联动；`AssetList.vue` / `CompileSkillPanel.vue` 支持知识图谱资产。
- [x] **Task4 测试与验证**

## 关键文件

- 后端：`internal/application/service/compile/graph.go`、`templates/graph/build.md`、`build.go`、`service.go`、`review.go`、`export.go`、`ttl.go`、`query.go`、`skill.go`、`internal/handler/compile.go`、`internal/router/routes_compile.go`
- 测试：`internal/application/service/compile/p1c_test.go`
- 前端：`frontend/src/views/compile/components/CompileGraphView.vue`、`CompileComposer.vue`、`InstanceReviewTable.vue`、`CompileSpaceView.vue`、`AssetList.vue`、`CompileSkillPanel.vue`、`frontend/src/api/compile/*`

## 验证记录

### 单元测试

- `go test ./internal/application/service/compile/...`：通过（新增图谱资产自动创建 / 复用与目标类型校验、图谱视图节点 / 边 / 度数 / 悬空边过滤 / limit 截断、图谱模板 Prompt 与实例类型判定用例）。
- `go test ./internal/handler/ ./internal/router/`：通过。
- 前端：`npm run type-check` 无 compile 相关报错（仅既有 workbench 报错）。

### Lite 端到端验证（Docker + SQLite，`NEO4J_ENABLE=false`）

1. **图谱构建独立运行**：`POST /compile/spaces/:id/runs` 提交 `{type:"build", template:"graph"}`，自动创建 `knowledge_graph` 资产并完成构建（`done=1 failed=0`），无需 Neo4j。
2. **图谱实例**：资产 `stats={docs:1, entities:10, relations:10}`；实体类型为自由抽取（产品 / 产品线 / 套餐等），关系类型为 `has_package` / `applicable_to` / `belongs_to` 等。
3. **图谱视图接口**：`GET /compile/assets/:id/graph` 返回 10 节点 / 10 边，节点携带属性、度数（如「产品A」degree=4），边携带类型与端点；`status=approved` 过滤同样生效。
4. **审阅与发布**：全量通过 10 实体 / 10 关系后发布，资产状态 `published`、版本 v1。
5. **导出与查询**：TTL 导出 8333 字节且包含 `compile:entity/` 与 `compile:relation/`；查询接口返回 v1、10 实体 / 10 关系并支持 `limit`。
6. **实例筛选联动**：`entity_type=产品&query=产品A` 返回 1 条，验证图谱定位到实例列表的后端筛选链路。

### 尚未覆盖

- 图谱探索视图未做浏览器级交互验证（仅类型检查与接口级验证）。
- 图谱构建未注入业务目标 Prompt 作为抽取关注点（当前仅用于资产命名）。
- Neo4j 可选同步与 GraphRAG 联动按方案留待 P2。
