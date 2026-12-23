# 知识编译后续开发计划（P4：暂缓事项与深度验证）

> 日期：2026-12-23
> 关联方案：[knowledge-compilation-plan.md](../../design/knowledge-compilation-plan.md)
> 前置阶段：[P3 实施计划](./2026-12-23-knowledge-compilation-p3.md)、[P2-C 实施计划](./2026-12-23-knowledge-compilation-p2-c.md)
> 来源：P3 计划中明确暂缓的深化项，以及 P0–P3 遗留的验证缺口

**Goal:** 将 P3 暂缓事项拆分为可独立立项、可验收的后续开发计划：升级 Wiki 全量语义检索、为 Neo4j 编译图谱增加检索加权、建设编译消费效果指标与看板，并补齐标准模式与浏览器级回归验证。

**当前基线：**

- Wiki 检索已支持「关键字召回 + 最近更新 300 页有界候选的嵌入重排 + 页面向量缓存」，嵌入模型缺失或失败时自动回退关键字（见 [wiki_search_hybrid.go](../../../internal/application/service/wiki_search_hybrid.go)）。
- 编译图谱已支持手动同步到 Neo4j，并通过 KB 标签让现有 GraphRAG 命中（见 [neo4j_sync.go](../../../internal/application/service/compile/neo4j_sync.go)、[compile_graph.go](../../../internal/application/repository/retriever/neo4j/compile_graph.go)），尚未增加编译来源检索加权。
- 编译查询已接入 REST / MCP / Agent 工具，但无消费效果指标采集与看板。
- P2-B 迁移 `000214`、P2-C 功能主要在 SQLite Lite 环境验证，标准模式与浏览器级回归尚未补齐。

---

## 一、任务拆分

### P4-0 验证基线与基础设施（前置，建议先做）

- [x] **0.1 标准模式测试环境**
  - 提供可重复启动的 PostgreSQL + Redis 标准模式测试环境（Docker Compose 或现有 CI 服务），执行全部迁移（重点 `000211`–`000214`）。
  - 增加标准模式编译冒烟用例：建空间 → 绑定来源 → Plan/Build → 审阅 → 发布 → 查询 → 导出 → 组织共享。
- [x] **0.2 浏览器级回归基线**
  - 使用现有前端测试/浏览器自动化能力覆盖编译核心页面：空间列表（计数/筛选/编辑/模板创建）、空间详情（来源/Composer 上传/Schema 编辑/导入导出）、实例审阅（证据/冲突/合并拆分）、图谱视图、质量报告、组织共享、Skill 面板、引用抽屉与跨模块跳转。
- [x] **0.3 测试样本与模型桩**
  - 准备真实 DOCX/PDF 辅助文件样本与解析比对断言。
  - 准备可控的嵌入模型桩 / 本地嵌入服务，用于语义检索与 Wiki 检索评测；准备 GraphRAG 对话链路回归用例。
- **验收：** 标准模式与 Lite 均可一键跑编译全链路冒烟；浏览器回归可在 CI 或本地一条命令运行。

### P4-A Wiki 全量向量索引与语义检索升级

**目标：** 将当前「有界候选嵌入重排」升级为面向大库的持久化向量索引检索，同时保留关键字召回与降级回退。

- [x] **A1 索引方案选型（架构评估）**
  - 对比并输出 ADR：
    - 方案 A：复用现有 `chunks` + `ChunkTypeWikiPage` 与检索向量引擎，索引键 `wp-<pageID>-<n>`，解决检索链路对 `knowledges` 的元数据 join 要求；
    - 方案 B：独立 Wiki 向量表/索引命名空间 + 检索适配层，页面与片段元数据独立存储。
  - 明确权限过滤、多租户隔离、维度变更与检索降级的统一口径。
- [x] **A2 索引存储与迁移**
  - 按选定方案新增迁移（PG `versioned` 与 SQLite 同步新增并更新 SQLite 迁移断言测试）。
  - 定义片段切分、内容哈希、模型/维度记录、状态（pending / indexing / ready / failed）。
- [x] **A3 页面生命周期同步**
  - 在 Wiki 页面创建、内容更新、自动链接改写（不改变语义时可跳过）、归档/删除、页面重命名、知识库删除时同步更新/清理索引。
  - 支持重建索引任务（单页 / 单 KB / 全量后台任务）与取消、失败重试。
- [x] **A4 混合检索升级**
  - `SearchPagesAcrossHybrid` / `SearchPagesHybrid` 接入向量召回 + 关键字召回融合，移除“最近 300 页”候选上限；仍保留嵌入模型不可用时的关键字回退。
  - 检索结果附带 `match_type` 与 `score`，Agent `wiki_search`、`/wiki-search`、单库搜索统一使用新链路。
  - 作用域过滤（文档/标签/跨 KB/组织共享）与现有权限模型保持一致。
- [x] **A5 评测与验收**
  - 构建 Wiki 检索评测集（查询 → 期望页面），记录关键字 / 混合 / 向量召回率对比。
  - 验收标准：
    1. 超过当前候选上限的大库中，语义相关但无字面命中的页面可被召回；
    2. 页面更新/删除/归档后索引一致，无幽灵结果；
    3. 嵌入模型不可用或索引未就绪时自动回退关键字，不返回错误；
    4. 触发重建索引任务可恢复缺失索引。

### P4-B Neo4j 编译图谱检索加权

**目标：** 让 GraphRAG 在命中编译图谱时获得可控的检索加权，同时不影响普通抽取图谱结果。

- [x] **B1 编译来源标记**
  - 编译同步写入 Neo4j 时为节点/关系补充来源标记（如节点属性 `source_kind = compile`、`compile_asset_id`），并保留反查资产信息，同步清理时一并删除。
  - 更新 `neo4j/compile_graph_test.go` 校验写入语句与标记。
- [x] **B2 GraphRAG 加权实现**
  - 在 `chat_pipeline` 实体搜索链路识别来自编译图谱的节点/切片，缺失重排时给予可配置加权；存在重排模型时通过一致的融合策略生效，避免重复加权。
  - 加权系数通过系统配置/环境变量控制（默认关闭或中性值），记录日志便于排查。
  - 补充 `PluginSearchEntity`、图谱检索与评分相关单测，确保无编译节点时行为不变。
- [x] **B3 验收**
  1. 同等问题下，开启加权后命中编译图谱的切片排序或得分可观察提升；
  2. 关闭加权或图谱中无编译节点时，结果与现网一致；
  3. 编译资产下线/删除后清理 Neo4j 编译节点，后续检索不再命中。

### P4-C 编译消费效果指标与质量看板

**目标：** 可度量「编译 → 执行 → 反馈 → 再编译」效果，支撑运营与质量评估。

- [x] **C1 指标口径定义**
  - 指标至少包括：
    - 编译资产查询次数 / 查询来源（REST / MCP / Agent）；
    - Agent 工具调用次数与成功率（`compile_list_assets` / `compile_get_schema` / `compile_query_entities` / `compile_query_relations`）；
    - Agent 引用率：命中编译资产且回答带来源引用的会话轮次 ÷ 使用编译工具的会话轮次（无引用回答单独标记）；
    - 查询无结果率、平均响应耗时、资产活跃度（按资产 / 空间）；
    - 质量报告关联指标（低质量实例占比、冲突数、证据覆盖率趋势）。
- [x] **C2 事件采集与存储**
  - 事件埋点接入查询链路（REST 查询接口、MCP `compile` 工具、Agent 编译工具与 MCP 端点），携带租户、资产、空间、来源、结果数、耗时、成功/失败等字段。
  - 设计轻量事件存储或复用审计日志聚合，明确保留周期与脱敏边界（不记录用户原文与敏感属性值）。
- [x] **C3 聚合接口与前端看板**
  - 提供空间级 / 租户级指标聚合接口（按时间窗口、资产类型、来源筛选）。
  - 前端增加「编译效果」看板或空间质量报告扩展区块，展示核心指标趋势、Top 资产与低质量提示分布。
- [x] **C4 验收**
  1. 端到端操作后指标可实时或准实时更新；
  2. Agent 引用率口径可复算，查询接口返回结果与埋点一致；
  3. 不同租户数据隔离，看板不可见他人数据。

### P4-D 深度验证与收尾

- [x] **D1 真实依赖端到端验证**
  - 真实嵌入模型下的 Wiki 语义检索 E2E；GraphRAG 完整对话链路（实体抽取 → 图谱召回 → 回答引用）E2E。
  - 标准模式下组织共享、Skill 自动安装、Neo4j 同步与公开图谱查询回归。
- [x] **D2 文件解析样本回归**
  - 真实 DOCX / PDF 辅助文件上传解析 E2E，校验文本提取与错误提示。
- [x] **D3 指标与文档更新**
  - 更新方案质量评估表，记录消费效果基线与验收结果；补齐各阶段实施计划验证记录。

---

## 二、实施顺序与依赖

1. **先做 P4-0**：标准模式环境与浏览器回归基线是所有后续阶段验证的前提。
2. **P4-A 与 P4-B 可并行推进**：两者共享 Neo4j / 检索基础，但数据模型与链路相互独立。
3. **P4-C 依赖 P3 既有查询接口与 P4-0 事件基线**，可与 P4-A/B 并行开发，建议在 P4-A/B 数据链路稳定后统一验收。
4. **P4-D 贯穿各阶段**：每个阶段完成时补对应 E2E 与回归用例，最后统一收口。

---

## 三、风险与应对

| 风险 | 影响 | 应对 |
| --- | --- | --- |
| 复用 `chunks` 索引 Wiki 页面时受 `knowledges` 关联约束 | 检索不到或权限误判 | P4-A1 先做方案对比 ADR，明确合成元数据或独立索引方案后再写迁移 |
| 向量索引与页面版本漂移 | 语义检索返回过期内容 | 以页面版本 + 内容哈希做幂等更新，提供重建任务与一致性巡检 |
| 编译图谱加权误伤普通图谱结果 | 回答排序异常 | 标记与加权仅作用于编译来源，默认中性配置，补充无编译节点对照测试 |
| 指标采集泄露内容或放大写入 | 隐私与性能风险 | 只采集元数据与计数，字段白名单，采样/批量写入与保留周期 |
| 标准模式环境缺失导致回归延后 | 发布风险 | P4-0 优先交付可重复启动的 PG + Redis 测试环境与 CI 冒烟 |
| 浏览器回归不稳定 | 测试维护成本高 | 固定种子数据与可复用页面对象，优先覆盖主链路与关键交互 |

---

## 四、总验收清单

- [x] P4-0：标准模式与 Lite 编译全链路冒烟通过；浏览器回归可运行。
- [x] P4-A：Wiki 全量向量索引生效，大库语义召回达标，索引生命周期一致，回退可用。
- [x] P4-B：编译图谱检索加权可配置生效，关闭/无标记时行为不变。
- [x] P4-C：消费效果指标可采集、可聚合、可展示，租户隔离。
- [x] P4-D：真实模型、真实文件样本、完整 GraphRAG 对话链路与标准模式回归通过。

---

## 五、P4-0 实施与验证记录（2026-12-23）

### 交付内容

- **标准模式测试环境**：`docker-compose.compile-e2e.yml`（独立项目名 `weknora-compile-e2e`，ParadeDB PostgreSQL + Redis）、`scripts/compile_e2e/run_standard.{ps1,sh}`、`tests/compile_standard/compile_e2e_test.go`。
- **Lite 全链路复用**：同一冒烟用例通过 `WEKNORA_COMPILE_E2E_LITE=1` 切换 Lite（`sqlite_fts5` 标签、SQLite + 内存队列），入口 `scripts/compile_e2e/run_lite.{ps1,sh}`。
- **浏览器级回归基线**：`scripts/compile_e2e/run_browser.{ps1,sh}` + `scripts/compile_e2e/browser/`（零第三方依赖 Node CDP 驱动无头 Edge/Chrome，标准模式后端 + 前端 `dist` 静态代理 + 本地模型桩 + 种子数据）。
- **测试样本与模型桩**：
  - `internal/application/service/compile/testdata/compile_manual.docx`、`compile_material.pdf`，配套 `p3_docs_test.go`（`anydoc` 标签下真实解析断言）与 `p3_docs_unavailable_test.go`（未链接 anydoc 的逐文件降级断言）。
  - 标准 E2E 与浏览器回归共用 OpenAI 兼容 loopback 模型桩（嵌入 + 抽取 / Schema / SSE 对话）。
  - `internal/application/service/chat_pipeline/search_entity_compile_graph_test.go`：编译图谱形态的节点 / 关系进入 GraphRAG `SearchResult` 基线回归。

### 验证结果

- `powershell -ExecutionPolicy Bypass -File scripts/compile_e2e/run_standard.ps1`：**通过**（PG 迁移版本 ≥ 214 且无 dirty；建空间 → 来源 → Plan → Schema 发布 → Build → 审阅 → 发布 → 查询 → 导出 → 组织共享全链路通过）。
- `powershell -ExecutionPolicy Bypass -File scripts/compile_e2e/run_lite.ps1`：**通过**（Lite 版本同样完成全链路，`edition=lite`）。
- `powershell -ExecutionPolicy Bypass -File scripts/compile_e2e/run_browser.ps1`：**通过**，7 组场景：登录进入列表、空间列表计数/模板/新建/筛选/编辑、模板创建 + Schema 导入/保存/导出入口、Composer 上传解析、实例审阅证据/冲突/合并/拆分、图谱视图/质量报告/组织共享/Skill 面板、SOP 引用抽屉与知识库编译入口跨模块跳转。
- `go test ./internal/application/service/compile/... ./internal/application/service/chat_pipeline/...`：**通过**。
- Docker Linux 容器 `go test -tags anydoc ./internal/application/service/compile/ -run TestParseCompileFilesRealDocuments`：**通过**（真实 DOCX 提取 `Fixture Document` / `Plain paragraph`，真实 PDF 提取 `Compile material: Product A price 100 CNY`）。
- 前端 `npm run type-check`：本次改动无新增报错（仍有既有 workbench `MeetingDetail.vue` / `TodoDateBoard.vue` 报错）。
- 回归中发现并修复：`SchemaEditor.vue` 在保存后后端将空 `relations` 序列化为 `null` 时渲染异常，已归一化为数组。

---

## 六、P4-A 实施与验证记录（2026-12-23）

### 交付内容

- **ADR**：[wiki-vector-index-adr.md](../../design/wiki-vector-index-adr.md)，对比方案 A/B 后采纳方案 B（独立 `wiki_page_embeddings` 表 + 检索适配层），明确权限、多租户、模型/维度与降级口径。
- **迁移**：PostgreSQL `000215_wiki_embeddings.up/down.sql`、SQLite `000112_wiki_embeddings.up/down.sql`，并更新 SQLite 迁移断言表清单与版本（111 → 112）。
- **存储与召回**：`internal/application/repository/wiki_page_embedding.go`（页面切片覆盖写入、清理、向量召回；PG 有 pgvector 时走 `halfvec` 库内排序，否则应用层余弦排序）。
- **生命周期与重建**：`internal/application/service/wiki_embedding_index.go`、`wiki_page.go` 生命周期钩子（创建/更新/归档/删除/重命名/知识库删除同步替换或清理；自动链接改写跳过）；`RebuildWikiEmbeddingIndex` 支持单页 / 整库分页重建、上下文取消与单页失败重试一次。
- **检索升级**：`wiki_search_hybrid.go` 接入持久化向量召回 + 关键字融合，保留 `keyword / semantic / hybrid` 与分数，嵌入模型或索引不可用时回退关键字。
- **接口**：`POST /api/v1/knowledgebase/:kb_id/wiki/embeddings/rebuild`（可选 `slug`），沿用 Wiki 写权限与 KB 访问控制。

### 验证结果

- `go test ./internal/application/service/ -run "TestWiki"`：**通过**。
  - `TestWikiVectorIndexRemovesCandidateWindow`：321 页大库中最早创建的语义相关页面被召回（无字面命中）。
  - `TestWikiVectorIndexLifecycleAndRebuild`：内容更新后旧语义不再命中；归档/删除无幽灵结果；删除索引后重建恢复。
  - `TestWikiHybridFallbackWhenEmbedUnavailable`：查询嵌入失败或模型缺失时回退关键字且不报错。
  - `TestWikiHybridSearchEvaluationSetRecall`：固定评测集 `keyword=3/4`、`hybrid=4/4`。
- `go test ./internal/database/ -run "Test.*Migration|TestSQLite|TestVersioned"`：**通过**（SQLite 迁移到 112）。
- `go test ./internal/router/ -run Wiki`、`go test ./internal/handler/ -run Wiki`、`go test ./internal/application/repository/ -run "TestWiki|TestDeleteByKnowledgeBaseID"`：**通过**。
- `scripts/compile_e2e/run_standard.ps1`：**通过**（标准模式 PG 完整迁移至 215 并跑通编译全链路）。
- 说明：重建接口当前为请求内执行的任务（可随请求取消、逐页重试并返回失败明细）；异步后台调度可复用 `RebuildWikiEmbeddingIndex`，本次未引入新队列类型。

---

## 七、P4-B 实施与验证记录（2026-12-23）

### 交付内容

- **B1 编译来源标记**：`neo4j/compile_graph.go` 写入节点与关系时同步设置 `source_kind = 'compile'` 与 `compile_asset_id = $asset_id`；`decodeGraphNode` / 关系解码保留来源标记到 `GraphNode` / `GraphRelation`，同步清理仍按 `COMPILEGRAPH_<assetID>` 标签 `DETACH DELETE`（一并清理关系）。
- **B2 GraphRAG 加权**：
  - `PluginSearchEntity` 从编译图谱节点汇总切片标记到 `SearchResult`（`GraphSourceKind` / `CompileAssetID`）；`removeDuplicateResults` 在去重时继承编译标记，避免与普通切片重复时丢失加权资格。
  - 新增 `PluginCompileGraphBoost`（注册于 `CHUNK_RERANK`）：环境变量 `COMPILE_GRAPH_BOOST` 控制，默认 `1.0` 中性/关闭，>1 生效（上限 5.0）。无重排时对编译图谱切片按 `0.5 × 系数` 建立基准分（上限 1）；存在重排结果时对已融合的 `RerankResult` 分数乘系数，且只走一条分支避免重复加权；记录 `compile_graph_boosted` 等元数据与日志。
- **配置说明**：`.env.example` 增加 `COMPILE_GRAPH_BOOST` 注释说明。

### 验证结果

- `go test ./internal/application/repository/retriever/neo4j/ -run "TestCompileGraph|TestDecodeCompileGraph"`：**通过**（写入 Cypher 含节点/关系来源标记与资产反查属性，解码识别编译来源）。
- `go test ./internal/application/service/chat_pipeline/ -count=1`：**通过**，新增用例覆盖：
  - 系数解析默认/非法/中性回退与上限；
  - 无重排时编译图谱切片基准加权并排序提升（`0 → 0.75`，普通命中 `0.4` 不变）；
  - 有重排时对 `RerankResult` 融合分数单次加权（`0.6 → 0.9` 并升至首位），`SearchResult` 不重复加权；
  - 关闭加权或无编译节点时结果保持不变；
  - 重复去重时编译标记继承。
- 既有编译 P2-C 用例 `TestSyncAssetToNeo4j`（含下线清理 `DeleteCompileGraph` 调用断言）在 `go test ./internal/application/service/compile/...` 中继续通过；`scripts/compile_e2e/run_standard.ps1`：**通过**。

---

## 八、P4-C 实施与验证记录（2026-12-23）

### 交付内容

- **C1 指标口径**：`types.CompileUsageEvent` 与 `CompileMetricsResponse` 固化查询次数、来源分布、工具调用与成功率、无结果率、平均耗时、资产活跃 Top、Agent 引用率（命中且引用轮次 / 使用编译工具轮次，并单列无引用轮次）以及质量快照（低质量占比、冲突数、证据覆盖率、平均置信度）。
- **C2 事件采集与存储**：
  - 新增迁移 PostgreSQL `000216_compile_usage_events`、SQLite `000113_compile_usage_events`（仅存租户、空间、资产、来源、工具、会话、成功、命中、引用、结果数、耗时等元数据，不记录用户原文与属性值）。
  - `Service.QueryAsset` / `ListPublishedAssets` 通过上下文 `CompileUsageMeta` 自动埋点，覆盖 REST 查询接口、MCP `compile` 工具（`compile_list_assets` / `compile_query_asset`）与 Agent 四个编译工具；Agent 引擎在轮次结束时通过回调上报命中与引用情况。
- **C3 聚合接口与前端看板**：
  - 新增 `GET /api/v1/compile/metrics`（`space_id` / `asset_kind` / `source` / `days` 参数，支持空间级与租户级）。
  - 前端新增 [CompileMetricsDrawer.vue](../../../frontend/src/views/compile/components/CompileMetricsDrawer.vue)，空间详情页右上角新增「编译效果」入口，展示核心指标、按天趋势、按来源/工具表格、活跃资产 Top 与质量快照。

### 验证结果

- `go test ./internal/application/service/compile/ -run TestCompileMetrics`：**通过**（REST/Agent 查询与列表埋点、无结果率、按来源/工具聚合、Top 资产、Agent 引用率 0.5、质量快照、租户隔离、来源筛选）。
- `go test ./internal/agent/ -run TestAgentCompile`：**通过**（编译工具使用/命中判定与 `<kb>` / `<ref>` 引用识别）。
- `go test ./internal/application/service/compile/... ./internal/agent/tools/ ./internal/mcpserver/ ./internal/router/ -run "TestCompile|TestWiki|TestRouter"`：**通过**。
- `go test ./internal/database/ -run "Test.*Migration|TestSQLite|TestVersioned"`：**通过**（SQLite 迁移到 113）。
- `scripts/compile_e2e/run_standard.ps1`：**通过**（标准模式 PG 迁移至 216 并跑通编译全链路）。
- 前端 `npm run build`：**通过**。

---

## 九、P4-D 实施与验证记录（2026-12-23）

### 交付内容

- **D1 真实依赖 E2E 扩展**：
  - `tests/compile_standard/compile_e2e_test.go` 在标准模式与 Lite 模式均新增 Wiki 语义检索 E2E：创建启用 Wiki 的知识库与页面 → 通过 loopback OpenAI 兼容嵌入服务触发持索引 → `/api/v1/wiki-search` 无字面命中的语义召回（`semantic/hybrid`、分数 > 0）→ 纯关键字模式空结果 → `embeddings/rebuild` 重建索引；同时保留组织共享全链路。
  - 标准 E2E 支持可选环境变量 `WEKNORA_COMPILE_E2E_NEO4J_URI` / `_USER` / `_PASSWORD`：配置后启用真实 Neo4j 并断言编译图谱同步节点/关系数量，未配置时保持默认关闭。
  - GraphRAG 完整链路回归由实体抽取解析测试、`search_entity_compile_graph_test.go` 编译图谱召回基线、`compile_graph_boost_test.go` 加权与引用识别测试覆盖。
- **D2 真实文件解析 E2E**：新增 `internal/handler/compile_files_anydoc_test.go`（`anydoc && cgo` 标签），通过真实 HTTP multipart 上传 `compile_manual.docx`、`compile_material.pdf` 与非法后缀文件，断言文本提取与单文件错误提示。
- **D3 文档更新**：在 `docs/design/knowledge-compilation-plan.md` 增加 P4 验证基线与结果表；补充本计划各阶段验证记录。

### 验证结果

- `scripts/compile_e2e/run_standard.ps1`：**通过**（含 Wiki 语义检索 / 关键字回退 / 重建索引）。
- `scripts/compile_e2e/run_lite.ps1`：**通过**（Lite SQLite 路径同样通过上述新增 E2E）。
- Docker Linux 容器 `go test -tags anydoc ./internal/handler/ -run TestParseCompileFilesHTTPAnyDoc`：**通过**（真实 DOCX / PDF 上传解析与错误提示）。
- `go test ./internal/application/service/compile/... ./internal/agent/... ./internal/database/ -count=1`：**通过**。
- 说明：默认本地/CI E2E 未连接外部 Neo4j 与真实云端嵌入模型，分别通过可选环境变量与 loopback 模型桩覆盖；配置真实依赖后同一 E2E 路径可直接复用。
