# 知识编译 P3（收尾补齐）Implementation Plan

> 日期：2026-12-23
> 关联方案：[knowledge-compilation-plan.md](../../design/knowledge-compilation-plan.md)
> 前置阶段：[P2-C 实施计划](./2026-12-23-knowledge-compilation-p2-c.md)

**Goal:** 补齐 P0/P1/P2 审阅中遗留的产品化缺口：跨模块入口与编译资产引用、跳转入口、空间列表完善、多文件上传与 Schema 导入、实例证据与冲突对比、Skill 安装状态展示。

**Architecture:** 复用现有 compile REST 与发布快照查询能力，不新增数据库迁移；新增共享前端引用抽屉与证据抽屉；文件解析接口按扩展名区分文本与 Office/PDF（复用 `docparser` anydoc 本地解析）；Skill 状态复用 `TenantSkillService.ListCatalog` 的安装视图，通过窄接口注入编译服务。

---

## 任务清单

### P3-A 入口与跨模块引用

- [x] **Task A1 跳转入口**
  - 知识库详情标题栏新增「知识编译」快捷入口，跳转 `/platform/compile`。
  - Wiki 页面侧栏新增「去编译空间」入口，跳转 `/platform/compile`。
  - 编译空间标题栏新增「打开 Wiki」入口：按空间引用知识中的首个文档型知识库跳转 `/platform/knowledge-bases/:kbId?tab=wiki`。
- [x] **Task A2 发布资产列表与引用抽屉**
  - 后端新增 `GET /api/v1/compile/published-assets`（Viewer+ / retrieve），返回当前调用者可见的已发布资产及空间名。
  - 新增共享组件 `CompileReferenceDrawer.vue`：搜索、类型筛选、查看 Schema / 实例摘要、复制查询调用说明、跳转对应编译空间。
  - 接入 SOP 顶栏、会议左侧标题栏、工作台侧栏（「引用编译知识」入口）。

### P3-B 编译体验补齐

- [x] **Task B1 空间列表计数、筛选与编辑**
  - `CompileSpace` 增加瞬时字段 `source_count / asset_count`，`ListSpaces` 填充（共享空间按所属工作区统计）。
  - 前端空间列表卡片展示引用知识数与资产数，支持关键词 / 可见性筛选；新增编辑弹窗（名称、描述、可见性，复用 `PATCH /compile/spaces/:id`）。
- [x] **Task B2 多文件上传与服务端解析**
  - 新增 `POST /api/v1/compile/files/parse`：最多 5 个文件、单个 ≤ 20MB，支持 txt / md / json / yaml / yml / ttl / pdf / docx；文本类直接读取，docx / pdf 复用 `docparser` anydoc 本地解析；逐文件返回文本或错误。
  - `CompileComposer` 支持多文件选择与校验，JSON / YAML Schema 文件填入 Schema 输入框，其余作为补充材料追加到目标描述。
- [x] **Task B3 Schema 导入与 YAML 导出**
  - `SchemaEditor` 新增「导入 Schema 文件」（JSON / YAML，使用 js-yaml 解析并归一化后进入编辑态）。
  - 导出 YAML 按钮：调用现有 `GET /compile/assets/:id/export?format=yaml`。
- [x] **Task B4 实例证据查看与冲突对比**
  - 新增 `GET /api/v1/compile/assets/:id/instances/:kind/:instance_id/evidence`：校验实例归属与资产读取权限，返回来源文档 / 切片原文（真实切片与 Wiki 虚拟切片）及冲突候选。
  - 实例审阅表将「文档 / 切片」计数改为「查看证据」入口，新增证据抽屉：来源文档引用、切片原文与定位、冲突候选值对比（属性、采用值、候选值、证据数、置信度）。
- [x] **Task B5 Skill 安装状态**
  - 新增 `GET /api/v1/compile/skills/:skill_id/status`：通过容器注入的窄接口复用 `TenantSkillService.ListCatalog`，返回该 Skill 在各沙箱的安装状态 / 错误 / 版本。
  - `CompileSkillPanel` 展示已安装状态列表并支持刷新。

### P3-C 验证与可选深化

- [x] **Task C1 验证与文档**
  - 后端单测、前端 type-check、Lite E2E（新接口、文件解析、证据查询、空间计数、资产引用列表、Skill 状态）。
- [ ] **暂缓事项（已整理为独立后续计划：[P4 后续开发计划](./2026-12-23-knowledge-compilation-p4.md)）**
  - Wiki 全量向量索引（当前混合检索为有界候选嵌入重排 + 关键字回退）。
  - Neo4j 编译图谱检索加权（当前 GraphRAG 已可检索，沿用既有排序）。
  - Agent 引用率等消费效果指标采集/看板。
  - 标准模式（PostgreSQL + Redis）完整回归与浏览器级 UI 回归（继续在标准发布前统一补齐）。

---

## 关键文件

- 后端：`internal/types/compile.go`、`internal/types/interfaces/compile.go`、`internal/application/service/compile/p3.go`、`internal/application/service/compile/service.go`、`internal/handler/compile.go`、`internal/router/routes_compile.go`、`internal/container/{compile_skill.go,container.go}`
- 测试：`internal/application/service/compile/p3_test.go`
- 前端：`frontend/src/components/CompileReferenceDrawer.vue`、`frontend/src/views/compile/components/{CompileComposer,SchemaEditor,CompileInstanceEvidenceDrawer,CompileSkillPanel,InstanceReviewTable,AssetList}.vue`、`frontend/src/views/compile/{CompileSpaces,CompileSpaceView}.vue`、`frontend/src/views/{sop/SopLayoutView,meeting/MeetingLayoutView,workbench/components/WorkbenchNav,knowledge/KnowledgeBase,knowledge/wiki/WikiBrowser}.vue`、`frontend/src/api/compile/*`、`frontend/src/types/js-yaml.d.ts`

## 验证记录

### 单元测试

- `go test ./internal/application/service/compile/...`：通过（文件解析类型/大小/异常、实例证据真实切片与 Wiki 虚拟切片及冲突候选、越权切片过滤、Skill 状态排序与空目录、全局发布资产列表带空间名）。
- `go test ./internal/handler/ ./internal/router/ ./internal/types/...`：通过。
- 前端：`npm run type-check` 无 compile 相关报错（仅既有 workbench 报错）。

### Lite 端到端验证（Docker + SQLite）

1. **空间计数**：`GET /compile/spaces` 返回 `source_count / asset_count`（如 `P2C Wiki Input Space(sources=1, assets=1)`、`Lite E2E 空间(sources=3, assets=3)`）。
2. **全局发布资产引用**：`GET /compile/published-assets` 返回 3 个已发布资产并携带 `space_name`。
3. **多文件解析**：`POST /compile/files/parse` 上传 `p3_notes.md`、`p3_schema.json`、`p3_bad.exe`：分别返回 `kind=text`、`kind=schema`、`kind=text + error=unsupported file type: .exe`，单文件失败不影响其他文件。
4. **实例证据**：真实切片资产返回 `chunks=1, source=chunk, contentLen=129`；Wiki 来源资产返回 `chunks=2, source=wiki, slug=entity/product-a, version=2`。
5. **Skill 安装状态**：`GET /compile/skills/:id/status` 返回 `catalog_id` 与当前安装列表（本环境未安装返回 0 条）。

### 尚未覆盖

- DOCX / PDF 文件解析仅在单测中验证错误路径，未在 Lite E2E 上传真实 DOCX / PDF 样本（复用既有 anydoc 读取器）。
- 前端新增入口与抽屉仅通过类型检查，未做浏览器点击级回归。
- 暂缓事项见上（Wiki 全量向量索引、Neo4j 检索加权、Agent 引用率指标、标准模式回归）。
