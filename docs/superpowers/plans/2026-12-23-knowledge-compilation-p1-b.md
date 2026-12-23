# 知识编译 P1-B（实例合并拆分与持续导入）Implementation Plan & 验证记录

> 日期：2026-12-23
> 关联方案：[knowledge-compilation-plan.md](../../design/knowledge-compilation-plan.md)（Q1–Q27）
> 前置阶段：[P1-A 实施计划](./2026-12-23-knowledge-compilation-p1-a.md)
> 配套评估：[Wiki 页面作为编译输入评估](../../design/knowledge-compilation-wiki-input-assessment.md)

**Goal:** 落地实例合并 / 拆分（关系端点随合并重连、写审计）与持续导入自动增量（`mode=continuous`、文档级水位、后台水位扫描、只编译变更文档）；完成 Wiki 页面作为编译输入的评估。

**Architecture:** 合并 / 拆分在单个仓储事务内更新目标或新实体、重连 / 去重关系并删除被合并实体；合并会把来源名称与别名写入目标别名，Build Reduce 增加「按已有别名解析候选实体」，保证后续重建归并到目标而不是重建被合并实体。持续导入使用 `compile_sources.watermark` 的文档级 `updated_at` 水位：`POST /compile/sources/:source_id/sync` 与每分钟一轮的后台扫描（仅 `continuous` 来源、跳过私有空间）共用同一同步逻辑，创建携带 `CompileRunScope{incremental, source_id, doc_ids}` 的 Build 任务，Build 只处理变更文档并在成功后推进水位。

---

## 任务清单

- [x] **Task1 持续导入与增量构建**
  - 类型：`CompileSourceWatermark`、`CompileRunScope`、`SyncCompileSourceRequest/CompileSourceSyncResponse`。
  - 仓储：`UpdateSource`、`ListContinuousSources`（跨租户，仅后台扫描）、`ListRunsBySpace`。
  - 服务：`SyncSource`（水位 diff → 新增 / 更新文档 → 在途任务去重 → 创建增量 Build）、`ScanContinuousSources`（后台扫描，跳过私有空间）、`updateSourceWatermark`（仅按构建成功文档推进水位）。
  - Build：`runBuild` 按 `CompileRunScope` 过滤文档，未变更文档不重复编译；成功后推进来源水位与 `last_synced_at`。
  - 入口：允许 `mode=continuous`；新增 `POST /compile/sources/:source_id/sync`；容器注册每分钟一轮的 `compile-continuous-sync` 调度任务。
- [x] **Task2 实例合并 / 拆分**
  - 服务：`MergeEntities`（同类型校验、关系重连、重复关系证据合并、属性 / 证据 / 质量提示 / 别名合并、目标回到待审）、`SplitEntity`（建新实体、可选迁移关系、重名冲突校验）。
  - 仓储事务：`MergeEntityWorkspace`、`SplitEntityWorkspace`。
  - 路由：`POST /compile/assets/:id/merge`、`POST /compile/assets/:id/split`（Contributor+ / ingest）。
  - 审计：`compile.entity_merged`、`compile.entity_split`、`compile.source_synced`。
- [x] **Task3 Build 合并别名持久化**
  - Reduce 阶段加载资产全部工作区实体并建别名索引，候选实体精确稳定键未命中时按已有别名归并到目标实体。
- [x] **Task4 前端**
  - 来源表单新增「一次性 / 持续导入（自动增量）」；来源条目展示模式、上次同步时间与「同步」按钮。
  - 实例审阅：对象实例支持勾选两条同类型实体合并（首条为目标）、单条实体拆分。
- [x] **Task5 Wiki 输入评估**
  - 产出 [knowledge-compilation-wiki-input-assessment.md](../../design/knowledge-compilation-wiki-input-assessment.md)：结论为 P1 不实现、维持跳转入口，归入 P2；给出三种方案对比与 P2 建议设计。
- [x] **Task6 测试与端到端验证**

## 关键文件

- 后端：`internal/application/service/compile/{sync,merge}.go`、`internal/application/repository/{compile_source,compile_run,compile_entity}.go`、`internal/application/service/compile/build.go`、`internal/handler/compile.go`、`internal/router/routes_compile.go`、`internal/container/container.go`
- 测试：`internal/application/service/compile/p1b_test.go`
- 前端：`frontend/src/views/compile/CompileSpaceView.vue`、`components/InstanceReviewTable.vue`、`frontend/src/api/compile/*`

## 验证记录

### 单元测试

- `go test ./internal/application/service/compile/...`：通过（新增水位 diff、合并重连 / 去重、拆分迁移 / 重名冲突用例）。
- `go test ./internal/handler/ ./internal/router/`：通过。
- 前端：`npm run type-check` 无 compile 相关报错（仅既有 workbench 报错）。

### Lite 端到端验证（Docker + SQLite）

1. **实体合并**：将「产品B」合并进「产品A」→ 实体 10 → 9，关系 9 → 8；`product_line_contains_product` 重复关系证据合并并删除重复项（`moved=1, merged=1`）；`产品B → 旗舰套餐` 重连为 `产品A → 旗舰套餐`；目标别名包含 `产品B`，状态回到 `pending`、备注「合并自 产品B」。
2. **实体拆分**：从「产品A」拆分「产品A-新系列」并迁移 `产品A → 基础版` → 实体 9 → 10，新实体 `pending`、备注「拆分自 产品A」，关系源端与稳定键正确重算。
3. **持续导入首次同步**：新建成 `mode=continuous` 来源 → `POST /sources/:id/sync` 返回 `added=1 changed=1`，创建 Build（`progress.total=1`）；在途期间再次同步返回 `already_running=true` 复用同一任务。
4. **水位与幂等**：首次增量构建成功（`done=1 failed=0`）后来源 `last_synced_at` 更新；二次同步返回 `changed=0 / no changed documents`。
5. **合并别名持久化**：增量重建再次抽取到「产品B」，未重建被合并实体，仍归并到目标「产品A」（别名保留 `产品B`）。
6. **源文档更新**：更新文档 `updated_at` 后同步返回 `updated=1 changed=1`，Build 处理文档数 `total=1`，成功后再次同步 `changed=0`。
7. **后台自动扫描**：再次更新文档后不调用同步接口，约 1 分钟内调度任务自动触发同步并推进 `last_synced_at`。

### 验证中发现并修复的问题

- 拆分创建新实体时 `conflicts` 为 nil 导致 SQLite `NOT NULL constraint failed: compile_entities.conflicts`：创建时显式写入 `[]`。

### 尚未覆盖

- 标准模式（PostgreSQL + Redis）未重新构建镜像做全链路回归（P1-B 无新增迁移）。
- 后台自动扫描对私有空间 / 私有知识库来源保持跳过，需由有权限的用户手动触发同步。
- 前端未做浏览器点击级验证（仅类型检查与 API 级验证）。
