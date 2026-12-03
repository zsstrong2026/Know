# SOP 工作台 · 智能体节点「产出什么 · 怎么校验」改造方案

> 日期：2026-12-03　范围：流程模板编辑页智能体节点的交付物配置与门禁裁定链路
> 上位文档：`docs/superpowers/plans/2026-11-19-sop-workbench.md`、`docs/superpowers/specs/2026-11-19-sop-workbench-design.md`

## 0. 结论速览

| 项 | 现状 | 改造后 |
| --- | --- | --- |
| 交付物路径 | 可编辑输入框 | 不可编辑，由「名称 + 格式」派生，只读展示最终落点 |
| 交付条件 | `exists` / `contains` / `command` 三选一 | 下拉整体移除，存在性校验变为系统隐式底线 |
| 文件格式 | `media_type` 三选一（Markdown/纯文本/JSON） | 扩为六选一，且**决定扩展名**，成为一等字段 |
| 内容校验 | 关键词 grep / 自定义 shell | 节点级「验收标准」若干条，模型逐条判定 PASS/FAIL + 理由 |
| 额外校验 | `gate_extra` shell 折叠面板 | 界面移除；存量数据后端继续执行 |
| 执行器上报完成状态 | `pass` 直接放行，跳过后续校验 | 仅采纳负面结论（rework/fail/human）；`pass` 不再短路 |

## 1. 问题诊断（代码事实）

1. **路径编辑无意义**：引擎在 [`nodeScoped`](file:///d:/知识库/Know/internal/application/service/sop/engine/node.go#L310-L362) 里把 `out/x` 改写成 `out/<node_id>/x`，用户填的路径只影响产物记录与门禁定位，不改变实际落盘位置；且 [`SafeWorkspacePath`](file:///d:/知识库/Know/internal/application/service/sop/engine/workspace.go#L124-L133) 只放行工作区内相对路径，填不出有效的第二个选项。

2. **三种交付条件都不可靠**：
   - `exists` 只能证明"有文件"，不证明"内容对"；
   - `contains` 只能证明"出现了某串字符"，关键词选得松就形同虚设，选得紧就误杀；
   - `command` 要求模板作者会写 shell，且命令跑在运行根目录，跨节点产物路径不可预期。
   三者共同缺陷：**无法表达"这份交付物是否符合预期"**，而这恰好是 AI 擅长的。

3. **执行器自报优先直接采纳**：[`DecideGate`](file:///d:/知识库/Know/internal/application/service/sop/engine/gates.go#L113-L126) 第一段就是 `switch ev.Reported`，报 `pass` 就返回、完全不看产物。这是"谎报成功"能穿门的根本原因。

4. **可复用的裁判能力已存在**：[`agent_eval.go`](file:///d:/知识库/Know/internal/application/service/agent_eval.go#L149-L170) 的 `resolveJudgeModel`（ListModels → KnowledgeQA 默认模型 → GetChatModel）与 `parseJudgeOutput` 的容错解析（裸 JSON / 代码块 / 夹在文本里）可直接借形，无需新造一套模型选路。

5. **`media_type` 目前是纯元数据**：唯一生效点是打开产物时的 `Content-Type`（[`sop_runs.go`](file:///d:/知识库/Know/internal/handler/sop_runs.go#L248-L250)）；入库按扩展名（[`archive_ingest.go`](file:///d:/知识库/Know/internal/application/service/sop/archive_ingest.go#L51-L73)），预览按扩展名（[`helpers.ts`](file:///d:/知识库/Know/frontend/src/api/sop/helpers.ts#L549-L559)）。所以"定义文件格式"必须落到**扩展名**，只改 `media_type` 没有实际效果。

## 2. 字段定义

### 2.1 `SopArtifactOutput`（`internal/types/sop_template.go`）

```go
type SopArtifactOutput struct {
	Name      string           `json:"name"`
	Path      string           `json:"path"`       // 派生字段：前端按 name+format 生成，界面只读
	MediaType string           `json:"media_type"` // 文件格式，同时决定扩展名
	Required  bool             `json:"required"`
	Check     SopArtifactCheck `json:"check"`      // 兼容字段：新模板恒为 exists，仅存量数据可能带 contains/command
	// Judge 是否参与节点级 AI 校验（默认 true）；纯附件、大二进制应置 false。
	Judge bool `json:"judge"`
}
```

说明：
- `check` **不删除**。存量模板里的 `contains` / `command` 继续被 `CompileGateCommands` 编译执行，行为零变化（Q7 方案 b）。新模板由前端固定写 `{type:"exists"}`，用户不可见。
- `judge` 用 `*bool` 会引入"未设置"三态，这里用 bool + Normalize 兜底：`MediaType` 为文本类且 `Path` 非空时补 `true`。

### 2.2 `SopNode` 新增节点级验收标准

```go
// AcceptanceCriteria 验收标准：每条形如「报告需给出至少 3 个可执行建议」，
// 由模型逐条判定。为空则不做内容校验，只校验文件是否存在且非空。
AcceptanceCriteria []string `json:"acceptance_criteria"`
```

约束（`engine/graph.go` 校验，草稿态给 warning、发布态硬拦截）：
- 单条去空白后不得为空；建议 1～8 条，超过 8 条提示"判据过多，模型判定会发散"；
- 单条建议不超过 200 字；
- 仅 `agent` 节点启用，`script`/`preview`/`sop` 忽略该字段（后端 Normalize 时清空，避免脏数据）。

### 2.3 格式 → 扩展名映射

| 界面选项 | `media_type` | 扩展名 |
| --- | --- | --- |
| Markdown | `text/markdown` | `.md` |
| 纯文本 | `text/plain` | `.txt` |
| JSON | `application/json` | `.json` |
| CSV | `text/csv` | `.csv` |
| HTML | `text/html` | `.html` |
| 代码文件 | `text/x-code` | `.txt`（保留原样，不猜语言） |

> 代码文件落 `.txt` 是刻意的：猜语言等于猜扩展名，`.sh`/`.py`/`.go` 都要额外选择器，收益低。真要产出可执行脚本，用 `script` 节点而不是智能体交付物。

文本类固定集合：`text/markdown`、`text/plain`、`application/json`、`text/csv`、`text/html`、`text/x-code`。只有文本类允许 `judge=true`。

## 3. 引擎裁定链路（改造后）

```
执行器返回
   │
   ├─ Reported ∈ {rework, fail, human} ────────────────► 直接采纳（负面快速通道）
   │
   └─ Reported ∈ {pass, ""} 或未知
        │
        ├─ ① 预览入口页缺失（仅 preview 节点） ─────────► rework
        │
        ├─ ② 必需交付物缺失或为空 ─────────────────────► rework「缺少必需产物：…」
        │
        ├─ ③ 存量门禁脚本（GateCommands 非空时才跑） ──► 非 0 退出 → rework
        │      └ 含旧模板的 contains / command / gate_extra
        │
        ├─ ④ 节点有 AcceptanceCriteria 且存在 judge 产物
        │      ├─ 判定不通过 → rework「验收标准未满足：<逐条失败理由>」
        │      ├─ 模型/解析异常 → 放行 + 记警告（Q8 方案 a）
        │      └─ 判定通过 → pass
        │
        └─ 无判据 ───────────────────────────────────► pass
```

关键改动点：

- [`DecideGate`](file:///d:/知识库/Know/internal/application/service/sop/engine/gates.go#L113-L126) 仍是纯函数，只扩充 `GateEvidence`：

```go
type GateEvidence struct {
	Reported         string
	Reason           string
	MissingArtifacts []string
	ScriptRan        bool
	ScriptOK         bool
	ScriptOutput     string
	// 内容校验（新增）
	ContentChecked  bool     // 是否实际调用了模型
	ContentFailures []string // 每条="判据：理由"，为空=通过
	ContentNote     string   // 跳过/异常时的说明，进 GateReason 但不改变结论
}
```

- `Reported` 分支改为**只认负面**：

```go
switch ev.Reported {
case types.SopGateRework, types.SopGateFail, types.SopGateHuman:
	return ev.Reported, ev.Reason
}
// pass / 空 / 未知：继续往下走确定性校验
```

- [`applyGateOutcome`](file:///d:/知识库/Know/internal/application/service/sop/engine/node.go#L807-L875) 在门禁脚本之后插入内容校验段，并把 `ContentNote` 拼进 `nr.GateReason`（通过时也不清空，供运行详情展示"已放行但内容未校验"）。
- 内容校验单独 60s 超时（`context.WithTimeout`），与节点 `timeout_minutes` 解耦。

## 4. 内容校验服务

新增 `internal/application/service/sop/content_judge.go`：

```go
// ContentSample 一份待判定的交付物正文样本。
type ContentSample struct {
	Name      string
	Path      string
	MediaType string
	Text      string
	Truncated bool
}

// ContentJudgeRequest 一次内容判定请求。
type ContentJudgeRequest struct {
	TenantID   uint64
	NodeName   string
	TaskPrompt string   // 这一步要做什么，给模型作为判断上下文
	Criteria   []string // 验收标准
	Samples    []ContentSample
}

// ContentJudgeResult 判定结论；Failures 每条形如「判据：理由」。
type ContentJudgeResult struct {
	Pass     bool
	Failures []string
}

// ContentJudge 由外部注入（引擎不直接依赖模型服务）。
type ContentJudge func(ctx context.Context, req ContentJudgeRequest) (ContentJudgeResult, error)
```

实现要点：
- 模型选路复用 `resolveJudgeModel` 的口径：`ListModels` → 取 `ModelTypeKnowledgeQA` 的默认模型 → `GetChatModel`；无可用模型返回明确错误（engine 侧按 Q8 放行）。
- 提示词要求模型**只输出 JSON 数组** `[{"criterion":"…","pass":true,"reason":"…"}]`，解析沿用 `parseJudgeOutput` 的容错思路：去代码块围栏、截取首个 `[` 到末个 `]`、逐项校验类型。
- 解析失败或模型返回条目数与判据数不符 → 视为校验异常（走放行 + 警告），不判返工。
- 正文截断：单文件 12,000 字符、合计 40,000 字符，超出部分截断并在样本上标记 `Truncated`，提示词里说明"内容已截断，不要因缺失尾部判定不通过"。

读数规则（`node.go` 侧）：
- 只读 `judge=true`、`MediaType` 为文本类、文件存在且非空的产物；
- 通过 `SafeWorkspacePath` 取绝对路径后 `os.ReadFile`，非 UTF-8 直接跳过该样本（不判失败）；
- 全部样本都读不到 → `ContentChecked=false`，放行。

## 5. 前端改造

### 5.1 产物区块（`SopInspector.vue` 第 260–334 行）

改造后结构：

```
④ 产出什么 · 怎么校验                      [?]
┌────────────────────────────────────────────┐
│ 完成状态说明（只读一行灰字）                  │
│ 执行器会先汇报完成状态；报失败/返工/转人工时   │
│ 按第 5 步处理，报通过仍要通过下面的校验。      │
└────────────────────────────────────────────┘
交付物                                    ＋
┌────────────────────────────────────────────┐
│ [名称输入框        ] [格式下拉 ▾] [删除]     │
│ 将保存到 out/<节点>/<名称>.<扩展名>  (灰字)   │
│ ☑ 参与 AI 校验                              │
└────────────────────────────────────────────┘
验收标准 （每条单独判断，不通过会作为返工意见）  ＋
┌────────────────────────────────────────────┐
│ [报告需给出至少 3 个可执行建议        ] [删除]│
│ [数据表需包含「结论」一列             ] [删除]│
└────────────────────────────────────────────┘
留空则只检查文件是否生成。                     (灰字)
☐ 通过后自动入知识库
```

删除的内容：
- 交付条件下拉（`checkTypeOptions`）、关键词输入、命令输入、`gateCheckSummary` 提示；
- `extraCheck` 折叠面板（`gate_extra` 编辑入口）；
- `reportStates` 标签云 → 改为单行说明文案。

### 5.2 路径派生（`inspector/defaults.ts`）

`defaultArtifactPath` 增加格式参数：

```ts
export function defaultArtifactPath(name: string, mediaType: string, taken: string[] = []): string
```

- 扩展名由 `ARTIFACT_FORMATS` 注册表（`nodeTypes.ts` 或 `defaults.ts`）按 `media_type` 查表；
- 名称变更或格式变更时重算路径；存量手改过的路径在名称/格式都不变时保持原值（兼容 Q7-b）；
- 预览构建节点仍固定 `out/index.html`，不走该派生。

### 5.3 类型与 i18n

- [`api/sop/index.ts`](file:///d:/知识库/Know/frontend/src/api/sop/index.ts#L316-L322)：`SopArtifactOutput` 加 `judge?: boolean`；`SopNode` 加 `acceptance_criteria?: string[]`。
- 六个 locale 各加键：`sop.insp.acceptanceTitle`、`acceptanceHint`、`acceptancePlaceholder`、`acceptanceEmpty`、`artifactJudge`、`artifactPathPreview`、`reportStatusHint`、`mediaCsv`、`mediaHtml`、`mediaCode`、`mediaCsv`。
- 旧键 `checkExists` / `checkContains` / `checkCommand` / `checkKeyword` / `extraCheck` / `mediaJson` 之外的旧键保留不删（其他语言可能仍在引用），只从组件里解绑。

> 注意：locale 文件同时承载会议等其它模块的键，**每个 `git add` 都要写具体文件路径**，不要 `git add -A`。

## 6. 兼容与迁移

| 场景 | 处理 |
| --- | --- |
| 存量模板带 `contains` / `command` | 不改数据；门禁脚本照常编译执行；界面显示"该交付物沿用旧校验方式（含关键词/命令），编辑器不再提供修改，如需调整请重建交付物" |
| 存量模板带 `gate_extra` | 同上，继续执行；界面不展示 |
| 存量模板 `judge` 缺省 | Normalize 时按"文本类 + 有路径"补 `true`；否则 `false` |
| 存量模板 `acceptance_criteria` 缺省 | 保持 nil，不做内容校验（行为与今天一致） |
| 存量模板路径被手改过 | 保留原值；只有名称/格式变更才重算 |
| 预览构建节点 | 不走新链路；入口页产物固定 `exists`，`judge=false` |

不做一次性迁移脚本（Q7 方案 b）。

## 7. 任务拆解

### T1 后端字段与校验
1. `internal/types/sop_template.go`：加 `AcceptanceCriteria []string`、`SopArtifactOutput.Judge bool`；`NormalizeSopDefinition` 补 `judge` 默认值、清空非 agent 节点的 `AcceptanceCriteria`。
2. `internal/application/service/sop/engine/graph.go`：校验判据非空、条数上限 8、单条长度 200。
3. 单测：`internal/types/sop_template_test.go`。先写测试看到红。

### T2 裁定链路
1. `engine/gates.go`：`GateEvidence` 加三段字段；`DecideGate` 改成"只认负面 + 确定性校验 + 内容校验"。
2. `engine/node.go`：`applyGateOutcome` 插入内容校验段（读样本 → 调 judge → 填 evidence），`ContentNote` 拼进 `GateReason`。
3. 单测：`engine/gates_test.go` 表驱动覆盖：pass 不再短路、负面直接采纳、脚本失败优先于 AI、AI 失败进 rework、AI 异常放行带 note。

### T3 内容校验服务
1. 新增 `internal/application/service/sop/content_judge.go`（模型选路 + 提示词 + 容错解析 + 截断）。
2. 新增 `content_judge_test.go`：用假 `chat.Chat` 覆盖正常/围栏/夹文本/条目数不符/调用报错。
3. `engine/engine.go` 的 `Deps` 加 `ContentJudge`；`container.go` 注入。

### T4 前端
1. `inspector/defaults.ts`：`defaultArtifactPath` 加格式参数、`inspectorDefaults` 补 `acceptance_criteria: []`、新增交付物时带 `judge: true`。
2. `components/SopInspector.vue`：删三处旧控件，加格式下拉、judge 复选框、只读路径提示、验收标准列表。
3. `api/sop/index.ts` 类型补充。
4. 六个 locale 加键。
5. 单测：`inspector/defaults.test.ts` 补格式→扩展名用例。

### T5 联调
1. `go build ./internal/...`。
2. 前端 `tsx --test` 跑 `inspector/defaults.test.ts`。
3. 手工验证：新建 agent 节点 → 配两份交付物（md + json）→ 只给 md 开 judge → 写两条判据 → 运行，观察 rework 理由是否带判据原文。

## 8. 已知取舍

1. **同一模型既执行又裁判**的自证问题未解决（Q9 方案 b 用租户统一裁判模型，若租户只配了一个模型，仍是同一个）。后续可在模板级开放裁判模型选择。
2. **AI 校验不是确定性门禁**：同一份内容两次判定可能不一致。因此"判据"要写成客观可核对的陈述句，界面上给示例，避免"写得好不好"这类主观判据。
3. **判据质量决定校验价值**：本期不做"根据任务书自动生成判据"（Q3 方案 c 放到二期），先观察用户写出来的判据长什么样。
4. **内容校验有 token 成本**：每个节点每次尝试最多一次模型调用，截断上限按 4 万字符估算，重度使用需关注租户配额。
