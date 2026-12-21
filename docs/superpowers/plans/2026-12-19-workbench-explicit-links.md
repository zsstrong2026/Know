# 墨匣显式双链增强（一期）Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 为墨匣普通文档正文增加 `[[` 显式双链（可跳转、可反查、目标改名自动跟随、支持标题锚点），并与现有「自动提及」并存分栏展示。

**Architecture:** 链接关系仍是**派生数据**：权威内容在 Y.Doc，客户端保存时随内容上报结构化 `links` 与本文档 `headings`；服务端只做归属/存在性校验与落库，失败只记日志绝不阻塞保存。落库复用 `workbench_item_links`（加 `link_kind` 等列），标题锚点的实时解析依赖 `workbench_items.heading_index` 派生列。编辑器复用 vendored BlockSuite 的 `reference` inline 节点承载链接；展示文案不落库，按 ID 实时解析。

**Tech Stack:** Go、GORM、PostgreSQL/SQLite 双迁移、Vue 3 + TypeScript、BlockSuite（vendored）、`tsx --test` 单测。

**Spec:** [2026-12-19-workbench-explicit-links-design.md](../specs/2026-12-19-workbench-explicit-links-design.md)

---

## Global Constraints

- **迁移双份、空号先确认**：Postgres `migrations/versioned/000209_*`、SQLite `migrations/sqlite/000107_*`。写前执行 `ls migrations/versioned | tail` 与 `ls migrations/sqlite | tail` 确认 208/106 是当前最大号，若被占用则顺延。
- **source 范围**：一期只在 `page` 形态文档正文创建显式链接；可链接目标为 `page` / `canvas` / `database` / `meeting` 四类条目，且必须属于当前 `tenant_id + owner_id`。
- **owner 只从 ctx 取**：所有查询/写入带 `tenant_id` + `owner_id`，路径、query、请求体不得接受 owner。
- **派生数据不阻塞保存**：链接校验失败、重算失败、heading_index 写入失败都只记 warn 日志；`SaveContent` 仍返回成功。
- **nil 与 `[]` 语义**：保存请求 `links == nil` 不改显式链接，`links == []` 清空；`headings == nil` 不改 `heading_index`，`headings == []` 覆盖为空。
- **提及口径不动**：`ListItemIDsMentioning` 的匹配规则（单字不参与、排除自提及、同名条目不参与、上限 50）保持；只新增「剔除已被显式链接覆盖的目标」。
- **不做**：别名 / 嵌入 / 悬停预览 / 出链视图 / 段落块锚点 / 画布与数据库内建链 / Markdown 导入解析 `[[` / 自动提及算法升级。
- **门禁**：新增 `WEKNORA_WORKBENCH_LINKS_ENABLED`（默认开启，跟随总开关），关闭时前后端同步降级、数据保留。
- **测试环境**：后端单元测试可在宿主机跑 `go test ./internal/...`；完整后端二进制构建受 Windows 链接限制，端到端验证走 Docker（见项目记忆「宿主机无法编译完整后端」）。前端单测 `cd frontend && npm test`，类型检查 `npm run type-check`，i18n 审计 `npm run check-i18n`。

---

## File Structure

**新建**

- `migrations/versioned/000209_workbench_explicit_links.up.sql` / `.down.sql`
- `migrations/sqlite/000107_workbench_explicit_links.up.sql` / `.down.sql`
- `internal/application/repository/workbench_link_resolve.go`（目标校验批量查询 + 反链新列查询若拆文件）
- `internal/handler/workbench_link.go`（解析接口 handler）
- `internal/handler/workbench_link_test.go`
- `frontend/src/workbench/editor/links.ts`（reference 属性读写、links/headings 提取、resolve 缓存）
- `frontend/src/workbench/editor/links.test.ts`
- `frontend/src/workbench/editor/link-picker.ts`（`[[` 触发与 `#` 标题候选的编辑器侧状态/命令）
- `frontend/src/workbench/editor/link-picker.test.ts`
- `frontend/src/views/workbench/components/ItemLinkPicker.vue`（条目/标题候选弹层）
- `frontend/src/views/workbench/components/ItemLinkPicker.test.ts`（纯逻辑部分）
- `frontend/src/workbench/drag-link.ts`（拖拽条目到正文的数据约定/辅助）

**修改**

- `internal/types/workbench_link.go` — 新常量、`WorkbenchExplicitLink`、`WorkbenchHeadingRef`、`WorkbenchBacklink` 扩展、`WorkbenchLinkTarget` 扩展
- `internal/types/workbench.go` — `SaveWorkbenchContentRequest` 加 `Links`/`Headings`；`WorkbenchItem` 加 `HeadingIndex`；`WorkbenchItemLink` 加新列；`WorkbenchFeatureToggles` 加 `Links`
- `internal/types/interfaces/workbench.go` — 仓储接口：`ReplaceItemLinks` 扩展或新增方法、`ListBacklinks` 返回值扩展、`GetItemHeadingIndex`/`UpdateHeadingIndex`、`ListActiveItemIDs`（校验目标存在）
- `internal/application/repository/workbench_link.go` — `ReplaceItemLinks` 支持两类行、`ListBacklinks` SELECT 新列
- `internal/application/service/workbench/content.go` — `SaveContent` 传 `req` 给 `syncItemLinks`、处理 `headings`
- `internal/application/service/workbench/links.go` — 显式链接校验/截断/去重 + 提及去重 + `ResolveLinks`
- `internal/application/repository/workbench_item.go` — `UpdateItemContent` 或新增方法写 `heading_index`
- `internal/config/config.go` — `WorkbenchConfig.LinksEnabled` + env 映射
- `internal/router/routes_workbench.go` — `WorkbenchFeatureFlags.Links`、`/links/resolve` 路由
- `internal/router/router.go`、`internal/container/container.go` — 传参、toggles 下发、handler 注入
- `internal/handler/workbench_tag.go` — `GetBacklinks` 响应继续用 `backlinks` 数组（字段由类型自动带出）
- `internal/types/workbench_table_test.go` / 迁移测试 — 若表结构断言需更新
- `frontend/src/types/workbench.ts` — `WorkbenchBacklink`、`WorkbenchFeatureToggles.links`、`WorkbenchExplicitLink` 等类型
- `frontend/src/api/workbench.ts` — `saveWorkbenchContent` payload、`resolveWorkbenchLinks`、backlinks 类型
- `frontend/src/workbench/save-queue.ts` — `SavePayload`/`SaveFunction` 加可选 `links`/`headings`
- `frontend/src/workbench/editor/use-editor-session.ts` — `read()` 上报 links/headings
- `frontend/src/workbench/editor/projection.ts` — reference 节点投影 `[[...]]`
- `frontend/src/workbench/editor/blocksuite.ts` — 挂载 reference 配置（点击跳转、标题解析、拖拽 drop、`[[` 触发）
- `frontend/third_party 无关`：`third_party/blocksuite/affine/inlines/reference/src/inline-spec.ts` — schema 追加可选字段
- `frontend/src/views/workbench/components/BacklinksDialog.vue` — 分「链接」「提及」两组
- `frontend/src/views/workbench/WorkbenchItemView.vue` / `JournalsView.vue` — 传 `:links-enabled`（或直接用 store.features.links）
- `frontend/src/i18n/locales/*/local.ts` — 新增文案（zh-CN / en-US 完整，其余 fallback 英文，遵循仓库 i18n 策略）
- `.env.example` — 增加 `WEKNORA_WORKBENCH_LINKS_ENABLED`

---

## Task 1: 数据库迁移（PostgreSQL + SQLite）

**Files:**
- Create: `migrations/versioned/000209_workbench_explicit_links.up.sql`、`.down.sql`
- Create: `migrations/sqlite/000107_workbench_explicit_links.up.sql`、`.down.sql`

- [ ] **Step 1: 确认空号**

```bash
ls migrations/versioned | tail
ls migrations/sqlite | tail
```

预期最后为 `000208_*` 与 `000106_*`；若不是，按实际最大号顺延并同步修改本计划中的文件名。

- [ ] **Step 2: 写 PostgreSQL 迁移**

`000209_workbench_explicit_links.up.sql`：

```sql
ALTER TABLE workbench_item_links
  ADD COLUMN IF NOT EXISTS link_kind varchar(16) NOT NULL DEFAULT 'mention',
  ADD COLUMN IF NOT EXISTS anchor_type varchar(16),
  ADD COLUMN IF NOT EXISTS anchor_id varchar(64),
  ADD COLUMN IF NOT EXISTS context_snippet varchar(512);

ALTER TABLE workbench_items
  ADD COLUMN IF NOT EXISTS heading_index text;
```

`.down.sql`：

```sql
ALTER TABLE workbench_items DROP COLUMN IF EXISTS heading_index;
ALTER TABLE workbench_item_links
  DROP COLUMN IF EXISTS context_snippet,
  DROP COLUMN IF EXISTS anchor_id,
  DROP COLUMN IF EXISTS anchor_type,
  DROP COLUMN IF EXISTS link_kind;
```

- [ ] **Step 3: 写 SQLite 迁移（语法兼容）**

`000107_workbench_explicit_links.up.sql` 使用与上面相同的 `ALTER TABLE ... ADD COLUMN`（SQLite 不支持单条语句多列时按列拆成多条；`ADD COLUMN IF NOT EXISTS` 在 SQLite 旧版本不支持，去掉 `IF NOT EXISTS`）：

```sql
ALTER TABLE workbench_item_links ADD COLUMN link_kind VARCHAR(16) NOT NULL DEFAULT 'mention';
ALTER TABLE workbench_item_links ADD COLUMN anchor_type VARCHAR(16);
ALTER TABLE workbench_item_links ADD COLUMN anchor_id VARCHAR(64);
ALTER TABLE workbench_item_links ADD COLUMN context_snippet VARCHAR(512);
ALTER TABLE workbench_items ADD COLUMN heading_index TEXT;
```

`.down.sql` 对应 `ALTER TABLE ... DROP COLUMN`（若目标 SQLite 版本支持；沿用仓库现有 down 迁移对 DROP COLUMN 的写法）。

- [ ] **Step 4: 校验迁移测试仍通过**

Run: `go test ./internal/database/...`
Expected: PASS（若 `migration_sqlite_versioned_schema_test.go` 的表清单/版本断言需更新，按实际补上）。

- [ ] **Step 5: 提交**

```bash
git add migrations/versioned/000209_* migrations/sqlite/000107_*
git commit -m "feat(workbench): add explicit link columns and heading index migration"
```

---

## Task 2: 类型、常量与契约

**Files:**
- Modify: `internal/types/workbench_link.go`
- Modify: `internal/types/workbench.go`
- Test: `internal/types/workbench_link_test.go`（新建）

**Interfaces:**
- Produces:
  - `const WorkbenchLinkKindExplicit = "explicit"`、`WorkbenchLinkKindMention = "mention"`
  - `const WorkbenchAnchorItem = "item"`、`WorkbenchAnchorHeading = "heading"`
  - `const WorkbenchExplicitLinksMax = 200`、`WorkbenchLinkContextMaxRunes = 120`、`WorkbenchHeadingIndexMax = 500`、`WorkbenchLinkResolveMax = 100`、`WorkbenchHeadingTitleMaxRunes = 200`
  - `type WorkbenchExplicitLink struct { SourceBlockID, TargetItemID, AnchorType, AnchorID, Context string }`
  - `type WorkbenchHeadingRef struct { ID, Text string }`
  - `WorkbenchBacklink` 追加 `LinkKind, SourceBlockID, AnchorType, AnchorID, ContextSnippet`（均带 `omitempty`）
  - `SaveWorkbenchContentRequest` 追加 `Links []WorkbenchExplicitLink`、`Headings []WorkbenchHeadingRef`（注意 nil 语义，不能用 `omitempty` 掩盖判断）
  - `WorkbenchItem` 追加 `HeadingIndex *string \`json:"-"\``；`WorkbenchItemLink` 追加 `LinkKind, AnchorType, AnchorID, ContextSnippet` 与 `SourceBlockID` 调整为可空读写

- [ ] **Step 1: 写类型测试**

在 `internal/types/workbench_link_test.go` 覆盖：
- 常量值固定（`explicit` / `mention` / `item` / `heading`）；
- `WorkbenchExplicitLink` 校验辅助函数（如 `Valid()`：`TargetItemID != ""`、`AnchorType` 白名单、`heading` 时 `AnchorID != ""`）对合法/非法输入返回预期；
- `TruncateWorkbenchLinkContext(s)` 按 rune 截断到 120（中文不截半字符）。

- [ ] **Step 2: 实现类型与辅助函数**

```go
const (
	WorkbenchLinkKindExplicit = "explicit"
	WorkbenchLinkKindMention  = "mention"

	WorkbenchAnchorItem    = "item"
	WorkbenchAnchorHeading = "heading"

	WorkbenchExplicitLinksMax      = 200
	WorkbenchLinkContextMaxRunes   = 120
	WorkbenchHeadingIndexMax       = 500
	WorkbenchHeadingTitleMaxRunes  = 200
	WorkbenchLinkResolveMax        = 100
)

type WorkbenchExplicitLink struct {
	SourceBlockID string `json:"source_block_id"`
	TargetItemID  string `json:"target_item_id"`
	AnchorType    string `json:"anchor_type"`
	AnchorID      string `json:"anchor_id,omitempty"`
	Context       string `json:"context,omitempty"`
}

type WorkbenchHeadingRef struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}
```

`SaveWorkbenchContentRequest` 追加：

```go
	// nil 表示本次不修改显式链接（兼容旧客户端）；空数组表示清空。
	Links    []WorkbenchExplicitLink `json:"links"`
	// nil 表示本次不修改标题索引；空数组表示覆盖为空。
	Headings []WorkbenchHeadingRef `json:"headings"`
```

`WorkbenchBacklink` 追加字段（保留旧字段）：

```go
	LinkKind       string `json:"link_kind,omitempty"`
	SourceBlockID  string `json:"source_block_id,omitempty"`
	AnchorType     string `json:"anchor_type,omitempty"`
	AnchorID       string `json:"anchor_id,omitempty"`
	ContextSnippet string `json:"context_snippet,omitempty"`
```

- [ ] **Step 3: 跑测试**

Run: `go test ./internal/types/...`
Expected: PASS

- [ ] **Step 4: 提交**

```bash
git add internal/types/workbench_link.go internal/types/workbench.go internal/types/workbench_link_test.go
git commit -m "feat(workbench): add explicit link types and contract fields"
```

---

## Task 3: 仓储层改造

**Files:**
- Modify: `internal/application/repository/workbench_link.go`
- Modify: `internal/application/repository/workbench_item.go`
- Modify: `internal/types/interfaces/workbench.go`
- Create: `internal/application/repository/workbench_link_resolve.go`（可选拆分）
- Test: `internal/application/repository/workbench_link_sqlite_test.go`（扩写）、`internal/application/repository/workbench_item_sqlite_test.go`（若有）

**Interfaces:**
- Produces（接口层）:
  - `ReplaceItemLinks(ctx, tenantID, ownerID, sourceItemID string, targets []types.WorkbenchLinkTarget) error` — 扩展 `WorkbenchLinkTarget`：新增 `LinkKind, AnchorType, AnchorID, ContextSnippet`；`SourceBlockID` 填来源块；实现为一次事务内删除并插入显式 + 提及两类行（只删 `target_type='item'` 的行）
  - `ListBacklinks(ctx, tenantID, ownerID, targetItemID string, limitPerKind int) ([]*types.WorkbenchBacklink, error)` — 返回两类、按显式优先 + 引用方 `updated_at DESC` 排序，每类最多 `limitPerKind`
  - `ListMentionableItemIDs(ctx, tenantID, ownerID, sourceItemID, text string, limit int) ([]string, error)` — 复用现有实现（保留原名 `ListItemIDsMentioning` 不强制改名）
  - `ListActiveItemIDs(ctx, tenantID, ownerID string, ids []string) ([]string, error)` — 批量校验目标存在且 `deleted_at IS NULL`、属于当前 owner
  - `UpdateItemHeadingIndex(ctx, tenantID, ownerID, itemID, headingIndexJSON string) error`（或并入 `UpdateItemContent`）
  - `ListItemHeadingIndexes(ctx, tenantID, ownerID string, ids []string) (map[string]string, error)` — resolve 接口取目标标题索引
  - `ListActiveItemSummaries(ctx, tenantID, ownerID string, ids []string) ([]*types.WorkbenchBacklink, error)` 或专用结构（resolve 返回 id/title/kind/exists）

- [ ] **Step 1: 写仓储测试（sqlite 内存库）**

在 `workbench_link_sqlite_test.go` 扩展：
- 写入 1 条显式（带 `source_block_id`、`anchor_type='heading'`、`anchor_id`、`context_snippet`）+ 1 条 mention，调用 `ListBacklinks` 断言返回顺序（explicit 在前）、字段完整、mention 行新字段为空；
- 同一 source 重复调用 `ReplaceItemLinks` 两次，断言旧行被覆盖且只影响该 source；
- `ListActiveItemIDs` 对不存在/软删/跨 owner 的 ID 不返回；
- `UpdateItemHeadingIndex` + `ListItemHeadingIndexes` 往返一致（空值处理）。

- [ ] **Step 2: 实现仓储**

要点（在 `workbench_link.go` 内）：
- `ReplaceItemLinks` 插入行时按 `target.LinkKind` 落值，缺省填 `mention`；`source_block_id`、`anchor_type`、`anchor_id`、`context_snippet` 用 `nil` 表示 NULL（`map[string]any` 里值为 `nil` 或空串转 `nil`）；
- `ListBacklinks` 拆为两次查询或一次查询后应用层分组：显式组 `WHERE l.link_kind='explicit' AND target... AND i.deleted_at IS NULL ORDER BY i.updated_at DESC LIMIT ?`，提及组同理 `link_kind='mention'`；`SELECT` 带上 `l.link_kind, l.source_block_id, l.anchor_type, l.anchor_id, l.context_snippet`；
- 新增批量目标校验：`WHERE tenant_id=? AND owner_id=? AND deleted_at IS NULL AND id IN ?`；
- `heading_index` 写入：在 `UpdateItemContent` 事务内或单独方法；若同步保存，注意放在保存主事务之外由服务层调用（派生数据，失败只记日志）。

- [ ] **Step 3: 跑测试**

Run: `go test ./internal/application/repository/ -run 'Workbench.*Link|Heading' -v`
Expected: PASS

- [ ] **Step 4: 提交**

```bash
git add internal/application/repository/workbench_link.go internal/application/repository/workbench_link_resolve.go internal/application/repository/workbench_item.go internal/types/interfaces/workbench.go internal/application/repository/workbench_link_sqlite_test.go
git commit -m "feat(workbench): persist explicit links and heading index in repository"
```

---

## Task 4: 服务层保存链路

**Files:**
- Modify: `internal/application/service/workbench/content.go`
- Modify: `internal/application/service/workbench/links.go`
- Test: `internal/application/service/workbench/items_test.go`、新增 `internal/application/service/workbench/links_test.go`

**Interfaces:**
- Consumes：Task 2/3 的类型与仓储接口
- Produces：
  - `syncItemLinks(ctx, tenantID, ownerID, itemID string, req types.SaveWorkbenchContentRequest, linksEnabled bool)`
  - 纯函数便于单测：`validateExplicitLinks(raw []types.WorkbenchExplicitLink, active map[string]bool) []types.WorkbenchLinkTarget`、`mergeMentionTargets(explicit, mentioned []string) []types.WorkbenchLinkTarget`
  - `syncHeadingIndex(ctx, tenantID, ownerID, itemID string, headings []types.WorkbenchHeadingRef)`（`nil` 跳过、`[]` 覆盖空）

- [ ] **Step 1: 写服务层测试**

在 `links_test.go` 覆盖（用现有 stub repo）：
1. 显式链接合法 + 目标存在 → 写入 `link_kind=explicit`，`context` 被截断到 120 rune；
2. 目标不存在/跨 owner（active map 不含）→ 静默丢弃，不返回错误，其余合法链接仍写入；
3. `links == nil` → 不写显式链接（保留既有显式行）；`links == []` → 清空显式链接；
4. 同一 `(source_block_id, target_item_id, anchor_type, anchor_id)` 重复 → 合并一条；
5. 超过 200 条 → 截断为 200；
6. 显式链接目标 `T` 同时出现在提及匹配结果里 → 提及集合剔除 `T`；
7. `linksEnabled == false` → 跳过显式链接处理，提及照旧；
8. `syncItemLinks` 内部调用 repo 返回错误 → `SaveContent` 仍成功返回（派生失败不阻塞）；
9. `headings == []` → `UpdateItemHeadingIndex` 收到 `"[]"`；`headings == nil` → 不调用；超 500 条截断；单条文本超 200 rune 截断。

- [ ] **Step 2: 改 `SaveContent`**

在 [content.go](../../internal/application/service/workbench/content.go#L29-L96) 的保存成功分支后：

```go
	// 标题索引是派生数据：nil 不改、数组覆盖；失败只记日志
	if req.Headings != nil {
		s.syncHeadingIndex(ctx, tenantID, ownerID, itemID, req.Headings)
	}
	// 链接重算：显式链接由 req.Links 决定，提及沿用标题匹配；失败不阻塞保存
	s.syncItemLinks(ctx, tenantID, ownerID, itemID, req, s.linksEnabled())
```

`linksEnabled()` 由服务持有的配置/开关提供（与 Task 6 的门禁同源；服务构造注入 `linksEnabled bool` 即可）。

- [ ] **Step 3: 改 `syncItemLinks`**

```go
func (s *Service) syncItemLinks(
	ctx context.Context, tenantID uint64, ownerID, itemID string,
	req types.SaveWorkbenchContentRequest, linksEnabled bool,
) {
	targets := make([]types.WorkbenchLinkTarget, 0, types.WorkbenchExplicitLinksMax)
	explicitIDs := map[string]bool{}

	// 1) 显式链接：仅 links != nil 且门禁开启时重算
	if linksEnabled && req.Links != nil {
		ids := uniqueTargetIDs(req.Links, types.WorkbenchExplicitLinksMax)
		active, err := s.repo.ListActiveItemIDs(ctx, tenantID, ownerID, ids)
		if err != nil {
			logger.Warnf(...); // 派生失败：保留既有行，不清空
			return
		}
		activeSet := toSet(active)
		for _, t := range validateExplicitLinks(req.Links, activeSet) {
			targets = append(targets, t)
			explicitIDs[t.TargetID] = true
		}
	}

	// 2) 自动提及：仅在 links 非 nil 且门禁开启时重写显式；
	//    当 links 缺省（旧客户端）时仍需重算提及，但不能清掉既有显式行。
	//    实现约定：ReplaceItemLinks 总是覆盖 source 的 item 行 ——
	//    为满足「links == nil 不改显式链接」，仓储层新增
	//    ReplaceItemLinksPreservingExplicit（只删 mention 行）或由服务层先读出既有显式目标再合并。
	...
}
```

实现二选一并在代码注释写明：
- **推荐**：仓储新增 `ReplaceMentionLinks`（只删 `link_kind='mention'` 后写入新提及），再新增 `ReplaceExplicitLinks`（只删 `link_kind='explicit'` 后写入新显式）；两个方法同一事务或分别调用。这样 `links == nil` 时只调 `ReplaceMentionLinks`，显式行天然保留；
- 备选：`ReplaceItemLinks` 加 `preserveExplicit bool` 参数。

提及计算复用 `ListItemIDsMentioning`，再剔除 `explicitIDs`，上限 `WorkbenchItemMentionsLimit`。

- [ ] **Step 4: 跑测试**

Run: `go test ./internal/application/service/workbench/...`
Expected: PASS（现有 `TestWorkbenchSaveContent_*` 与新增 `TestSyncItemLinks_*`、`TestSyncHeadingIndex_*` 全绿）

- [ ] **Step 5: 提交**

```bash
git add internal/application/service/workbench/content.go internal/application/service/workbench/links.go internal/application/service/workbench/links_test.go internal/application/service/workbench/items_test.go
git commit -m "feat(workbench): sync explicit links and heading index on content save"
```

---

## Task 5: 服务层反链查询与链接解析

**Files:**
- Modify: `internal/application/service/workbench/links.go`
- Test: `internal/application/service/workbench/links_test.go`

**Interfaces:**
- Produces：
  - `ListBacklinks(ctx, itemID string) ([]*types.WorkbenchBacklink, error)`（签名不变，返回带新字段、显式优先排序的列表）
  - `ResolveLinks(ctx, req types.ResolveWorkbenchLinksRequest) (*types.ResolveWorkbenchLinksResult, error)`
  - 类型（放 `internal/types/workbench_link.go`）：

```go
type ResolveWorkbenchLinksRequest struct {
	ItemIDs []string `json:"item_ids"`
	Anchors []WorkbenchAnchorRef `json:"anchors"`
	// IncludeHeadingsFor 请求返回这些条目的全部标题列表（供 [[ 选中后 # 标题候选），上限 10 个
	IncludeHeadingsFor []string `json:"include_headings_for,omitempty"`
}
type WorkbenchAnchorRef struct {
	ItemID   string `json:"item_id"`
	AnchorID string `json:"anchor_id"`
}
type ResolvedWorkbenchLinkItem struct {
	ID       string                 `json:"id"`
	Title    string                 `json:"title"`
	Kind     string                 `json:"kind"`
	Exists   bool                   `json:"exists"`
	Headings []WorkbenchHeadingRef  `json:"headings,omitempty"`
}
type ResolvedWorkbenchAnchor struct {
	ItemID   string `json:"item_id"`
	AnchorID string `json:"anchor_id"`
	Exists   bool   `json:"exists"`
	Title    string `json:"title"`
}
type ResolveWorkbenchLinksResult struct {
	Items   []ResolvedWorkbenchLinkItem `json:"items"`
	Anchors []ResolvedWorkbenchAnchor   `json:"anchors"`
}
```

- [ ] **Step 1: 写测试**

- `ListBacklinks` 透传并排序（仓储返回两类行时，服务层保持显式在前）；校验条目归属（沿用 `GetItemMeta`）；
- `ResolveLinks`：
  - 去重、超 100 个 ID 截断或报参数错误（推荐：截断至前 100 个并继续，避免前端因缓存多发导致报错——在测试中固定该行为并写注释）；
  - 不存在的 ID 返回 `exists=false` 且不泄露标题（Title 空串或固定占位 `""`）；
  - 跨 owner 的 ID 返回 `exists=false`；
  - 锚点解析：读目标 `heading_index` JSON，找到 `anchor_id` → `exists=true` + 当前 `text`；索引为空/JSON 损坏/找不到 → `exists=false`（不报错）；
  - `anchors` 里的 `item_id` 自动并入 `items` 一起解析；
  - `include_headings_for`：去重并截断到前 10 个，自动并入 `items` 解析；目标存在时对应 `items[].headings` 返回 `heading_index` 全部标题，目标不存在/索引为空时返回空数组（`omitempty` 不输出）；请求未带该字段时所有 `items[].headings` 为空。

- [ ] **Step 2: 实现服务**

`ResolveLinks` 流程：收集 `item_ids` + `anchors[].item_id` 去重 → `ListActiveItemSummaries` 得存在条目 → 对存在条目 `ListItemHeadingIndexes` 批量取索引 → 解析 JSON（容错，损坏按空处理）→ 组装结果；对不存在的 item 逐项输出 `exists=false`。

- [ ] **Step 3: 跑测试**

Run: `go test ./internal/application/service/workbench/ -run 'ResolveLinks|Backlinks' -v`
Expected: PASS

- [ ] **Step 4: 提交**

```bash
git add internal/application/service/workbench/links.go internal/application/service/workbench/links_test.go internal/types/workbench_link.go
git commit -m "feat(workbench): add link resolve service and enrich backlinks query"
```

---

## Task 6: Handler、路由、配置与门禁

**Files:**
- Create: `internal/handler/workbench_link.go`、`internal/handler/workbench_link_test.go`
- Modify: `internal/config/config.go`、`internal/router/router.go`、`internal/router/routes_workbench.go`、`internal/container/container.go`、`.env.example`
- Test：`internal/config/workbench_flags_test.go`、`internal/router/routes_workbench_test.go`（扩写）

**Interfaces:**
- Produces：
  - `WorkbenchConfig.LinksEnabled bool \`yaml:"links_enabled" json:"links_enabled"\``，env `WEKNORA_WORKBENCH_LINKS_ENABLED`，默认 `true`（若现有开关默认解析规则是「未设置=关闭」，需在 config 默认值里显式设为开启，并写测试固定）；
  - `WorkbenchFeatureFlags.Links bool`
  - `WorkbenchFeatureToggles.Links bool \`json:"links"\``
  - 路由 `POST /api/v1/workbench/links/resolve`（`g.Viewer()`、仅在 `Links` 开启时注册）
  - Handler：`WorkbenchItemHandler.ResolveLinks`（或新 `WorkbenchLinkHandler`，挂在 `links/` 前缀下）

- [ ] **Step 1: 配置 + 门禁测试**

在 `workbench_flags_test.go` 加用例：
- 未设置 `WEKNORA_WORKBENCH_LINKS_ENABLED` → `LinksEnabled == true`；
- 设为 `0`/`false` → false；
- 总开关关闭时 `workbenchFlags().Links == false`。

在 `routes_workbench_test.go` 加用例：
- 总开关开启 + Links 未关：`POST /api/v1/workbench/links/resolve` 不被 404 挡住（用空 body 断言返回 400/200 而非 404）；
- `Links=false`：该路由不注册（404）；
- bootstrap 的 `features.links` 与开关一致。

- [ ] **Step 2: 配置与接线**

- `config.go`：`WorkbenchConfig` 加字段；env 绑定列表加 `{"WEKNORA_WORKBENCH_LINKS_ENABLED", &cfg.Workbench.LinksEnabled}`；在设置默认值处将 `LinksEnabled` 默认置 true（对齐现有默认策略，写注释说明「需求：默认开启，可显式关闭」）；
- `routes_workbench.go`：`WorkbenchFeatureFlags` 加 `Links bool`；在 `if flags.Enabled && flags.Links { ... }` 中注册 `group.POST("/links/resolve", g.Viewer(), linkHandler.Resolve)`；
- `router.go`：`workbenchFlags` 填充 `Links: cfg.Workbench.LinksEnabled`（需确认 config 默认值已生效后的实际布尔值）；
- `container.go`：构建 handler 并传入 `RegisterWorkbenchRoutes`；toggles 填充 `Links`（templates 等已有 toggles 构建处，[container.go](../../internal/container/container.go#L380-L386) 附近）；
- `handler/workbench_link.go`：绑定 JSON、校验失败走 `ValidationError`，调用 `service.ResolveLinks`，返回 `{"success":true,"data":result}`；
- `handler/workbench_tag.go` 的 `GetBacklinks` 无需改响应形状（数组字段自动带出）。

- [ ] **Step 3: 跑测试**

Run: `go test ./internal/handler/... ./internal/router/... ./internal/config/...`
Expected: PASS

- [ ] **Step 4: 提交**

```bash
git add internal/handler/workbench_link.go internal/handler/workbench_link_test.go internal/config/config.go internal/router/router.go internal/router/routes_workbench.go internal/container/container.go internal/config/workbench_flags_test.go internal/router/routes_workbench_test.go .env.example
git commit -m "feat(workbench): add links feature flag and resolve endpoint"
```

---

## Task 7: 前端 API、类型与 i18n

**Files:**
- Modify: `frontend/src/types/workbench.ts`、`frontend/src/api/workbench.ts`
- Modify: `frontend/src/i18n/locales/zh-CN/local.ts`、`frontend/src/i18n/locales/en-US/local.ts`（其余语言按仓库策略 fallback）

**Interfaces:**
- Produces：
  - `WorkbenchBacklink` 追加 `link_kind?`, `source_block_id?`, `anchor_type?`, `anchor_id?`, `context_snippet?`
  - `WorkbenchFeatureToggles.links: boolean`
  - 类型 `WorkbenchExplicitLink`、`WorkbenchHeadingRef`
  - `saveWorkbenchContent(id, payload)` payload 追加 `links?: WorkbenchExplicitLink[]`、`headings?: WorkbenchHeadingRef[]`
  - `resolveWorkbenchLinks(req): Promise<ResolveWorkbenchLinksResult>`

- [ ] **Step 1: 类型与 API**

```ts
export interface WorkbenchExplicitLink {
  source_block_id: string
  target_item_id: string
  anchor_type: 'item' | 'heading'
  anchor_id?: string
  context?: string
}
export interface WorkbenchHeadingRef { id: string; text: string }
export interface ResolvedWorkbenchLinkItem { id: string; title: string; kind: string; exists: boolean }
export interface ResolvedWorkbenchAnchor { item_id: string; anchor_id: string; exists: boolean; title: string }
export interface ResolveWorkbenchLinksResult {
  items: ResolvedWorkbenchLinkItem[]
  anchors: ResolvedWorkbenchAnchor[]
}
```

```ts
export function resolveWorkbenchLinks(payload: {
  item_ids: string[]
  anchors: Array<{ item_id: string; anchor_id: string }>
}): Promise<ResolveWorkbenchLinksResult> {
  return post<{ success: boolean; data: ResolveWorkbenchLinksResult }>(
    `${BASE}/links/resolve`, payload,
  ).then((r) => r.data)
}
```

`WorkbenchFeatureToggles` 加 `links: boolean`。

- [ ] **Step 2: i18n 文案**

`workbench.backlinks` 下新增（zh-CN）：

```ts
linksGroup: '链接',
mentionsGroup: '提及',
linksEmpty: '还没有条目链接它',
mentionsEmpty: '还没有条目提及它',
linkDeleted: '目标已删除',
anchorMissing: '原定位已不存在',
linkPicker: { placeholder: '搜索要链接的条目', empty: '没有找到可链接的条目', headingPlaceholder: '选择标题（可选）', headingEmpty: '该条目没有标题' }
```

en-US 对应英文；其他语言可先复用英文（仓库现有 i18n 深合并策略与审计测试要求：运行 `npm run check-i18n` 必须通过）。

- [ ] **Step 3: 跑检查**

Run: `cd frontend && npm run check-i18n`
Expected: PASS

- [ ] **Step 4: 提交**

```bash
git add frontend/src/types/workbench.ts frontend/src/api/workbench.ts frontend/src/i18n
git commit -m "feat(workbench): add explicit link frontend types, api and i18n"
```

---

## Task 8: 投影与保存上报

**Files:**
- Modify: `frontend/src/workbench/editor/projection.ts`（reference 投影 + 提取 links/headings）
- Create: `frontend/src/workbench/editor/links.ts`（提取、解析缓存、属性读写、标题锚点解析）
- Create: `frontend/src/workbench/editor/links.test.ts`
- Modify: `frontend/src/workbench/save-queue.ts`、`frontend/src/workbench/editor/use-editor-session.ts`
- Modify: `frontend/src/workbench/editor/projection.test.ts`

**Interfaces:**
- Produces：
  - `extractExplicitLinks(store: any, resolve?: LinkLabelResolver): WorkbenchExplicitLink[]`
  - `extractHeadings(store: any): WorkbenchHeadingRef[]`
  - `resolveReferenceLabel(attrs, resolveResult): { text, anchorMissing, deleted }` 纯函数（供节点渲染与测试）
  - `SavePayload` 加 `links?: WorkbenchExplicitLink[]`、`headings?: WorkbenchHeadingRef[]`；`SaveFunction` payload 同步加可选字段

- [ ] **Step 1: 写提取与解析纯函数测试**

在 `links.test.ts`：
- 构造含两类 reference 节点（整篇 / 标题）的 store 假对象：断言 `extractExplicitLinks` 输出正确 `source_block_id`（承载块 ID）、`target_item_id`、`anchor_type`、`anchor_id`、`context`（来源块文本截断，且不传 `context` 超长字符串原文）；
- 同一块内重复链接同一目标 → 只输出一条；不同块链接同一目标 → 输出两条；
- `extractHeadings`：只收集 heading 块（h1–h6）的 `{id, text}`，顺序与文档一致，`text` 去首尾空白；
- `resolveReferenceLabel` 覆盖：整篇存在 → 目标标题；标题存在 → `标题 › 小节`；标题不存在 → 整篇标题 + `anchorMissing=true`；目标 `exists=false` → `deleted=true` 使用 `wbAnchorLabel` 兜底标签；
- `projectMarkdown` 新增断言：reference 节点输出 `[[目标标题]]` / `[[目标标题#小节]]`；失效目标输出不带括号的标签文本。

- [ ] **Step 2: 实现 `links.ts` 与投影改动**

- `extractExplicitLinks` 遍历 store 块（父块 → 行内 text delta），读取 `delta.attributes.reference`；`pageId` 作为 `target_item_id`；`wbAnchorType/wbAnchorId/wbAnchorLabel` 自定义属性取锚点；`source_block_id` 取承载块 ID；`context` 取承载块纯文本（去换行、trim，截断由前端先按 120 rune 预截，服务端仍会再截）；
- `extractHeadings` 遍历 heading 块，按文档顺序取 `{id, text}`（上限 500 条，文本截断 200 rune）；
- reference 投影：正常输出 `[[标题]]` / `[[标题#小节]]`；标题解析不可用时用 `wbAnchorLabel` 拼接；目标标记删除时输出纯文本标签；
- `save-queue.ts`：`SavePayload` 与 `SaveFunction` 增加可选 `links`/`headings`；`SaveContent` 重试/force 路径保持透传；
- `use-editor-session.ts` 的 `read()`：

```ts
      read: () => ({
        ydoc: bytesToBase64(editor.value?.getSnapshot() ?? new Uint8Array()),
        textContent: projectMarkdown(editor.value?.store).markdown,
        // 仅 page 形态上报显式链接与标题索引；其它形态保持 undefined（不改库）
        ...(kindOf(item.value) === 'page' && mode.value === 'page'
          ? {
              links: extractExplicitLinks(editor.value?.store),
              headings: extractHeadings(editor.value?.store),
            }
          : {}),
        editorSchemaVersion: schemaVersion,
      }),
```

注意 `links` 恒为数组（允许空数组表示清空）；非 page 文档不传该字段（`undefined` 序列化后字段缺失 → 服务端视为 nil 不改）。

- [ ] **Step 3: 跑测试与类型检查**

Run: `cd frontend && npx tsx --test src/workbench/editor/links.test.ts src/workbench/editor/projection.test.ts && npm run type-check`
Expected: PASS

- [ ] **Step 4: 提交**

```bash
git add frontend/src/workbench/editor/links.ts frontend/src/workbench/editor/links.test.ts frontend/src/workbench/editor/projection.ts frontend/src/workbench/editor/projection.test.ts frontend/src/workbench/save-queue.ts frontend/src/workbench/editor/use-editor-session.ts
git commit -m "feat(workbench): project reference links and report links/headings on save"
```

---

## Task 9: 编辑器 reference 节点渲染、跳转与降级

**Files:**
- Modify: `third_party/blocksuite/affine/inlines/reference/src/inline-spec.ts`（schema 追加可选字段）
- Modify: `frontend/src/workbench/editor/blocksuite.ts`、`use-editor-session.ts`
- Test: `frontend/src/workbench/editor/links.test.ts`（纯函数部分）

- [ ] **Step 1: 扩展 vendored reference schema（只加可选字段）**

在 `inline-spec.ts` 的 reference object schema 追加：

```ts
wbAnchorType: z.enum(['item', 'heading']).optional(),
wbAnchorId: z.string().optional(),
wbAnchorLabel: z.string().optional(),
```

注：`ReferenceInfoSchema` 自身字段（如 `pageId`）保持不变；追加字段全部 optional，旧快照不受影响。若实测需要提升 `SupportedEditorSchemaVersion`，按「只增不减」规则处理并补兼容测试。

- [ ] **Step 2: 解析缓存与渲染配置**

在 `links.ts`（或 `blocksuite.ts` 注入的 config provider）实现：
- 打开 page 文档时，收集当前 store 内所有 reference 节点的目标 ID 与标题锚点 → 调 `resolveWorkbenchLinks` 批量解析（≤100/批），缓存 `Map<itemId, ResolvedWorkbenchItem>` 与 `Map<itemId+anchorId, ResolvedAnchor>`；
- 解析结果驱动 reference 节点显示文案（§4.3 口径）；解析失败/网络错误时降级为 `wbAnchorLabel`/占位文案，不影响编辑；
- 目标失效（`exists=false`）时给节点加失效样式（灰显、无下划线），点击不跳转并弹提示“目标已删除”；
- 正常点击：`router.push` 到目标条目详情路由；标题锚点跳转后尽量滚动定位到对应标题块（通过 Y.Doc 查找块 ID；找不到则只打开整篇）；
- 标题索引解析不到（`anchor.exists=false` 且目标存在）→ 显示 `目标标题` + 提示“原定位已不存在”，跳转整篇。

- [ ] **Step 3: Links 门禁降级**

- `use-editor-session.ts` / `blocksuite.ts` 读取 `workbenchStore.features.links`：
  - 关闭时 reference 节点渲染为普通文字（不挂链接样式/点击）；
  - 关闭时 `read()` 不产出显式链接变化（不传 `links`/`headings`），与后端忽略写入一致；
  - 入口（`[[`、拖拽）由 Task 10/11 同开关控制。

- [ ] **Step 4: 跑测试与类型检查**

Run: `cd frontend && npx tsx --test src/workbench/editor/links.test.ts && npm run type-check`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add third_party/blocksuite/affine/inlines/reference/src/inline-spec.ts frontend/src/workbench/editor/blocksuite.ts frontend/src/workbench/editor/use-editor-session.ts frontend/src/workbench/editor/links.ts frontend/src/workbench/editor/links.test.ts
git commit -m "feat(workbench): render explicit link references with resolve and fallback"
```

---

## Task 10: `[[` 选择器与 `#` 标题候选

**Files:**
- Create: `frontend/src/workbench/editor/link-picker.ts`（触发判定与插入命令，纯逻辑可测）
- Create: `frontend/src/workbench/editor/link-picker.test.ts`
- Create: `frontend/src/views/workbench/components/ItemLinkPicker.vue`
- Modify: `frontend/src/workbench/editor/blocksuite.ts`、`editor-popover.css`

**Interfaces:**
- Produces（纯函数）：
  - `matchLinkTrigger(beforeCursorText: string): { startOffset: number; query: string } | null` — 识别行内最近的未闭合 `[[`（不跨块、不匹配已闭合/转义的 `[[`）
  - `matchAnchorTrigger(beforeCursorText: string): string | null` — 选中条目后输入 `#` 的标题候选触发判定
  - 插入命令包装：`insertItemLink(store, blockId, target: { itemId, anchor?: { id, label } }, range)`（调用 BlockSuite inline 插入 API）

- [ ] **Step 1: 写触发与解析测试**

`link-picker.test.ts`：
- `matchLinkTrigger('前面文字 [[')` → `{ startOffset: 4, query: '' }`；
- `matchLinkTrigger('[[设备')` → query `'设备'`；
- `matchLinkTrigger('[[a]] 普通文字')` → `null`（已闭合）；
- 含换行不匹配；
- `matchAnchorTrigger('文件名#告警')` → `'告警'`（在已选条目状态下）。

- [ ] **Step 2: 实现选择器组件与编辑器接线**

`ItemLinkPicker.vue`：
- 接收 `visible`、`mode: 'item' | 'heading'`、`query`、`items`（调用方查询后传入或组件内调 `listWorkbenchItems({ q, limit: 20 })`）；
- 条目模式：列 `page` / `canvas` / `database` / `meeting`（接口返回即含四类，带类型图标、标题、更新时间），支持上下键/Enter/Esc；无结果时显示空态且不插入；
- 标题模式：接收 `headings: WorkbenchHeadingRef[]`。来源是 resolve 接口：请求带 `include_headings_for: [targetId]`，响应 `items[].headings` 返回该条目 `heading_index` 的全部标题（见 Spec §7.2 补充约定：`include_headings_for` 最多 10 个条目）；
- 选中条目 → 调插入命令插入整篇 reference 节点；若用户在节点后继续输入 `#`，弹标题候选，选中后把该节点升级为标题锚点（写 `wbAnchorType='heading'`、`wbAnchorId`、`wbAnchorLabel`）。

`blocksuite.ts` 接线：
- 在 page 模式的输入监听中检测 `[[` 与 `#` 触发，定位光标位置并显示弹层；
- 插入后光标移到节点之后；关闭弹层时保留原始文本（不自动清理，按 Obsidian 习惯用户可自行删除）；
- `features.links === false` 时不挂监听、不显示弹层。

- [ ] **Step 3: 跑测试**

Run: `cd frontend && npx tsx --test src/workbench/editor/link-picker.test.ts && npm run type-check`
Expected: PASS

- [ ] **Step 4: 提交**

```bash
git add frontend/src/workbench/editor/link-picker.ts frontend/src/workbench/editor/link-picker.test.ts frontend/src/views/workbench/components/ItemLinkPicker.vue frontend/src/workbench/editor/blocksuite.ts frontend/src/workbench/editor/editor-popover.css
git commit -m "feat(workbench): add [[ item link picker with heading anchors"
```

---

## Task 11: 拖拽条目到正文插入链接

**Files:**
- Create: `frontend/src/workbench/drag-link.ts`
- Modify: `frontend/src/workbench/editor/blocksuite.ts`、`frontend/src/views/workbench/components/WorkbenchNav.vue`（或条目列表/卡片拖拽源，按现有 drag 实现定位）
- Test: `frontend/src/workbench/drag-link.test.ts`（纯函数：dataTransfer 解析/白名单校验）

- [ ] **Step 1: 拖拽数据约定**

```ts
export const WB_ITEM_DRAG_MIME = 'application/x-wb-item'
// 载荷：{ id, title, kind }；仅四类 kind 放行
export function parseWorkbenchItemDrag(dataTransfer: DataTransfer | null):
  { id: string; title: string; kind: string } | null
```

`parseWorkbenchItemDrag` 校验 MIME、JSON 结构、kind 属于 `page|canvas|database|meeting`；非法返回 null。

- [ ] **Step 2: 拖拽源**

在条目列表项/卡片/侧栏条目（若已有可拖拽交互则复用现有 drag 实现）的 `dragstart` 写入 `WB_ITEM_DRAG_MIME` 载荷；不影响现有文件夹拖拽（不同 MIME）。

- [ ] **Step 3: 编辑器 drop**

`blocksuite.ts` 的 page 编辑器挂载区监听 `dragover`/`drop`：
- `features.links === false` 或非 page 形态 → 不处理，走默认行为；
- 命中 MIME 且载荷合法 → 阻止默认，按 drop 坐标映射到块/光标位置插入整篇 reference 节点（可复用 Task 10 的插入命令；落点不可确定时插入到当前选区/文末）；
- 标题锚点拖拽一期不做（整篇链接）。

- [ ] **Step 4: 跑测试**

Run: `cd frontend && npx tsx --test src/workbench/drag-link.test.ts && npm run type-check`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add frontend/src/workbench/drag-link.ts frontend/src/workbench/drag-link.test.ts frontend/src/workbench/editor/blocksuite.ts
git commit -m "feat(workbench): support dragging items into page editor as links"
```

---

## Task 12: 反向链接弹窗改造

**Files:**
- Modify: `frontend/src/views/workbench/components/BacklinksDialog.vue`
- Modify: `frontend/src/views/workbench/WorkbenchItemView.vue`、`frontend/src/views/workbench/JournalsView.vue`（如需传开关）
- Test：新增 `frontend/src/views/workbench/components/backlinks.ts`（分组纯函数）与测试 `backlinks.test.ts`

- [ ] **Step 1: 分组纯函数**

```ts
export function splitBacklinks(list: WorkbenchBacklink[]): {
  links: WorkbenchBacklink[]
  mentions: WorkbenchBacklink[]
}
```

按 `link_kind === 'explicit'` 分组，保持服务端顺序；缺省 `link_kind`（旧后端）归入提及组。

- [ ] **Step 2: 改 `BacklinksDialog.vue`**

- 标题保留「被引用」；提示文案更新为区分口径（链接由用户显式创建、提及为正文出现标题）；
- 两组标题：`链接 (n)` / `提及 (n)`；
- 链接组每条：来源条目标题 + 上下文摘要（`context_snippet`，两行截断 + title 属性看全文）+ 时间，点击路由到来源条目（带 `source_block_id` 时尽量定位来源块）；
- 提及组保持现有条目行样式；空态用 `linksEmpty` / `mentionsEmpty`；
- 两组都空时沿用现有 `backlinks.empty`；`features.links === false` 时只显示提及组（或两组都按后端返回展示——推荐：关闭时仍显示服务端返回的提及组，不展示链接组入口文案）。

- [ ] **Step 3: 跑测试与检查**

Run: `cd frontend && npx tsx --test src/views/workbench/components/backlinks.test.ts && npm run type-check && npm run check-i18n`
Expected: PASS

- [ ] **Step 4: 提交**

```bash
git add frontend/src/views/workbench/components/BacklinksDialog.vue frontend/src/views/workbench/components/backlinks.ts frontend/src/views/workbench/components/backlinks.test.ts frontend/src/views/workbench/WorkbenchItemView.vue frontend/src/views/workbench/JournalsView.vue
git commit -m "feat(workbench): split backlinks dialog into links and mentions groups"
```

---

## Task 13: 回归测试与验收

**Files:** 无新增（按需补测试）

- [ ] **Step 1: 后端全量相关测试**

Run:

```bash
go test ./internal/types/... ./internal/config/... ./internal/handler/... ./internal/router/... ./internal/application/repository/... ./internal/application/service/workbench/... ./internal/database/...
```

Expected: PASS

- [ ] **Step 2: 前端测试与构建检查**

Run:

```bash
cd frontend
npm test
npm run type-check
npm run check-i18n
```

Expected: PASS

- [ ] **Step 3: 端到端验证（Docker / 本地服务）**

按 Spec §12 的 13 条验收标准逐条手工验证，重点：
1. `[[` 只能选已有条目、`#` 选标题、允许自链接；
2. 保存后目标条目反链弹窗分「链接 / 提及」两组、上下文摘要与跳转正确；
3. 目标改名后链接文案跟随；目标删除后失效态、恢复后自动恢复；
4. 删除正文链接节点保存后反链消失；
5. 目标在保存前被删 → 保存成功、非法链接不落库、节点失效；
6. 显式链接与提及去重、自提及不出现；
7. 关闭 `WEKNORA_WORKBENCH_LINKS_ENABLED` 后入口隐藏、节点按普通文字渲染、重开后数据完好；
8. 归档 Markdown 保留 `[[...]]`，知识库按普通文本入库不报错。

- [ ] **Step 4: 更新文档/记忆（可选）**

若实施中发现与 Spec 的偏差（例如 resolve 增加 `include_headings_for` 参数），回写 [Spec](../specs/2026-12-19-workbench-explicit-links-design.md) §7.2 并在 `project_memory.md` 记录关键约束。

- [ ] **Step 5: 最终提交**

```bash
git add -A
git commit -m "test(workbench): verify explicit links end-to-end"
```
