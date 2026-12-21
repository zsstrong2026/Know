# 墨匣显式双链增强设计（一期）

日期：2026-12-19
状态：已确认（访谈收敛结论），实施待排期
范围：墨匣条目的显式双链（`[[` 链接）一期设计与边界；含现有自动提及的并存口径
关联：[links.go](../../internal/application/service/workbench/links.go)、[workbench_link.go](../../internal/types/workbench_link.go)、[workbench_link.go（仓储）](../../internal/application/repository/workbench_link.go)、[000136_workbench.up.sql](../../migrations/versioned/000136_workbench.up.sql)

---

## 1. 背景与现状

当前墨匣的「反向链接」是**自动提及**：

- 保存条目内容后，用正文的纯文本投影（`text_content`）去匹配当前用户其它条目的标题，标题出现在文本里即算引用；
- 结果覆盖写入 `workbench_item_links`（`target_type='item'`），反查得到「谁引用了我」；
- 限制：单字标题不参与匹配、排除自提及、同名条目不参与匹配、单源上限 50 条；
- 没有链接语法、不能点链接跳转、不能指定别名/标题/块锚点、改名会失效（旧文本不跟随）、正文里偶然提到标题也会被算作提及。

目标定位（本轮访谈前提）：墨匣是知识库的笔记创作入口——在墨匣编辑文档后可归档进知识库。因此显式双链的目的是**让墨匣内部的知识引用可声明、可跳转、可反查**，并与知识库侧的 Wiki 图谱各司其职。

---

## 2. 目标与非目标

### 2.1 一期目标

1. 在普通文档正文中通过 `[[` 创建到本用户墨匣条目的**显式链接**，支持可选标题锚点；
2. 链接节点可点击跳转目标条目，目标改名自动跟随；
3. 反向链接面板区分「链接」与「提及」两组，链接组带来源块上下文摘要；
4. 显式链接与自动提及并存，提及组去重并保持原有口径；
5. 链接校验失败不阻塞保存；目标被删可呈现失效态并在恢复后自动恢复；
6. 独立子门禁控制开关与降级。

### 2.2 一期不做（明确排除）

- 别名 / 自定义显示文字（`[[目标|别名]]`）；
- 嵌入（`![[...]]`）；
- 悬停预览卡片；
- 「出链」列表（本条引用了谁）——正文内链接可见、可点即可；
- 局部 / 全局图谱（待二期与画布、图谱一起做）；
- 块级锚点（段落块 `#^id`），一期只到「整篇条目 + 标题」；
- 画布卡片、数据库单元格、会议记录内创建链接（**来源仅 page 形态文档正文**）；
- 事项、模板、总结、洞察、知识库文档作为链接目标；
- Markdown 导入时把 `[[...]]` 解析还原为链接节点。

### 2.3 链接目标与来源范围

| 维度 | 一期范围 |
| --- | --- |
| 可链接目标 | `workbench_items` 中的 `page`、`canvas`、`database`、`meeting` 四类条目，且属于当前用户（同 `tenant_id` + `owner_id`） |
| 可创建链接的来源 | 仅 `page` 形态的普通文档正文（BlockSuite page 模式） |
| 允许自链接 | 是（反链的提及组已排除自提及，不会产生噪音） |
| 允许同一文档多次链接同一目标 | 是（不同来源块各记一行；同一来源块内重复指向同一目标合并为一行） |

---

## 3. 决策记录（访谈收敛结论）

| # | 决策点 | 结论 |
| --- | --- | --- |
| D1 | 一期目标层级 | 做显式双链（`[[` 语法 + 选择器 + 跳转 + 反链）；别名/嵌入/图谱放二期；顺带做提及去重与排除自提及（自提及现有实现已排除，保持） |
| D2 | 覆盖对象 | 目标为 page/canvas/database/meeting 四类墨匣条目；来源仅 page 正文 |
| D3 | 显式链接与自动提及关系 | 并存；反链面板 UI 分「链接」「提及」两组；有显式链接的目标不再在提及组重复出现 |
| D4 | 锚点粒度 | 整篇条目 + 可选标题（标题块锚点）；不做段落块级 |
| D5 | 创建入口 | `[[` 弹窗选择为主入口，侧栏/列表拖拽为辅；不做工具栏按钮 |
| D6 | 落库方案 | 扩展现有 `workbench_item_links` 表，加 `link_kind` 等列；不新建表，旧数据默认按提及保留 |
| D7 | 链接数据来源 | 客户端保存时随内容上报结构化链接清单，服务端校验落库；不解析 Markdown 投影反推 |
| D8 | 标题锚点稳定性 | 按目标标题块 ID 存储；展示时实时解析当前标题；标题块被删则降级为整篇条目并提示“原定位已不存在” |
| D9 | 目标改名/删除表现 | 按条目 ID 存，改名自动跟随；目标被删/进回收站时节点灰显失效、点击提示已删除，恢复后自动恢复可点 |
| D10 | 别名与悬停预览 | 一期都不做 |
| D11 | 保存时非法链接处理 | 保存成功，非法链接不写链接表，节点保留并显示失效态（链接是派生数据，绝不阻塞保存） |
| D12 | 反链面板形态 | 改造现有 `BacklinksDialog`，弹窗内分「链接」「提及」两组；链接组显示来源条目标题 + 上下文摘要 + 时间，点击跳转来源条目 |
| D13 | 归档/导出 Markdown 表现 | 保留 `[[目标标题]]` / `[[目标标题#小节标题]]` 原样，知识库侧当普通文本不解析 |
| D14 | 门禁 | 新增独立子开关，默认跟随工作台总开关开启，可单独关闭；关闭时入口隐藏、链接节点按普通文字渲染、数据保留 |

---

## 4. 概念与展示口径

### 4.1 显式链接（link_kind = `explicit`）

- 用户在 page 正文里通过 `[[` 选择条目（可选再选标题）插入的引用节点；
- 关系语义由用户意图决定；每条记录带来源块 ID、锚点类型、锚点 ID、上下文摘要；
- 反链查询时出现在「链接」组。

### 4.2 自动提及（link_kind = `mention`）

- 沿用现有标题匹配算法（`ListItemIDsMentioning`），匹配规则不动；
- 自提及排除、同名条目不参与、单字标题不参与、单源上限 50 条，全部保持；
- 写入前剔除「该来源已显式链接的目标 ID」，保证同一目标不重复出现在两组；
- 反链查询时出现在「提及」组。

### 4.3 显示文案（不落库，实时解析）

| 场景 | 展示 |
| --- | --- |
| 整篇链接，目标存在 | 目标条目**当前标题**（改名自动跟随） |
| 标题链接，目标与标题都存在 | `目标标题 › 当前标题文本` |
| 标题链接，标题块已不存在 | 降级显示为目标标题 + 「原定位已不存在」提示，跳转整篇条目 |
| 目标已删除/回收站 | 灰显占位（原标签 + 已删除态），点击提示“目标已删除”，不跳转 |
| 目标恢复 | 按实时解析结果自动恢复为正常链接（无需改库） |
| Links 子门禁关闭 | 按普通文字渲染，不带链接样式与跳转 |

---

## 5. 数据模型

### 5.1 扩展 `workbench_item_links`

现有表结构（000136 / sqlite 000042）：`id, tenant_id, owner_id, source_item_id, target_type, target_id, source_block_id, created_at`。
本期新增列（PostgreSQL `migrations/versioned` 与 SQLite `migrations/sqlite` 各追加一份迁移，版本号按当前最大版本顺序递增）：

| 列 | 类型 | 说明 |
| --- | --- | --- |
| `link_kind` | `varchar(16) NOT NULL DEFAULT 'mention'` | `explicit` / `mention`；DEFAULT 保证存量提及行自动归类，无需数据迁移 |
| `anchor_type` | `varchar(16) NULL` | 显式链接专用：`item`（整篇）/ `heading`（标题）；提及行为 NULL |
| `anchor_id` | `varchar(64) NULL` | `anchor_type='heading'` 时为**目标条目的标题块 ID**；其余 NULL |
| `context_snippet` | `varchar(512) NULL` | 显式链接的来源块上下文摘要，保存时由服务端按 rune 截断；提及行为 NULL |

约定：

- 复用既有 `source_block_id`：显式链接填**来源条目中承载链接节点的块 ID**；提及行为 NULL；
- **不新增 `display_text` 列**：一期不做别名，展示文案由目标实时解析（D10/D8）；
- 目标类型一期只用 `target_type='item'`，`doc` / `knowledge` 保持预留不启用；
- 不新增索引：反查仍走现有 `idx_wil_target (tenant_id, target_type, target_id)`，单条目返回有上限；
- 去重键（应用层保证）：`(tenant_id, owner_id, source_item_id, target_type, target_id, source_block_id, link_kind, anchor_id)` 相同视为重复，写入前合并。

### 5.2 `workbench_items` 新增标题索引列

服务端不解析 Y.Doc，但标题锚点的实时解析需要知道目标条目每个标题块的当前文本，因此新增派生列：

| 列 | 类型 | 说明 |
| --- | --- | --- |
| `heading_index` | `text NULL` | JSON 数组：`[{"id":"<标题块ID>","text":"<标题文本>"}]`；条目标题索引快照 |

- 来源：客户端保存内容时随请求上报本文档的标题列表（见 §6.1 `headings`）；
- 语义：**派生数据**，与 `text_content` 同类；保存缺省（旧客户端不传）时保留旧值，传了（含空数组）则覆盖；
- 上限：最多 500 个标题、单条标题截断 200 rune，整体 64KB 以内；
- 恢复历史版本、归档等不解析快照的动作不更新此列，解析不到时按 §4.3 降级（不报错）。

### 5.3 新增上限常量（`internal/types/workbench_link.go`）

| 常量 | 建议值 | 说明 |
| --- | --- | --- |
| `WorkbenchExplicitLinksMax` | 200 | 单篇保存最多记录的显式链接数（按正文出现顺序取前 N，超出丢弃且不影响保存） |
| `WorkbenchLinkContextMaxRunes` | 120 | 上下文摘要截断长度（rune） |
| `WorkbenchHeadingIndexMax` | 500 | 单条目标题索引最多条数 |
| `WorkbenchLinkResolveMax` | 100 | 解析接口单次最多解析的条目 ID 数 |

现有 `WorkbenchBacklinksMaxLimit = 50` 含义调整为**每个分组**的上限（链接组 50、提及组 50，反链接口最多返回 100 行）。

---

## 6. 保存链路

### 6.1 保存请求扩展（`SaveWorkbenchContentRequest`）

在 `PUT /api/v1/workbench/items/:id/content` 请求体新增两个可选字段：

```json
{
  "base_version": 12,
  "editor_schema_version": 1,
  "client_id": "c1",
  "ydoc": "<base64>",
  "text_content": "<纯文本投影>",
  "links": [
    {
      "source_block_id": "block-abc",
      "target_item_id": "item-xyz",
      "anchor_type": "heading",
      "anchor_id": "heading-block-1",
      "context": "详见设备管理规范的告警阈值章节……"
    }
  ],
  "headings": [
    { "id": "h-1", "text": "总则" },
    { "id": "h-2", "text": "告警阈值" }
  ]
}
```

语义：

- `links` 为 `nil`（字段缺省）→ **不改**该条目的显式链接；为空数组 `[]` → 清空该条目的显式链接。这样旧版前端/缓存页面保存时不会误删新客户端写入的链接；
- `headings` 为 `nil` → 不改 `heading_index`；为数组（含空数组）→ 覆盖；
- `anchor_type` 仅允许 `item` / `heading`；`anchor_type='heading'` 时 `anchor_id` 必填；
- 新增类型 `WorkbenchExplicitLink`、`WorkbenchHeadingRef` 放在 `internal/types/workbench_link.go`。

### 6.2 服务端校验与落库

保存主流程（[content.go](../../internal/application/service/workbench/content.go#L29-L96)）不变：校验 → 更新内容快照 → 重算链接（派生数据，失败只记日志，绝不阻塞保存）。

重算链接的新口径 `syncItemLinks(ctx, tenantID, ownerID, itemID, req)`：

1. **显式链接**（仅 `links != nil` 且 Links 门禁开启时处理）：
   - 逐条校验：`target_item_id` 非空；目标在当前 `tenant_id` + `owner_id` 下存在且 `deleted_at IS NULL`；`anchor_type` 合法；`heading` 时 `anchor_id` 非空；
   - 批量查目标归属（一次 `IN` 查询），非法项**静默丢弃**（只记 warn 日志，不返回错误）；
   - 同一 `(source_block_id, target_item_id, anchor_type, anchor_id)` 去重；超过 200 条截断；
   - `context_snippet` 服务端 trim 后按 120 rune 截断，空串存 NULL；
   - 客户端上报的 `context` 只作参考，来源块 ID 与目标 ID 以服务端校验结果为准。
2. **自动提及**：沿用 `ListItemIDsMentioning` 计算；再剔除「已被显式链接覆盖的目标 ID」；上限 50 条不变。
3. **覆盖式重写**：一个事务内删除 `source_item_id = ? AND tenant_id = ? AND owner_id = ? AND target_type = 'item'` 的旧行，再批量插入显式行与提及行（`ReplaceItemLinks` 扩展为接收两类目标，或拆为同事务两次写入；保持"只删自己、只删 item 类型"的边界）；
4. 本事务失败：记日志，不影响保存结果（与现状一致）。

### 6.3 编辑器节点与存储形态

- 复用项目内 vendored BlockSuite 的 `reference` inline 节点（[inline-spec.ts](../../third_party/blocksuite/affine/inlines/reference/src/inline-spec.ts)、[reference-node.ts](../../third_party/blocksuite/affine/inlines/reference/src/reference-node/reference-node.ts)），其 delta 属性以 `reference: { type: 'LinkedPage', ... }` 承载；
- 映射约定：
  - `pageId` = 目标墨匣条目 ID；
  - 新增可选属性 `wbAnchorType`（`item` / `heading`）、`wbAnchorId`（目标标题块 ID）、`wbAnchorLabel`（创建时的标题文本快照，仅用于失效/离线的展示兜底与 Markdown 投影）；
  - 目标标题以解析接口（§7.2）返回的当前标题为准，`wbAnchorLabel` 不参与正常展示；
- 参考节点本身不需要新增 schema 版本：仅在 vendored reference schema 上追加可选字段；若实现中改动了必要 schema，按 `SupportedEditorSchemaVersion`「只增不减」规则评估是否递增；
- 保存时客户端从当前 Y.Doc 收集：所有 reference 节点的 `source_block_id`（承载块 ID）、`target_item_id`、锚点信息、来源块文本（截断前）、以及本文档 `headings` 列表，随保存请求提交；
- Markdown 投影（`text_content` 与归档/导出用的 Markdown）中，reference 节点输出 `[[目标标题]]` 或 `[[目标标题#小节标题]]`；失效目标输出不带括号的普通文字标签（避免把坏链写进知识库）。

---

## 7. 读取与接口

### 7.1 反向链接接口（改造）

`GET /api/v1/workbench/items/:id/backlinks`

- 响应保持**数组**形态（向后兼容），每行新增字段：

```json
[
  {
    "id": "source-item-id",
    "title": "来源条目标题",
    "kind": "page",
    "updated_at": "2026-12-19T10:00:00Z",
    "link_kind": "explicit",
    "source_block_id": "block-abc",
    "anchor_type": "heading",
    "anchor_id": "heading-block-1",
    "context_snippet": "详见设备管理规范的告警阈值章节……"
  },
  {
    "id": "source-item-2",
    "title": "另一篇提到我的文档",
    "kind": "page",
    "updated_at": "2026-12-18T09:00:00Z",
    "link_kind": "mention"
  }
]
```

- 查询条件：`l.tenant_id/owner_id` 匹配、`l.target_type='item'`、`l.target_id = 目标`、`i.deleted_at IS NULL`（来源被删则消失，与现状一致）；
- 排序：`link_kind='explicit'` 在前，再按引用方 `updated_at DESC`；链接组与提及组各最多 50 条；
- 兼容：旧字段 `id/title/kind/updated_at` 不变；`anchor_type/anchor_id/source_block_id/context_snippet` 对提及行返回空/省略；
- 新增类型字段到 `types.WorkbenchBacklink`；仓储 `ListBacklinks` 同步 `SELECT` 新列（[workbench_link.go（仓储）](../../internal/application/repository/workbench_link.go#L93-L110)）。

### 7.2 链接目标解析接口（新增）

`POST /api/v1/workbench/links/resolve`

请求：

```json
{
  "item_ids": ["item-a", "item-b"],
  "anchors": [{ "item_id": "item-b", "anchor_id": "heading-block-1" }],
  "include_headings_for": ["item-b"]
}
```

响应：

```json
{
  "items": [
    { "id": "item-a", "title": "设备管理规范", "kind": "page", "exists": true },
    { "id": "item-b", "title": "设备管理规范", "kind": "page", "exists": true,
      "headings": [{ "id": "heading-block-1", "text": "告警阈值" }] }
  ],
  "anchors": [
    { "item_id": "item-b", "anchor_id": "heading-block-1", "exists": true, "title": "告警阈值" }
  ]
}
```

- 用途：编辑器渲染 reference 节点时批量解析目标当前标题、存在性与标题锚点当前文本；
- 约束：仅返回当前用户自己的条目；`item_ids` + `anchors[].item_id` 去重后最多 100 个 ID；`include_headings_for` 最多 10 个条目，命中时在对应 `items[]` 上返回 `headings`（来自目标 `heading_index` 的全部标题，供 `[[` 选中条目后的 `#` 标题候选），目标不存在或索引为空时为空/省略；目标不存在或 `deleted_at` 非空 → `exists=false`；锚点当前文本取自目标条目的 `heading_index`，索引缺失或找不到该块 → `exists=false`；
- 放在 `DenyAPIKeyPrincipal` 的 `/workbench` 组内，与其它墨匣接口同一鉴权口径；Links 子门禁关闭时不注册（前端一并降级）。

### 7.3 `[[` 选择器的搜索

- 复用现有条目列表接口 `GET /api/v1/workbench/items?query=<关键字>&limit=20`，不新增专用搜索端点；
- 前端在选择器里过滤/标注类型图标（page / canvas / database / meeting），按最近更新排序；不返回回收站条目；
- 选中条目后若用户继续输入 `#`，用 §7.2 的 resolve 响应（`items` 请求时可同时带上目标 ID 取 `heading_index`）拉取该条目的标题列表作为候选。

---

## 8. 前端交互

### 8.1 `[[` 创建链接（主入口）

1. 仅 page 形态文档正文（`current_mode='page'`）启用；
2. 在段落内连续输入 `[[` 触发候选弹窗：展示最近更新 / 关键字匹配的条目列表（带类型图标与更新时间），键盘上下选择、Enter 确认、Esc 关闭；
3. **只允许选择列表中的已有条目**：没有匹配项时不生成任何链接节点，保留输入的 `[[` 文本；
4. 选中条目后插入 reference 节点（整篇，`wbAnchorType='item'`）；
5. 选中条目后若继续输入 `#`（或弹窗内提供"选择标题"入口），弹出该条目的标题候选（来自 `heading_index`）；选中标题则把节点升级为 `wbAnchorType='heading'`、写入 `wbAnchorId` 与 `wbAnchorLabel`；不选标题则保持整篇链接；
6. 允许链接自己。

### 8.2 拖拽创建（辅助入口）

- 从左侧导航 / 文件夹树 / 条目列表拖动一条墨匣条目，drop 到 page 正文的落点位置，插入整篇链接节点；
- 仅响应上述四类条目的拖入；从回收站、模板、事项列表拖入不生效；
- edgeless 画布、数据库条目、会议记录内不响应拖入。

### 8.3 节点渲染与跳转

- 按 §4.3 口径渲染显示文案与失效态；
- 点击正常链接节点：路由跳转到目标条目详情（整篇）；标题锚点跳转目标条目后尽量定位到对应标题块，定位不到（索引缺失）则只打开整篇；
- 链接节点在保存后由解析接口结果刷新；目标改名不需要改动链接节点数据（存的是 ID），下次打开/解析即跟随新标题；
- Links 门禁关闭时：`[[` 与拖拽入口隐藏，reference 节点按 §4.3 渲染成普通文字（不跳转、无悬停样式）。

### 8.4 反向链接弹窗改造

`BacklinksDialog.vue` 从单列表改为两组展示（同一弹窗内）：

- **链接** 组：每条显示来源条目标题、上下文摘要（`context_snippet`，单行/两行截断，悬停看全文）、时间；点击跳转来源条目（带 `source_block_id` 时尽量定位来源块）；
- **提及** 组：保持现状的条目列表（标题 + 时间），点击跳转来源条目；该组已由服务端去重（不重复出现链接组的目标）；
- 空态：两组都为空时沿用现有空态文案；只有一组有数据时另一组显示轻量空提示；
- 两组标题旁可显示条数。

---

## 9. 门禁与降级

- 新增配置项：`WEKNORA_WORKBENCH_LINKS_ENABLED`（默认开启，跟随总开关 `WEKNORA_WORKBENCH_ENABLED`；总开关关闭时整组不注册）；
- `WorkbenchFeatureFlags`（[routes_workbench.go](../../internal/router/routes_workbench.go#L15-L24)）新增 `Links bool`；
- `WorkbenchFeatureToggles`（[workbench.go](../../internal/types/workbench.go#L662-L676)）新增 `Links bool \`json:"links"\``，随 `/workbench/bootstrap` 下发；
- 关闭时：
  - 前端隐藏 `[[` 提示与拖拽建链；reference 节点按普通文字渲染；
  - 服务端不处理显式链接写入（保存请求里的 `links` 忽略），新增的 `/links/resolve` 不注册；
  - 反向链接接口仍可用，`link_kind='explicit'` 的历史行保留但前端可只展示提及组（或按开关决定），数据不删；
  - 重新打开后入口与跳转恢复，数据完好。

---

## 10. 归档、导出与版本

- **归档到知识库**：Markdown 投影保留 `[[目标标题]]` / `[[目标标题#小节标题]]` 原样；知识库按普通文本处理，不解析、不建立知识图谱边；失效目标投影为普通文字标签；
- **导出包 / 导出 Markdown**：同归档口径（`export/*` 走同一投影函数）；
- **历史版本**：版本快照里的 Y.Doc 含 reference 节点；恢复历史版本后，链接表与 `heading_index` 不会立即重算，待恢复后的首次保存（客户端上报 `links`/`headings`）重新同步；在首次保存前，按 §4.3 的失效降级展示，不报错。

---

## 11. 兼容与迁移

- 数据库迁移：PostgreSQL（`migrations/versioned`）与 SQLite（`migrations/sqlite`）各新增一份增量迁移，只加列、不改旧列；down 迁移删除新增列与新增常量无关的数据；
- 存量数据：`link_kind` 默认 `'mention'`，原有提及行自动归类；`heading_index` 默认 NULL，旧条目无标题索引时标题锚点不可选，附件行为不受影响；
- API 兼容：保存请求新字段可选、缺省不改现有数据；反链接口响应为旧字段的超集；新解析接口为新增端点；
- 客户端兼容：旧版前端不传 `links`/`headings` 不破坏显式链接数据与标题索引（见 §6.1 nil 语义）。

---

## 12. 验收标准

1. page 文档正文输入 `[[` 弹出条目搜索，只能选择已有条目（四个 kind 都可选）；选中后插入链接节点；不能凭手输入不存在的条目标题建链。
2. 选完条目后继续输入 `#` 可选择该条目的标题锚点；允许链接当前文档自身。
3. 保存后，被链接条目的反链弹窗「链接」组出现来源条目标题、上下文摘要与时间；点击可跳到来源条目。
4. 目标条目改名后，链接节点的展示文案跟随新标题，反链显示随之更新；链接数据无需改写。
5. 目标条目删除（进回收站）后，链接节点灰显为失效占位，点击提示“目标已删除”；目标恢复后链接自动恢复可点。
6. 删除正文中的链接节点并保存后，对应链接记录从反链中消失；清除全部链接后链接组为空。
7. 自动提及与显式链接去重：同一来源同时提到并链接同一目标时，只在「链接」组出现一次；自提及不出现在提及组。
8. 保存时目标已被删除或不属于当前用户：本次保存成功，该非法链接不写入链接表，正文节点保留并显示失效态，其它合法链接正常写入。
9. 关闭 `WEKNORA_WORKBENCH_LINKS_ENABLED` 后：无 `[[`/拖拽入口，已有链接节点按普通文字渲染；重新打开后恢复；历史链接数据未丢失。
10. 归档/导出的 Markdown 中链接保留 `[[...]]` 原文，知识库侧按普通文本入库，不报错。
11. 迁移后旧的反链（提及）仍能查到，未被误判为显式链接。
12. 拖拽四类条目到 page 正文可插入整篇链接；画布/数据库/会议记录内无建链入口。
13. 恢复历史版本后不报错，链接在下次保存后与快照内容一致。

---

## 13. 风险与取舍

| 风险/取舍 | 说明与应对 |
| --- | --- |
| 服务端不解析 Y.Doc | 链接关系与标题索引都依赖客户端上报；篡改/异常客户端可能上报不一致数据。服务端校验目标归属与存在性，非法项丢弃；展示以服务端链接表为准，不信任客户端显示字段 |
| 新增 `heading_index` 派生列 | 与 `text_content` 同类，可能随版本恢复/旧客户端保存短暂过期；过期时统一降级为整篇条目提示，不阻塞编辑 |
| 链接节点改动 vendored BlockSuite schema | 仅追加可选属性，旧文档节点无新属性时按整篇链接兼容处理；若需改 schema 版本号则按「只增不减」规则递增并评估旧快照兼容 |
| 双写/覆盖式重写变慢 | 每次保存重算提及（现状已如此）并额外写入显式链接；单源上限（提及 50、显式 200）与一次批量校验查询控制开销；放在保存事务之外，失败只记日志 |
| 一期不做别名与预览 | 展示只能跟随目标当前标题，无法自定义文本；等二期统一补 |
| 出链/图谱缺口 | 一期只做反链；出链与图谱纳入二期（与画布、AI 关联一起设计） |
