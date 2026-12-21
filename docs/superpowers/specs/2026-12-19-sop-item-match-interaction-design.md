# SOP 新建事项弹窗与模板匹配接口：交互说明

日期：2026-12-19
状态：供评审与实现对照
依据：[2026-12-19-sop-template-boundary-and-matching-design.md](./2026-12-19-sop-template-boundary-and-matching-design.md)
交互原型：[sop-create-item-match-v1.html](../../sop-create-item-match-v1.html)

---

## 1. 范围

本文覆盖两块内容：

1. **新建事项弹窗**：在现有弹窗（标题、来源、提出人、优先级、类型、初步想法、流程模板、归属大项、附件 + 右侧 AI 梳理面板）上，模板下拉改为三态（跟随项目默认 / 不挂模板 / 指定模板），新增「推荐模板」区块、模板预选/不覆盖规则、「用此事项新建模板」入口与预填逻辑、「创建为手动事项」按钮语义。
2. **列表、看板与详情配套**：模板方式标签（跟随默认 / 手动事项 / 模板名）、模板方式筛选、手动事项不展示触发入口。
3. **模板匹配接口**：拆解接口的 `template_match` 字段扩展 + 独立匹配端点 `POST /api/v1/sop/ai/match-template`，以及三态判定、服务端校验、异常降级与模板能力摘要结构。

不在本文范围：模板新建弹窗字段改造（仅涉及被预填时的赋值）、模板设计器、运行引擎、事项状态机调整（不新增状态）。

---

## 2. 新建事项弹窗交互说明

### 2.1 新增区域与布局

沿用现有弹窗双栏布局（左表单 1fr + 右 AI 面板固定宽，底部操作栏横跨两栏），不新增字段、不调整既有字段顺序。

| 位置 | 新增内容 |
| --- | --- |
| 左栏「流程模板」字段 | 下拉改为三态选项：`跟随项目默认模板：{名称}`（默认选中）/ `不挂模板（仅记录，不执行）` / 分组「指定模板」下各已发布模板；标签右侧增加轻量文字按钮「✦ AI 匹配」；下拉框下方增加一行状态提示（跟随默认 / AI 预选 / 保留手动 / 手动事项） |
| 右栏 AI 梳理面板 | `phase=breakdown` 的拆解卡内，在「验收口径」之后新增「推荐模板」区块；未梳理时点「AI 匹配」的结果也以卡片形式渲染在 AI 面板消息流中 |
| 模板新建弹窗 | 支持接收预填参数（描述、AI 编排提示词），以叠加弹层形式打开在当前弹窗之上 |

### 2.2 状态与变量

前端维护以下关键状态（均只在当前新建事项弹窗生命周期内有效，弹窗重开即重置）：

| 状态 | 取值 | 说明 |
| --- | --- | --- |
| `templateTouched` | `false`（默认） / `true` | 用户是否**手动**操作过流程模板下拉：选择「跟随项目默认」、选择「不挂模板」、选择任一模板（含改选），均置 `true`；AI 自动预选不置 `true` |
| `templateMode` | `default`（默认） / `none` / `custom` | 与后端 `template_mode` 对应；`custom` 时 `template_id` 必填，`default` / `none` 时 `template_id` 为空 |
| `matchResult` | `null` / `SopTemplateMatch` | 最近一次匹配结果；新一次匹配返回后整体替换 |

派生：

- `templateOptions`：只列**已发布**模板（全局 + 本项目）；草稿、归档不出现。
- 初始值：项目已配置默认模板 → `templateMode=default`；项目未配置默认模板 → `templateMode=none`（提示未配置默认模板）。
- 项目未配置默认模板时，「跟随项目默认模板」选项禁用并提示「项目未配置默认模板」。
- 若匹配返回的 `template_id` 不在当前 `templateOptions` 中（返回后模板被归档/删除/发布状态变更），忽略该推荐并视为匹配不可用，后续见 §2.6。

### 2.3 主流程

```
弹窗打开
  │  templateTouched=false, matchResult=null
  │  templateMode=default（项目未配置默认模板时为 none）
  ├─(A) 用户手动选 跟随默认 / 不挂模板 / 指定模板 ──▶ templateTouched=true
  │
  ├─(B) 点击「开始梳理」/「跳过追问直接拆解」
  │        └─ AI 澄清 → 答复 → 拆解卡（phase=breakdown）
  │              └─ 卡片内渲染「推荐模板」区块（loading → 三态之一）
  │                    ├─ matched：未 touched 则自动改为 custom + 主选；已 touched 不覆盖
  │                    ├─ no_template：展示最接近模板差异 + 「用此事项新建模板」
  │                    └─ out_of_boundary：展示原因 + 替代建议（新建模板降级）
  │
  ├─(C) 未梳理时点「✦ AI 匹配」──▶ 按标题+想法预匹配（basis=draft）
  │        └─ 在 AI 面板渲染「推荐模板」卡片，带提示「可先梳理再匹配」
  │
  ├─ 用户在推荐区块点「采用」/「改用此模板」──▶ 切换 custom 并写入下拉，templateTouched=true
  ├─ 再次梳理/追问产生新结果 ──▶ 覆盖 matchResult，按 touched 决定是否改下拉
  ├─ 选择「不挂模板」──▶ 进入手动事项模式，主按钮变「创建为手动事项」
  └─ 点「用此事项新建模板」──▶ 叠加打开模板新建弹窗（预填）──▶ 返回继续填写事项
```

### 2.4 「推荐模板」区块规格（三态）

区块统一结构：标题行（「推荐模板」+ 结论标签 + 可选角标）→ 说明/推荐内容 → 操作区。结论标签沿用品牌色语义：

| 状态 | 标签样式 | 区块内容 | 操作 |
| --- | --- | --- | --- |
| `matched` 匹配 | 苔绿（成功语义） | 主选模板名称 + 推荐理由；若 `missing_inputs` 非空，展示「部分匹配」差异胶囊（如「缺少附件」）；下方 1～2 个备选（名称 + 一句理由） | 主选/备选每行右侧「采用」；当前为 `custom` 且模板等于该模板时显示「已选用」；用户已手动选过且与主选不同时，顶部提示保留（手动模板 / 跟随默认 / 不挂模板各对应文案，见 §2.5、§2.8） |
| `no_template` 缺模板 | 琥珀（提示语义） | 结论文案「暂无合适模板」+ 一句原因；若有 `closest`：展示最接近模板名称 + 差异列表（逐条）；无模板（库为空）时展示空库文案 | 主按钮「用此事项新建模板」；`closest` 行可点「改用此模板」（切换 `custom` 并写入下拉、置 `templateTouched=true`） |
| `out_of_boundary` 超出能力边界 | 红/琥珀警示语义 | 结论「超出流程模板能力边界」+ `out_of_boundary.reasons` 原因列表（每条：原因标签 + 具体说明）；`closest` 差异（若有） | 替代建议列表（创建为手动事项（不挂模板）/ 调整事项范围 / 拆成子事项分别挂模板）；底部弱化文字链「仍要用此事项新建模板（不建议）」（可选隐藏，见 §2.8） |

共用的加载与基础规则：

- 拆解卡刚出现、匹配未返回时：区块显示一行骨架/文案「正在匹配流程模板…」，不阻塞拆解卡其他内容阅读与勾选。
- 匹配失败（接口报错/超时）：区块显示「模板匹配暂不可用，可手动选择模板」+ 文字按钮「重新匹配」；不阻塞事项创建。
- 区块内任何操作都不自动提交表单、不自动创建事项。
- `missing_inputs` 只作为差异提示，不置灰「采用」按钮、不阻塞创建。

### 2.5 预选与不覆盖规则

| 场景 | 行为 |
| --- | --- |
| `matched` 且 `templateTouched=false`（初始「跟随项目默认」也算未手动选择） | 自动切换为 `custom` 并写入 `primary.template_id`；下拉框下方提示「已按 AI 推荐预选『{name}』，可随时手动改选」；不置 `templateTouched`；用户可随时改回 `default` 或 `none` |
| `matched` 且 `templateTouched=true` | 不改下拉；当前与 primary 不同时，区块顶部按当前值提示：其他模板 →「你已手动选择模板，AI 推荐不会覆盖」；`none` →「你已选择不挂模板，AI 推荐不会覆盖」；`default` →「你已选择跟随项目默认模板，AI 推荐不会覆盖」；用户可点该行「采用」切换为 `custom`（切换后仍 `templateTouched=true`） |
| 用户手动选择 `default` / `none` / 任一模板后再次匹配 | 视为手动决定，`templateTouched=true`，不自动预选；推荐区块仍展示，用户可点「采用」 |
| 再次梳理得到新的 `matched` 结果 | 一致按上面两行处理：未 touched 则更新预选为最新 primary；已 touched 不覆盖 |
| 结果从 `matched` 变为 `no_template`/`out_of_boundary` | 不清用户手动选择；若当前是上一次 AI 自动预选（`templateTouched=false` 且非用户改选），回退为 `default`（项目未配置默认模板时为 `none`）并同步提示；其余保持当前值 |
| 推荐 `template_id` 不在已发布选项中 | 忽略自动预选；区块降级为提示「推荐模板当前不可用，请手动选择」并给「重新匹配」 |
| 用户已选择 `none`（不挂模板） | 推荐区块保留，顶部提示「你已选择不挂模板，AI 推荐不会覆盖」；主选/备选仍可点「采用」切回 `custom`；仍可点「✦ AI 匹配」 |

### 2.6 「✦ AI 匹配」未梳理入口

- 位置：「流程模板」标签右侧文字按钮，标题为空时禁用；`streaming` 中禁用。
- 点击后以当前 `title` + `description` + `kind` 调用独立匹配接口（`basis=draft`），不启动 AI 梳理会话、不改写画像/会话。
- 结果卡片渲染在右侧 AI 面板消息流中（若为空态则替换空态，展示后可点「开始梳理」回到正常梳理），卡片头部注明「按标题与初步想法预匹配 · 完成梳理后会更准」。
- 预选/不覆盖规则与 §2.5 完全一致：「跟随项目默认」视同未手动选择，匹配成功自动切换为 `custom` + 主选并提示；用户手动选过任何一项则不覆盖；手动事项（`none`）同样可发起匹配。
- 已有拆解卡时再点「✦ AI 匹配」：只刷新 `matchResult`，用 `basis=draft` 或直接重跑匹配均可；推荐档位仍展示在拆解卡内，不重复渲染第二张卡。

### 2.7 「用此事项新建模板」交互与预填

**触发**：`no_template` 态主按钮；`out_of_boundary` 态弱化文字链（若展示）；模板库为空时的「新建模板」按钮。

**弹层行为**：

1. 在当前新建事项弹窗之上叠加打开现有的新建模板弹窗（名称、描述、AI 编排提示词三字段不变）；事项弹窗内的表单、聊天、附件、勾选状态全部保留，不重置。
2. 预填两个字段（名称**不**自动预填，保持必填，由用户填写；占位提示示例「例如：{事项标题}交付流程」）：

   - **描述**（上限 500 字，超出截断）：
     ```
     {事项标题}
     目标：{goal}
     ```
     未梳理（无 goal）时：`{事项标题}\n{初步想法的前 200 字}`。
   - **AI 编排提示词**（上限 2000 字，超出截断）：
     ```
     请为下面这个事项设计一条可复用的流程模板：
     【事项】{标题}（类型：{kind 中文名}）
     【目标】{goal}
     【已有输入】标题、初步想法{、附件：附件1、附件2}
     【期望交付物】{由梳理结果/目标提取；无则写：按目标给出可验收的交付物}
     【验收口径】{acceptance；无则写：请补齐可判断完成的标准}
     【建议步骤】
     1. {sub_items[0].title}：{sub_items[0].description}
     2. …
     （无子项时写：请按目标拆解为 2–4 个可独立验收的步骤）
     【失败与打回策略】按步骤补齐；打回用失败策略指向上游节点，不要画反向连线。
     【骨架要求】按「{形态名}」形态组织；{该形态补充要求}
     ```
     其中「形态名」取匹配结果 `suggested_shape`（`single_step` 单步生成 / `review_loop` 生成→人工确认→打回返工 / `multi_step` 多步串行→汇总报告 / `iterative_loop` 闭环迭代→不过返工直到过检）；缺省按 `multi_step`。
3. 用户可自由修改或清空预填内容；清空提示词后创建仍按现状生成空白画布、不触发自动编排；提示词非空则创建后自动进入 AI 编排（现有机制不变）。
4. 创建成功：关闭模板弹窗，回到事项弹窗；toast「模板已创建为草稿，发布后可在流程模板下拉中选用」；刷新模板列表（草稿仍不可选、不参与匹配）。
5. 模板发布后：用户可在事项弹窗手动选择；或重新梳理 / 点「✦ AI 匹配」重新匹配得到新结果。
6. 取消/关闭模板弹窗：直接返回事项弹窗，`templateTouched`、`matchResult` 均不变。

### 2.8 文案清单（可直接用于 i18n）

| key | 中文文案 |
| --- | --- |
| `sop.create.tplMatch.blockTitle` | 推荐模板 |
| `sop.create.tplMatch.statusMatched` | 匹配 |
| `sop.create.tplMatch.statusNoTemplate` | 暂无合适模板 |
| `sop.create.tplMatch.statusOutOfBoundary` | 超出流程模板能力边界 |
| `sop.create.tplMatch.loading` | 正在匹配流程模板… |
| `sop.create.tplMatch.failed` | 模板匹配暂不可用，可手动选择模板 |
| `sop.create.tplMatch.retry` | 重新匹配 |
| `sop.create.tplMatch.adopt` | 采用 |
| `sop.create.tplMatch.adopted` | 已选用 |
| `sop.create.tplMatch.useClosest` | 改用此模板 |
| `sop.create.tplMatch.autoSelected` | 已按 AI 推荐预选「{name}」，可随时手动改选 |
| `sop.create.tplMatch.keptManual` | 你已手动选择模板，AI 推荐不会覆盖 |
| `sop.create.tplMatch.manualTag` | 手动选择 |
| `sop.create.tplMatch.partialMissing` | 部分匹配：缺少{items} |
| `sop.create.tplMatch.noTemplateBody` | 这个事项在流程模板能力范围内，但当前模板库里没有匹配的模板。 |
| `sop.create.tplMatch.noTemplateEmpty` | 还没有可用流程模板，可先创建为手动事项，或新建一个模板后再用。 |
| `sop.create.tplMatch.closest` | 最接近的模板：{name} |
| `sop.create.tplMatch.diff` | 差异 |
| `sop.create.tplMatch.createTemplate` | 用此事项新建模板 |
| `sop.create.tplMatch.createAnywayWeak` | 仍要用此事项新建模板（不建议） |
| `sop.create.tplMatch.suggestions` | 建议这样处理 |
| `sop.create.tplMatch.draftHint` | 按标题与初步想法预匹配 · 完成梳理后会更准 |
| `sop.create.tplMatch.outReason.no_deliverable` | 无交付物 / 无完成判据 |
| `sop.create.tplMatch.outReason.one_off` | 一次性事项，无需复用流程 |
| `sop.create.tplMatch.outReason.unsupported_capability` | 需要模板暂不支持的能力 |
| `sop.create.tplMatch.suggestions.noTemplate` | 创建为手动事项（不挂模板） |
| `sop.create.tplMatch.suggestions.adjustScope` | 调整事项范围，明确交付物与完成判据 |
| `sop.create.tplMatch.suggestions.split` | 拆成子事项分别挂模板 |
| `sop.create.tplMatch.aiMatchEntry` | AI 匹配 |
| `sop.create.tplMatch.tplCreatedDraft` | 模板已创建为草稿，发布后可在流程模板下拉中选用 |
| `sop.create.tplMatch.unavailable` | 推荐模板当前不可用，请手动选择 |
| `sop.create.tplMatch.namePlaceholder` | 例如：{title}交付流程 |
| `sop.create.tpl.modeDefault` | 跟随项目默认模板：{name} |
| `sop.create.tpl.modeDefaultUnset` | 跟随项目默认模板（项目未配置） |
| `sop.create.tpl.modeNone` | 不挂模板（仅记录，不执行） |
| `sop.create.tpl.modeCustomGroup` | 指定模板 |
| `sop.create.tpl.hintDefault` | 将使用项目默认模板「{name}」 |
| `sop.create.tpl.hintDefaultUnset` | 项目未配置默认模板，请选择模板或创建为手动事项 |
| `sop.create.tpl.hintKeptDefault` | 你已选择跟随项目默认模板，AI 推荐不会覆盖 |
| `sop.create.tpl.hintKeptNone` | 你已选择不挂模板，AI 推荐不会覆盖 |
| `sop.create.tpl.hintManualNone` | 手动事项 · 仅记录与人工推进，不触发 SOP |
| `sop.create.tpl.confirmManual` | 创建为手动事项 |
| `sop.create.tpl.confirmManualToast` | 已创建为手动事项（不触发 SOP 执行） |
| `sop.create.tpl.tagDefault` | 跟随默认 |
| `sop.create.tpl.tagManual` | 手动事项 |
| `sop.create.tpl.filterLabel` | 模板方式 |
| `sop.create.tpl.filterCustom` | 指定模板 |
| `sop.create.tpl.filterDefault` | 跟随默认 |
| `sop.create.tpl.filterNone` | 不挂模板 |
| `sop.create.tpl.bindTemplate` | 绑定模板 |
| `sop.create.tpl.findTemplate` | 帮我找模板 |

### 2.9 异常与边界

| 情况 | 表现 |
| --- | --- |
| 模板库无任何已发布模板 | 服务端直接返回 `no_template` + `library_empty=true`，不调用模型；区块展示空库文案 + 「用此事项新建模板」 |
| 匹配接口超时/报错 | 拆解卡与创建流程不受影响；区块显示失败文案 + 「重新匹配」 |
| 拆解响应未带 `template_match`（旧服务端/匹配失败） | 与上一条一致处理；不报错、不阻塞 |
| 项目未配置默认模板 | 默认选中「不挂模板」；「跟随项目默认模板」选项禁用并提示；主按钮为「创建为手动事项」 |
| 用户未梳理直接创建 | 不强制匹配；按当前模板方式创建：`default` 跟随项目默认（未配置默认时不允许按可执行创建）、`none` 创建为手动事项、`custom` 按所选模板 |
| 用户选择「不挂模板」 | 主按钮变「创建为手动事项」；可正常创建，toast 明示不触发 SOP；推荐区块保留且不被覆盖 |
| `agent_id` 未选（跟随默认） | 匹配沿用拆解所用模型口径，透传 `agent_id` 或不传均由服务端按默认处理 |
| 新建模板弹窗关闭后模板列表刷新失败 | 保留原列表与提示，下次打开弹窗/刷新时再取 |

### 2.10 验收标准

1. 下拉三态选项与默认值正确：项目配置默认模板时默认选中「跟随项目默认模板：{name}」；未配置时默认选中「不挂模板」且默认项禁用并提示。
2. 三态区块文案、按钮、颜色与原型一致；`matched` 且未手动操作过下拉（初始跟随默认也算未手动）时，自动切换为「指定模板：主选」并出现预选提示，用户可改回跟随默认或不挂模板。
3. 先手动选任一选项（跟随默认 / 不挂模板 / 指定模板），再触发匹配或重新梳理，下拉值不被覆盖，区块按当前选项出现对应保留提示；可点推荐行「采用」切回指定模板。
4. 选择「不挂模板」时主按钮变「创建为手动事项」，推荐区块保留并提示「你已选择不挂模板，AI 推荐不会覆盖」；创建成功 toast 明示不触发 SOP。
5. 缺附件等输入缺失只展示差异胶囊，不阻塞创建。
6. `no_template` 点「用此事项新建模板」，模板弹窗描述与提示词按 §2.7 预填，名称留空且必填；创建后回到事项弹窗且原填写内容未丢失，toast 文案正确。
7. `out_of_boundary` 展示原因与建议，替代建议含「创建为手动事项（不挂模板）」，不出现醒目「用此事项新建模板」主按钮；若展示弱化链，需标注「不建议」。
8. 匹配失败不影响拆解卡展示与创建；列表/看板/详情按 §2.11 显示模板方式标签、筛选与无触发入口。

### 2.11 列表、看板与详情配套

| 位置 | 规则 |
| --- | --- |
| 列表/看板标签 | `custom` 显示模板名；`default` 显示「跟随默认」；`none` 显示「手动事项」 |
| 筛选器 | 新增「模板方式」筛选：指定模板 / 跟随默认 / 不挂模板；与现有条件组合生效，默认不限 |
| 看板 | 不做额外分组，不新增独立 tab |
| 详情抽屉 | `none`：不显示触发按钮，主操作「绑定模板」「帮我找模板」；绑定为 `custom` 或 `default`（项目已配默认）后恢复触发。`default` 且项目未配置默认：提示去项目配置 |
| 状态与流转 | 不新增状态；手动事项可人工推进现有状态，状态与模板方式相互独立 |
| 批量触发 | 自动跳过 `none` 事项并在结果中反馈原因；单条触发接口对 `none` 明确拒绝 |
| 存量数据 | 按 `template_mode` 回显（存量 `template_id` 非空→`custom`、为空→`default`），不把空 `template_id` 当作未绑定 |

---

## 3. 模板匹配接口说明

### 3.1 总体方案

- **主链路**：扩展现有 `POST /api/v1/sop/ai/breakdown` 的响应，在 `phase=breakdown` 时附带可选字段 `template_match`（与拆解同一次模型调用返回，避免一次弹窗跑两次 LLM）。`phase=clarify` 不返回该字段。
- **独立端点**：新增 `POST /api/v1/sop/ai/match-template`，用于：
  1. 未梳理时的「✦ AI 匹配」（`basis=draft`）；
  2. 拆解卡片中的「重新匹配」/匹配失败重试；
  3. 后续需要单独刷新匹配结论的场景。
- 两个入口共用同一份输出模型 `TemplateMatch` 与同一套判定、校验规则；独立端点内部可复用拆解上下文拼装与模型调用逻辑。
- 权限与现有 AI 端点一致（`g.Contributor()`），响应包一层现有约定 `{success:true, data:…}`。
- 事项当前选择的模板方式（`custom` / `default` / `none`）**不参与**匹配输入，也不影响匹配结论；是否把推荐写入下拉由前端按 §2.5 规则决定，手动事项（`none`）同样可调用匹配。

### 3.2 模板能力摘要（匹配的候选输入）

服务端为参与匹配的每个已发布模板构建 `TemplateCapabilitySummary`（§3.2 决策文档）：自动推导字段 + 补充元数据（未填用默认值）。

```jsonc
{
  "template_id": "uuid",
  "name": "需求评审与排期",
  "description": "把需求拆解、评审确认、排期排定串成一条流程",
  "applies_to_kinds": ["requirement", "task"],   // 空数组/缺省=全部类型
  "input_required": ["title", "description", "attachments"], // 缺省=title+description+attachments
  "skeleton": {
    "shape": "review_loop",        // single_step | review_loop | multi_step | iterative_loop | other
    "node_count": 4,
    "has_human_gate": true,
    "advanced_capabilities": ["script"] // script | sub_sop | preview，可空
  },
  "outputs": [
    { "name": "需求评审结论", "media_type": "text/markdown" }
  ],
  "on_success_item_status": "in_review"
}
```

推导规则（摘要展示与匹配 prompt 共用）：

| 字段 | 推导/来源 |
| --- | --- |
| `input_required` | 模板 definition `input_schema`，空则默认 `title,description,attachments` |
| `applies_to_kinds` | 模板补充元数据，缺省=全部类型 |
| `skeleton.shape` | 由定义启发式推导：仅 1 个 agent 节点且无人工关口 → `single_step`；含 approval 节点或打回目标 → `review_loop`；存在 `on_failure=loop` 或环状打回无人工关口 → `iterative_loop`；≥2 个 agent/子 SOP 节点且无上述 → `multi_step`；其余 `other`。仅作展示与提示，不参与硬校验 |
| `skeleton.node_count` / `has_human_gate` | 直接统计 definition.nodes |
| `advanced_capabilities` | 节点中出现 `script` / `sop` / `preview` 类型即列入 |
| `outputs` | 汇总所有节点 `artifact_outputs` 的 `name`、`media_type`，去重 |
| `on_success_item_status` | definition 同名字段，空则该行不展示 |

候选集范围：**已发布**模板，且为全局模板（`project_id` 为空）或当前 `project_id` 的模板；草稿、归档、其他项目模板不参与。

### 3.3 主链路：`POST /api/v1/sop/ai/breakdown` 扩展

请求体不变：

```jsonc
{
  "project_id": "uuid",
  "title": "…",
  "description": "…",
  "instruction": "…",       // 可选
  "agent_id": "…",          // 可选
  "session_id": "…"         // 可选
}
```

响应 `data` 在现有 `SopBreakdownCard` 上新增可选字段 `template_match`（仅 `phase=breakdown` 出现）：

```jsonc
{
  "phase": "breakdown",
  "goal": "…",
  "sub_items": [{ "title": "…", "description": "…", "priority": "P1" }],
  "acceptance": "…",
  "recommend_split": true,
  "split_reason": "…",
  "session_id": "…",
  "template_match": { /* TemplateMatch，见 §3.6 */ }
}
```

行为约定：

- 模型输出仍为单个 JSON；在第二阶段（`phase=breakdown`）的输出契约中增加 `template_match` 字段（模型只负责给出结论、id、理由、原因码、形态与差异；`missing_inputs` 由服务端计算覆盖，见 §3.7）。
- 提示词中注入候选模板摘要清单 + 事项梳理结果；若候选清单为空，**不调用模型做匹配**，直接由服务端生成 `no_template` 结果（`library_empty=true`）。
- 兼容性：新增字段为可选，旧前端忽略即可；若匹配失败不影响拆解卡返回（`template_match` 置空并在 `template_match_error` 给出简要原因，供前端展示重试）。新增 `template_match_error?: string`。

### 3.4 独立端点：`POST /api/v1/sop/ai/match-template`

请求：

```jsonc
{
  "project_id": "uuid",            // 必填
  "title": "…",                    // 必填，非空
  "description": "…",              // 可选，初步想法
  "kind": "requirement",           // 可选，事项类型；用于适用类型过滤/提示
  "attachments": ["a.xlsx", "b.md"], // 可选，已有附件文件名（仅用于 missing_inputs 计算）
  "goal": "…",                     // 可选，梳理后的目标
  "acceptance": "…",               // 可选，梳理后的验收口径
  "sub_items": [{ "title": "…", "description": "…" }], // 可选，梳理后的子项
  "basis": "breakdown",            // 可选：breakdown | draft；不传由服务端判定：goal 或 acceptance 非空→breakdown，否则 draft
  "agent_id": "…"                  // 可选
}
```

响应 `data`：`TemplateMatch`（§3.6）。

- `basis=draft` 时提示词只使用标题、描述、类型、附件名；响应 `basis="draft"`，前端据此展示「可先梳理再匹配」提示。
- 校验：`title` 为空返回 400 业务错误（沿用现有 `ErrSopItemTitleRequired` 口径）；`project_id` 缺失/无权返回现有项目校验错误。
- 超时与失败：沿用现有 AI 非流式端点超时口径；该接口失败不应导致主流程阻塞。

### 3.5 判定规则与优先级

模型按以下顺序给出结论（三态互斥）：

1. **先判超出能力边界**：命中任一情形 → `status="out_of_boundary"`：
   - 无交付物 / 无完成判据（纯讨论、纯记录、开放探索）；
   - 一次性、不构成可复用步骤流程（单次咨询、单次查资料）；
   - 需要现有模板能力表达不了的能力（实时多轮对话交互、条件分支等；模板 DAG 目前仅支持成功/失败出口）。
   → 此时不做模板排序推荐；可给出 `closest` 作为参考并写明差异，但 `primary=null`、`alternatives=[]`。
2. **在边界内**：在已发布模板中找匹配：
   - 有匹配 → `status="matched"`：`primary` 必填，`alternatives` 0～2 个，按相关度排序；
   - 无匹配 → `status="no_template"`：`primary=null`、`alternatives=[]`，可给 `closest`（最接近的 1 个）及 `diffs`。
3. **空库**：候选模板为空 → 直接 `status="no_template"`、`library_empty=true`、`closest=null`，不调模型。

补充约束：

- 模型只能引用候选清单中的 `template_id`；服务端对结果做白名单校验（§3.7）。
- 匹配时必须显式输出三态之一，禁止用空 primary 表示"不确定"。
- "部分匹配"不是状态：`missing_inputs` 非空但结论仍为 `matched`，通过差异字段表达。

### 3.6 `TemplateMatch` 输出结构

```jsonc
{
  "basis": "breakdown",                 // breakdown | draft
  "status": "matched",                  // matched | no_template | out_of_boundary
  "reason": "现有模板中有 1 个可覆盖本事项", // 一句话总体结论
  "library_empty": false,               // 候选模板为空时为 true
  "primary": {                          // status=matched 时非空，其余为 null
    "template_id": "uuid",
    "name": "需求评审与排期",
    "reason": "该模板的生成→人工确认→打回返工骨架与事项目标一致",
    "missing_inputs": [                 // 服务端计算；空数组=输入齐全
      { "key": "attachments", "label": "附件" }
    ]
  },
  "alternatives": [                     // 0～2 个；status≠matched 时为空数组
    {
      "template_id": "uuid",
      "name": "需求评审与排期 v2",
      "reason": "同样含评审关口，但没有排期产出",
      "missing_inputs": []
    }
  ],
  "closest": {                          // status≠matched 时可有；无则为 null
    "template_id": "uuid",
    "name": "需求评审与排期",
    "diffs": [
      "模板要求人工确认关口，本事项无需审核",
      "模板产出是评审结论与排期表，与期望的监控脚本 + 周报不一致"
    ]
  },
  "out_of_boundary": {                  // 仅 status=out_of_boundary 时非空
    "reasons": [
      {
        "code": "unsupported_capability", // no_deliverable | one_off | unsupported_capability
        "label": "需要模板暂不支持的能力",
        "detail": "需要按降价幅度做条件分支，模板 DAG 仅支持成功/失败出口"
      }
    ],
    "suggestions": [                     // 供前端直接展示的替代建议码
      "create_without_template",
      "adjust_scope",
      "split_into_sub_items"
    ]
  },
  "suggested_shape": "multi_step",      // 可选：single_step | review_loop | multi_step | iterative_loop
  "template_count": 6                   // 参与匹配的候选模板数
}
```

字段约定：

- `primary` 与 `alternatives` 中的 `name` 由服务端按 `template_id` 回填，不信任模型给出的名称。
- `missing_inputs` 的可选 key 至少覆盖 `title`、`description`、`attachments`；`label` 由服务端映射（标题 / 初步想法 / 附件）。
- `out_of_boundary.suggestions` 为枚举码，前端负责 i18n 与点击行为；`create_without_template` 为默认空下拉，`adjust_scope`/`split_into_sub_items` 仅作提示不自动执行。
- 所有字符串长度：`reason` ≤ 200 字，单条 diff/detail ≤ 120 字；服务端做截断。

### 3.7 服务端后处理与校验

1. **候选白名单**：`primary.template_id` / `alternatives[].template_id` / `closest.template_id` 必须在本次候选集内；非法引用直接剔除该条（不整单拒绝）。
2. **一致性修复**：
   - `status=matched` 但 `primary` 无效或缺失 → 若 `alternatives` 有有效项则提升第一个为主选（并移除该备选）；否则降级为 `no_template`，`reason` 说明「未找到可直接匹配的模板」，保留有效 `closest`。
   - `status=no_template/out_of_boundary` 但出现有效 `primary` → 清空 `primary`/`alternatives`，保持原状态。
   - `closest` 与 primary 重复时去重（closest 置 null 或选下一个）。
3. **名称回填**：所有 `name` 用候选集里的真实模板名覆盖。
4. **`missing_inputs` 重算**：服务端对比候选模板 `input_required` 与本次请求已有输入（`title` 非空、`description` 非空、`attachments` 非空）确定性计算并覆盖模型输出；`draft` 与 `breakdown` 均适用。
5. **适用类型过滤**：`applies_to_kinds` 非空且请求带 `kind` 且不含该类型时，不允许作为 `primary`；若模型选了它，按第 2 条降级；可在 `closest.diffs` 中保留为差异说明（由服务端补一条「适用事项类型不匹配」）。
6. **空库短路**：`published templates (global + project) == 0` 时不调模型，直接返回 `no_template` + `library_empty=true` + `reason="还没有可用流程模板"`。
7. **解析容错**：模型输出非合法 JSON / 字段缺失时，沿用现有 `parseBreakdownCard` 的容错思路；匹配子结构解析失败则按 §3.3 返回 `template_match=null` + `template_match_error`（拆解主结果仍返回）。
8. **幂等**：独立端点无副作用，不落库、不写会话；相同入参可重复调用。

### 3.8 主链路提示词调整要点（供实现）

- 在 `breakdownSystemPrompt` 的第二阶段输出 JSON 契约中增加：

```jsonc
"template_match": {
  "status": "matched|no_template|out_of_boundary",
  "reason": "…",
  "primary_template_id": "候选 id 或空",
  "primary_reason": "…",
  "alternative_template_ids": [{ "template_id": "…", "reason": "…" }],
  "closest_template_id": "候选 id 或空",
  "closest_diffs": ["…"],
  "out_of_boundary": {
    "reasons": [{ "code": "…", "detail": "…" }],
    "suggestions": ["…"]
  },
  "suggested_shape": "…"
}
```

- Prompt 中追加两段上下文：
  - 「候选流程模板清单」：逐一列出§3.2 摘要（id、名称、描述、适用类型、输入要求、骨架摘要、交付物、成功后状态）；
  - 「匹配规则」：三态定义、先判超出边界、只能从清单选 id、缺失输入不要当作不匹配、没有合适模板时不要硬凑。
- 模型输出后由 Go 结构体解析并按 §3.7 归一化，生成对外 `TemplateMatch`（含 `name` 回填与 `missing_inputs`）。

### 3.9 示例

**匹配（部分匹配）**：

```jsonc
{
  "basis": "breakdown",
  "status": "matched",
  "reason": "有 1 个模板可覆盖本事项，但需要补充附件输入",
  "library_empty": false,
  "primary": {
    "template_id": "tpl-review",
    "name": "需求评审与排期",
    "reason": "事项需要产出评审结论与排期表，模板的「生成→人工确认→打回返工」骨架一致",
    "missing_inputs": [{ "key": "attachments", "label": "附件" }]
  },
  "alternatives": [
    { "template_id": "tpl-weekly", "name": "竞品监控周报", "reason": "可产出周报，但不含评审关口", "missing_inputs": [] }
  ],
  "closest": null,
  "out_of_boundary": null,
  "suggested_shape": "review_loop",
  "template_count": 5
}
```

**缺模板**：

```jsonc
{
  "basis": "breakdown",
  "status": "no_template",
  "reason": "事项属于可复用的交付流程，但当前模板库没有匹配模板",
  "library_empty": false,
  "primary": null,
  "alternatives": [],
  "closest": {
    "template_id": "tpl-review",
    "name": "需求评审与排期",
    "diffs": ["模板要求人工确认关口，本事项无需审核", "产出是评审结论与排期表，不是监控脚本与周报"]
  },
  "out_of_boundary": null,
  "suggested_shape": "multi_step",
  "template_count": 5
}
```

**超出能力边界**：

```jsonc
{
  "basis": "breakdown",
  "status": "out_of_boundary",
  "reason": "事项依赖条件分支与实时回调，超出当前流程模板能力",
  "library_empty": false,
  "primary": null,
  "alternatives": [],
  "closest": {
    "template_id": "tpl-review",
    "name": "需求评审与排期",
    "diffs": ["模板仅支持成功/失败出口，不支持按幅度分支"]
  },
  "out_of_boundary": {
    "reasons": [
      {
        "code": "unsupported_capability",
        "label": "需要模板暂不支持的能力",
        "detail": "需要按降价幅度条件分支（≥3% 才推送），模板 DAG 仅支持成功/失败出口"
      }
    ],
    "suggestions": ["create_without_template", "adjust_scope", "split_into_sub_items"]
  },
  "suggested_shape": "multi_step",
  "template_count": 5
}
```

### 3.10 接口验收要点

1. 空库场景不调用模型，直接返回 `no_template` + `library_empty=true`。
2. 模型给出不存在的 `template_id`、或在 `no_template` 下给出 `primary`，经 §3.7 归一化后输出自洽结果且不报错。
3. `missing_inputs` 由服务端根据 `input_required` 与请求实际输入计算，模型乱报会被覆盖。
4. 匹配子结构解析失败时，拆解接口仍返回拆解卡，`template_match=null` 且 `template_match_error` 非空；`match-template` 独立接口则返回明确业务错误。
5. `phase=clarify` 不返回 `template_match`；`phase=breakdown` 才返回。
6. 草稿/归档/其他项目模板永不出现在推荐结果中；`matched` 的模板必在候选清单内。
7. 所有示例可通过单元测试构造候选清单 + 模型桩验证；前端按 §2.10 验收。
