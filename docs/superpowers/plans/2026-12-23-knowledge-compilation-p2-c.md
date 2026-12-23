# 知识编译 P2-C（Neo4j / GraphRAG 联动与 Wiki 输入 / 语义检索）Implementation Plan & 验证记录

> 日期：2026-12-23
> 关联方案：[knowledge-compilation-plan.md](../../design/knowledge-compilation-plan.md)（P2：Neo4j / GraphRAG 联动、Wiki 作为编译输入与语义检索）
> 前置阶段：[P2-B 实施计划](./2026-12-23-knowledge-compilation-p2-b.md)
> 相关评估：[Wiki 页面作为编译输入评估](../../design/knowledge-compilation-wiki-input-assessment.md)

**Goal:** 落地可选开启的编译图谱 Neo4j 同步（使 GraphRAG 可按源知识库检索编译图谱），以及 Wiki 作为编译输入（显式选择页面 / 目录，派生文档与页面版本证据）与 Wiki 混合语义检索升级（关键字 + 嵌入语义重排，不可用时回退关键字）。

**Architecture:** 不新增数据库表；编译图谱同步由容器注入 Neo4j 适配器（纯 Cypher 覆盖写入，不依赖 APOC），节点同时挂载编译资产专用标签与 GraphRAG 使用的 KB 标签，使现有 `SearchNode/SearchGraph` 与聊天管线按 KB 检索时可命中；Wiki 输入新增 `scope_type=wiki`，把页面渲染为合成来源文档与段落级虚拟切片，来源引用记录 `slug + 页面版本`；Wiki 语义检索通过有界候选（最近更新 300 页）计算查询 / 页面嵌入相似度并与关键字得分融合，嵌入模型缺失或失败时静默回退关键字结果。

---

## 任务清单

- [x] **Task1 类型与接口**
  - `CompileScopeTypeWiki = "wiki"`；`CompileGraphSyncNode / Relation`、`SyncCompileGraphResponse`；`WikiPage` 查询期 `SearchScore / SearchMatch` 字段与 `WikiPageSearchCandidate`。
  - 接口：`CompileService.SyncAssetToNeo4j`、`CompileGraphSyncRepository`、`WikiPageRepository.ListSearchCandidates`；审计动作 `compile.neo4j_synced`。
- [x] **Task2 编译图谱 Neo4j 同步**
  - `neo4j/compile_graph.go`：`SyncCompileGraph`（清理旧编译节点 → 纯 Cypher `MERGE` 节点与按类型分组关系）、`DeleteCompileGraph`；标签 `COMPILEGRAPH_<asset>` + `ENTITY<kb>`；关系类型与标签安全清洗。
  - 编译服务 `neo4j_sync.go`：`SyncAssetToNeo4j`（`NEO4J_ENABLE=true` 才允许；仅已发布实例资产；按实体 `source_refs` 选主来源文档与同文档证据切片；属性摘要写入 Neo4j 节点）；资产下线 / 删除时尽力清理已同步图谱。
  - 接口与入口：`POST /api/v1/compile/assets/:id/sync-neo4j`（Contributor+）；前端资产卡片新增「同步 Neo4j」。
- [x] **Task3 Wiki 混合语义检索**
  - 仓储 `ListSearchCandidates`（标题 / 摘要 / 别名 / 正文片段，按最近更新截断）。
  - 服务 `SearchPagesAcrossHybrid` / `SearchPagesHybrid`：关键字召回 + 嵌入相似度融合（0.35 关键字 + 0.65 语义，语义阈值 0.32），带页面向量缓存；嵌入模型缺失或调用失败时自动回退关键字结果。
  - 接口：`/wiki-search` 支持 `mode=hybrid|keyword`（默认 hybrid），返回 `score / match_type`；单库搜索与 Agent `wiki_search` 对普通纯文本查询优先走混合检索，正则表达式保持关键字 / 正则路径。
- [x] **Task4 Wiki 作为编译输入**
  - `AddSource` 支持 `scope_type=wiki`（KB 需启用 Wiki；`scope_ids` 为页面 slug、slug 目录前缀或分类目录路径，校验至少命中一个页面）。
  - 解析：`resolveWikiSourceDocs` 生成 Wiki 派生来源文档，正文切分为确定性虚拟段落切片 `wp-<pageID>-<n>`；来源引用为 `wiki:<kbID>:<slug>@v<version>|<title>`；Plan / Build / 重要构建复用同一文档与切片加载逻辑。
  - 来源状态：Wiki 来源按页面 slug + 版本校验缺失 / 已过期；Schema 覆盖率分子分母纳入 Wiki 派生来源。
  - 前端引用知识新增「Wiki 页面/目录」来源类型与占位提示，来源列表展示中文类型。
- [x] **Task5 测试与验证**

## 关键文件

- 后端：`internal/types/{compile,wiki_page,audit_log}.go`、`internal/types/interfaces/{compile,wiki_page}.go`、`internal/application/repository/{wiki_page,retriever/neo4j/compile_graph}.go`、`internal/application/service/wiki_search_hybrid.go`、`internal/application/service/compile/{neo4j_sync,wiki_source,service,plan,build,review,quality}.go`、`internal/handler/{compile,wiki_page}.go`、`internal/agent/tools/wiki_tools.go`、`internal/router/routes_compile.go`、`internal/container/container.go`
- 测试：`internal/application/service/compile/p2c_test.go`、`internal/application/repository/retriever/neo4j/compile_graph_test.go`、`internal/application/service/wiki_search_hybrid_test.go`
- 前端：`frontend/src/api/compile/*`、`frontend/src/views/compile/{CompileSpaceView,components/AssetList}.vue`

## 验证记录

### 单元测试

- `go test ./internal/application/service/compile/...`：通过（Neo4j 同步开关、已发布校验、节点 / 关系 / 切片映射、下线清理、Wiki 派生文档解析与来源状态、Wiki 范围校验、Wiki 辅助函数）。
- `go test ./internal/application/repository/retriever/neo4j/`：通过（标签与关系类型清洗、纯 Cypher 语句、未启用驱动错误路径）。
- `go test ./internal/application/service/ -run "TestWiki|TestSearchPages"`：通过（语义召回无字面命中页面、关键字 / 混合命中类型、单库混合检索、嵌入模型缺失回退关键字、余弦相似度）。
- `go test ./internal/handler/ ./internal/router/ ./internal/types/... ./internal/mcpserver/` 与 `go test ./internal/agent/tools/ -run "TestCompile|TestWiki|TestAvailableToolDefinitionsDeclareModelHandlePolicies|TestBuildAgentToolCatalog"`：通过（agent/tools 全量包含既有沙箱 / MCP 环境用例，与本次无关的既有失败未纳入）。
- 前端：`npm run type-check` 无 compile 相关报错（仅既有 workbench 报错）。

### Lite 端到端验证（Docker + SQLite）

1. **Neo4j 开关关闭**：`NEO4J_ENABLE=false` 时 `POST /compile/assets/:id/sync-neo4j` 返回 400 `{"code":1000,"error":"Neo4j sync is not enabled"}`。
2. **Neo4j 同步 + GraphRAG 检索**（真实 `neo4j:2025.10.1` 容器，Lite 开启 `NEO4J_ENABLE=true`）：
   - 对已发布图谱资产执行同步：返回 `synced=true, nodes=10, relations=10, knowledge_bases=[kb]`；Neo4j 内 `MATCH (n:COMPILEGRAPH_<asset>) RETURN count(n)` 为 10，重复同步后仍为 10（幂等覆盖）。
   - `POST /knowledge-bases/:id/graph-search`（GraphRAG 同一 Neo4j `SearchGraph` 适配器与 KB 标签路径）查询「产品A」返回 `entities=5, relations=4, source_chunks=1`；实体属性包含编译图谱摘要（如「类型: 产品 | 版本定位: 标准版产品 | 置信度: 0.950」），关系包含 `has_package` / `belongs_to` / `applicable_to`，证明 GraphRAG 可检索编译图谱。
3. **Wiki 作为编译输入**：
   - 启用 Wiki 的文档库新增 `scope_type=wiki, scope_ids=["entity/product-a"]` 来源返回 201，来源列表展示 `wiki:entity/product-a`；未知 slug 返回 400。
   - 新建仅含该 Wiki 来源的空间并执行 `build template=graph`：任务成功（`completed_docs=["wiki:wi-..."]`），资产统计 `docs=1, entities=6, relations=5`；实体来源引用为 `wiki:<kbID>:entity/product-a@v2|产品A`，证据切片为 `wp-wi-...-0 / -1`。
4. **Wiki 搜索接口**：`POST /wiki-search` 在 `mode=hybrid` 与 `mode=keyword` 下均返回命中的 `entity/product-a`（该测试 KB 无嵌入模型，自动回退关键字，返回 `match_type=keyword, score=1`）。

### 尚未覆盖

- Wiki 语义重排的真实嵌入模型调用未在 Lite E2E 中执行（Lite 测试 KB 未配置嵌入模型，已验证关键字回退路径）；语义召回与混合打分由确定性假嵌入器单测覆盖。
- GraphRAG 完整对话链路（`PluginExtractEntity` / `PluginSearchEntity` 的 LLM 实体抽取 + 会话回答）未在 E2E 中跑通；已通过同一 Neo4j 检索适配器与 KB 标签的 `graph-search` 接口验证数据层可检索。
- 标准模式（PostgreSQL + Redis）未重新构建镜像回归；本次无新增迁移。
