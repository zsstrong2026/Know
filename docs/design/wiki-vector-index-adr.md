# ADR：Wiki 页面全量向量索引方案（P4-A1）

- 状态：已采纳（方案 B）
- 日期：2026-12-23
- 关联计划：[P4 后续开发计划](../superpowers/plans/2026-12-23-knowledge-compilation-p4.md)

## 背景

当前 Wiki 混合检索（`SearchPagesAcrossHybrid` / `SearchPagesHybrid`）只在关键字召回之外，取「最近更新的 300 个页面」作为候选，临时调用嵌入模型并在内存中做余弦重排。该方案存在以下问题：

1. 候选窗口外（大量历史页面）的语义相关页面无法被召回；
2. 每次检索都重新计算页面向量，受嵌入接口耗时与限流影响；
3. 页面更新/删除/归档后没有持久化索引可一致性维护；
4. 无法提供重建索引、降级可观测等运维能力。

## 备选方案

### 方案 A：复用 `chunks` 表 + `ChunkTypeWikiPage` 与现有检索向量引擎

- 复用 `chunks` 物理结构，切片 ID 采用 `wp-<pageID>-<n>`，通过现有 Postgres/SQLite/外部向量引擎写入向量。
- 优点：理论上可复用全部检索后端与 ANN 能力。
- 缺点：
  - 现有检索链路强依赖 `knowledges` 元数据 join 与多租户/共享 KB 权限解析，需要合成虚拟知识/文档行并维护其生命周期；
  - `chunks` 承载文档解析、编辑、FAQ、图片等语义，Wiki 页面的版本/归档/重建语义会与文档 chunk 生命周期耦合；
  - 外部检索后端（ES/Qdrant/Milvus 等）需要同步处理 Wiki 专属命名空间与清理，改造面大、回归风险高；
  - `chunks` 现有字段（如 `chunk_type varchar(20)`）对 Wiki 切片状态、模型/维度、内容哈希等描述不足。

### 方案 B：独立 Wiki 向量表 + 检索适配层（已采纳）

- 新增独立表 `wiki_page_embeddings`，一个页面按 800 rune 切分多个片段，每个片段一行，直接保存页面归属、版本、内容哈希、模型/维度、状态与向量。
- 写入侧由 `wikiPageService` 生命周期钩子维护，读取侧由 `WikiPageEmbeddingRepository.RankPagesByVector` 提供向量召回，再与关键字结果在服务层融合。
- 优点：
  - 与文档 `chunks` / `knowledges` 解耦，页面归档、删除、版本更新、重建索引语义清晰；
  - PostgreSQL 有 pgvector 时可选同步 `embedding halfvec` 做库内精确排序；无 pgvector 或 SQLite 时按 BLOB 在应用层排序，行为一致；
  - 作用域过滤直接按授权后的 `knowledge_base_id` 集合过滤，天然满足多租户隔离；
  - 模型或维度变化时只召回匹配 `model_id + dims` 的记录，旧向量不会误参与计算。
- 缺点：需要在业务层维护索引生命周期与重建任务，后续如需大规模 ANN 需再评估 pgvector 索引或外部向量库适配。

## 关键口径

- **权限与多租户隔离**：检索入口先按现有 `access.AuthorizeKBAccess` 授权知识库集合，向量召回仅在该 `knowledge_base_ids` 集合内执行；每条索引记录带 `tenant_id` 与 `knowledge_base_id`。
- **状态**：`pending`（已生成片段待嵌入）/ `indexing` / `ready` / `failed`（记录错误原因）；只有 `ready` 且带向量的记录参与召回。
- **模型与维度**：记录 `model_id` 与 `dims`；检索时仅匹配当前嵌入模型与查询向量维度，切换模型后旧索引不影响检索（自动回退关键字），需通过重建索引任务刷新。
- **降级策略**：
  - 嵌入模型缺失 / 查询嵌入失败 / 索引仓储不可用 / 索引行为空：静默回退纯关键字结果；
  - 向量相似度低于阈值（默认 0.32）不作为语义命中；
  - 关键字召回仍保留原有权重（0.35）与语义权重（0.65）融合，返回 `match_type`（`keyword` / `semantic` / `hybrid`）与 `score`。
- **一致性**：
  - 页面创建、内容更新（标题/正文/摘要/别名/状态变更）、归档、删除时同步替换或清理索引；
  - 仅自动链接改写（`UpdateAutoLinkedContent`）不改变语义，跳过重建；
  - 知识库删除时随 `wiki_pages` 一并清理索引；
  - 重建索引接口支持单页（`slug`）或整库，支持请求上下文取消、单页失败重试一次并返回失败明细。

## 表结构

PostgreSQL（`migrations/versioned/000215_wiki_embeddings.up.sql`）与 SQLite（`migrations/sqlite/000112_wiki_embeddings.up.sql`）同步新增 `wiki_page_embeddings`：

- 主键 `id`：`wpe-<pageID>-<chunkIndex>`
- 归属：`tenant_id`、`knowledge_base_id`、`page_id`、`slug`、`page_version`
- 切片：`chunk_index`、`content`、`content_hash`
- 向量：`model_id`、`dims`、`status`、`error`、`vector`（二进制 float32 小端）
- 索引：`(knowledge_base_id, model_id, dims)`、`(tenant_id, page_id)`、`(knowledge_base_id, status)`

## 重建索引

- 服务层方法：`RebuildWikiEmbeddingIndex(ctx, kbID, slug)`（`slug` 为空表示整库分页重建）。
- HTTP：`POST /api/v1/knowledgebase/:kb_id/wiki/embeddings/rebuild`，可选 body `{ "slug": "..." }`，返回 `pages` / `chunks` / `failed` / `errors`。
- 权限沿用 Wiki 维护接口的 `OwnedWikiKBOrAdmin` + `KBAccessWrite`。
