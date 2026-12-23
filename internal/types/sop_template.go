package types

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ---- 常量：模板状态（draft 草稿 / published 已发布 / archived 已归档）----
const (
	SopTemplateStatusDraft     = "draft"
	SopTemplateStatusPublished = "published"
	SopTemplateStatusArchived  = "archived"
)

// ---- 常量：节点类型 ----
//
// 节点类型即「这一步由谁、以什么方式完成」，配置面按类型收敛（对齐 LoopForge 的五类节点）：
//   - agent    智能体执行：Executor / TaskPrompt / TaskRefs / ExtraRules / Skills / MCP / ArtifactOutputs；
//   - script   确定性脚本：Script（Shell 正文）与可选 ArtifactOutputs，不读任务书/技能/MCP；
//   - action   确定性外部动作：HTTP 请求 / 站内与 IM 通知 / 知识库写入，带独立连接凭据与成功判据；
//   - approval 人工关口：ApproverHint（需要确认什么）、RejectTo（默认打回）与超时配置，
//     不产出交付物，不设置 OnFailure（通过/打回/终止由确认人当场决定）；
//   - sop      子流程：ChildTemplateID 与 ArtifactOutputs（交给下一步的产物），由引擎创建 child run；
//   - preview  预览构建：Script（构建命令）+ PreviewEntry（入口页相对路径），构建完成后
//     引擎把入口页登记为 text/html 产物，评审节点可直接在运行详情里打开预览。
//
// 前端检查器与 AI 编排都必须以这里为准，不要给 approval/script/action/sop/preview 套用智能体字段。
const (
	SopNodeTypeAgent    = "agent"
	SopNodeTypeScript   = "script"
	SopNodeTypeAction   = "action"
	SopNodeTypeApproval = "approval"
	SopNodeTypeSOP      = "sop"
	SopNodeTypePreview  = "preview"
)

// ---- 常量：action 节点内置动作类型 ----
const (
	SopActionTypeHTTPRequest = "http_request"
	SopActionTypeNotify      = "notify"
	SopActionTypeKBIngest    = "kb_ingest"
)

// ---- 常量：HTTP 动作成功判据默认 2xx ----

// SopInputParam 模板声明的运行输入参数（新口径；input_schema 旧字段继续兼容）。
//
// 触发任务按它渲染表单、运行创建时按它校验必填与类型；默认值在创建运行时填入
// run.input 快照，保证「这一轮实际用的参数」可追溯。
type SopInputParam struct {
	Key         string   `json:"key"`
	Label       string   `json:"label,omitempty"`
	Type        string   `json:"type,omitempty"` // text | textarea | number | boolean | date
	Required    bool     `json:"required,omitempty"`
	Default     string   `json:"default,omitempty"`
	Options     []string `json:"options,omitempty"`
	Description string   `json:"description,omitempty"`
}

// SopNodeAction 是 action 节点的动作配置（按 Type 使用对应子结构）。
//
// 连接凭据只存 ID（sop_connection_credentials），密钥加密落库、永不进模板定义。
type SopNodeAction struct {
	Type         string             `json:"type"`
	CredentialID string             `json:"credential_id,omitempty"`
	HTTP         *SopActionHTTP     `json:"http,omitempty"`
	Notify       *SopActionNotify   `json:"notify,omitempty"`
	KBIngest     *SopActionKBIngest `json:"kb_ingest,omitempty"`
	// RouteOnSuccess / RouteOnFailure 条件路由标签：动作成功/失败时向引擎上报的 route，
	// 供出边 when=route:<标签> 选择分支（空=不分支）。
	RouteOnSuccess string `json:"route_on_success,omitempty"`
	RouteOnFailure string `json:"route_on_failure,omitempty"`
}

// 节点汇合策略（条件分支后的多个上游如何触发本节点）。
const (
	SopJoinAllSuccess              = "all_success"                 // 默认：所有可达上游都成功
	SopJoinNoneFailedMinOneSuccess = "none_failed_min_one_success" // 至少一个上游成功且没有失败
)

// 边条件值约定（SopEdge.When）：
//   - "" / "success"：无条件顺序边
//   - "route:<标签>"：上游节点返回的 route 等于标签时选中
//   - "default"：上游没有任何 route 条件匹配时选中
const (
	SopEdgeWhenSuccess = "success"
	SopEdgeWhenDefault = "default"
	SopEdgeRoutePrefix = "route:"
)

// SopActionHTTP 一次 HTTP 请求动作：URL/Body/Headers 支持 {{input.xxx}} 占位符。
type SopActionHTTP struct {
	Method         string            `json:"method,omitempty"` // 空=GET
	URL            string            `json:"url"`
	Headers        map[string]string `json:"headers,omitempty"`
	Body           string            `json:"body,omitempty"`
	SuccessStatus  []int             `json:"success_status,omitempty"`  // 空=任意 2xx
	TimeoutSeconds int               `json:"timeout_seconds,omitempty"` // 空=30
}

// SopActionNotify 一条通知动作：站内 + 按收件人已绑定的 IM 推送。
type SopActionNotify struct {
	UserIDs []string `json:"user_ids,omitempty"` // 空=通知运行创建者
	Title   string   `json:"title"`
	Body    string   `json:"body,omitempty"`
	// Channel inapp|im|both（空=both）。
	Channel string `json:"channel,omitempty"`
}

// SopActionKBIngest 知识库写入动作：Content 非空用正文；否则读取 File 指向的文件
// （先按工作区相对路径找，再找 inputs/<本节点id>/<文件名>，即上游物化产物）。
type SopActionKBIngest struct {
	KBID    string `json:"kb_id"`
	Title   string `json:"title,omitempty"`
	Content string `json:"content,omitempty"`
	File    string `json:"file,omitempty"`
}

// SopDefaultPreviewEntry 是预览构建节点的默认入口页（相对运行工作区，out/ 会被改写到
// out/<node>/，与其它产物路径口径一致）。
const SopDefaultPreviewEntry = "out/index.html"

// ---- 常量：节点执行器（平台智能体 / 本地 CLI）----
const (
	SopExecutorPlatformAgent = "platform_agent"
	SopExecutorCLI           = "cli"
)

// ---- 常量：节点失败策略（loop 重试 / reject 打回上游 / fail 失败 / human 转人工）----
const (
	SopOnFailureLoop   = "loop"
	SopOnFailureReject = "reject"
	SopOnFailureFail   = "fail"
	SopOnFailureHuman  = "human"
)

// ---- 常量：产物校验方式（exists 文件非空 / contains 含关键词 / command 自定义命令）----
const (
	SopArtifactCheckExists   = "exists"
	SopArtifactCheckContains = "contains"
	SopArtifactCheckCommand  = "command"
)

// ---- 常量：交付物文件格式（决定扩展名，同时决定能否参与 AI 内容校验）----
const (
	SopMediaMarkdown = "text/markdown"
	SopMediaText     = "text/plain"
	SopMediaJSON     = "application/json"
	SopMediaCSV      = "text/csv"
	SopMediaHTML     = "text/html"
	SopMediaCode     = "text/x-code"
)

// SopMediaExtensions 格式 → 扩展名。智能体交付物的路径由「名称 + 格式」派生，
// 扩展名是格式的唯一定义处（前端只读展示，不在界面上让用户填）。
var SopMediaExtensions = map[string]string{
	SopMediaMarkdown: ".md",
	SopMediaText:     ".txt",
	SopMediaJSON:     ".json",
	SopMediaCSV:      ".csv",
	SopMediaHTML:     ".html",
	SopMediaCode:     ".txt",
}

// SopMediaIsText 是否为可读正文的格式：只有文本类才允许参与 AI 内容校验。
// 当前六种格式都是文本类，未登记的值（历史脏数据）一律视为不可读。
func SopMediaIsText(mediaType string) bool {
	_, ok := SopMediaExtensions[strings.TrimSpace(mediaType)]
	return ok
}

// ---- 常量：definition 默认值（与前端检查器默认、spec §16.15 一致）----
const (
	SopDefaultMaxAttempts = 3
	SopDefaultMaxReworks  = 2
	// SopDefaultLoopMaxIterations 同时作为平台智能体节点的 ReAct 迭代上限：
	// 过小会让模型在读完输入前就耗尽轮次、来不及写产物与提交结果，默认与
	// 平台智能体默认上限（20）对齐。
	SopDefaultLoopMaxIterations = 20
	SopDefaultTimeoutMinutes    = 60
	SopDefaultKBScope           = "project"
	// SopDefaultMCPServer 新节点默认只挂 Know 知识库 MCP。
	SopDefaultMCPServer = "know-kb"
	// SopMaxAcceptanceCriteria 验收标准条数上限（判据越多模型判定越发散）。
	SopMaxAcceptanceCriteria = 8
	// SopMaxAcceptanceCriterionRunes 单条验收标准长度上限。
	SopMaxAcceptanceCriterionRunes = 200
)

// SopPosition 节点在画布上的坐标。
type SopPosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// SopNodeExecutor 节点执行器配置；JSON 字段名即前后端契约。
type SopNodeExecutor struct {
	Kind         string   `json:"kind"`               // platform_agent | cli
	AgentID      string   `json:"agent_id,omitempty"` // platform_agent 时的 custom_agents id
	CLIKind      string   `json:"cli_kind,omitempty"` // cli 时：10 种之一
	Model        string   `json:"model,omitempty"`    // 空=默认·跟随凭据配置
	CredentialID string   `json:"credential_id,omitempty"`
	RoleID       *string  `json:"role_id"`            // cli 可选角色；null=仅任务书
	KBScope      string   `json:"kb_scope,omitempty"` // project | custom | all
	KBIDs        []string `json:"kb_ids,omitempty"`
}

// UnmarshalJSON 容忍模型把执行器写成字符串：AI 编排常输出 "executor":"platform_agent"
// 或直接给角色 id，形状不符会让整份草稿解析失败，这里按语义归一到结构体。
func (e *SopNodeExecutor) UnmarshalJSON(data []byte) error {
	type plain SopNodeExecutor
	var obj plain
	if err := json.Unmarshal(data, &obj); err == nil {
		*e = SopNodeExecutor(obj)
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	*e = SopNodeExecutor{}
	switch s = strings.TrimSpace(s); s {
	case SopExecutorPlatformAgent, SopExecutorCLI:
		e.Kind = s
	case "agent": // 口语化写法，等价于平台智能体
		e.Kind = SopExecutorPlatformAgent
	}
	// 其余字符串（角色名等）不猜：留空后由草稿校验提示「还没选执行角色」。
	return nil
}

// SopArtifactCheck 产物校验声明（编译为门禁命令，见 gate_commands）。
type SopArtifactCheck struct {
	Type    string `json:"type"` // exists | contains | command
	Keyword string `json:"keyword,omitempty"`
	Command string `json:"command,omitempty"`
}

// UnmarshalJSON 容忍模型把校验方式写成字符串（"exists"）：形状不符不应让整份草稿失败。
func (c *SopArtifactCheck) UnmarshalJSON(data []byte) error {
	type plain SopArtifactCheck
	var obj plain
	if err := json.Unmarshal(data, &obj); err == nil {
		*c = SopArtifactCheck(obj)
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	*c = SopArtifactCheck{Type: strings.TrimSpace(s)}
	return nil
}

// SopArtifactOutput 节点产物约定。
//
// Path 是派生字段：界面只让用户填名称与格式，路径由二者推导（扩展名由格式决定）。
// Check 为兼容字段：新模板恒为 exists（系统隐式底线），仅存量模板可能带
// contains / command，引擎照常编译执行，编辑器不再暴露。
type SopArtifactOutput struct {
	Name      string           `json:"name"`
	Path      string           `json:"path"`
	MediaType string           `json:"media_type"`
	Required  bool             `json:"required"`
	Check     SopArtifactCheck `json:"check"`
	// Judge 是否把该产物正文交给 AI 内容校验。nil=沿用旧默认（文本类且有路径即参与），
	// 显式 false 表示用户主动关掉，必须原样保留。
	Judge *bool `json:"judge,omitempty"`
}

// JudgeEnabled 判定该产物是否参与 AI 内容校验：nil 视为默认开启（文本类时），
// 显式值优先。
func (a SopArtifactOutput) JudgeEnabled() bool {
	if a.Judge != nil {
		return *a.Judge
	}
	return SopMediaIsText(a.MediaType) && strings.TrimSpace(a.Path) != ""
}

// UnmarshalJSON 容忍模型把产物写成字符串（"out/report.md"）：按路径归一，
// 名称取文件名（去掉目录与扩展名），默认要求产出。
func (a *SopArtifactOutput) UnmarshalJSON(data []byte) error {
	type plain SopArtifactOutput
	var obj plain
	if err := json.Unmarshal(data, &obj); err == nil {
		*a = SopArtifactOutput(obj)
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	path := strings.TrimSpace(s)
	*a = SopArtifactOutput{Path: path, Required: true}
	if base := path[strings.LastIndexAny(path, `/\`)+1:]; base != "" {
		if dot := strings.LastIndex(base, "."); dot > 0 {
			base = base[:dot]
		}
		a.Name = base
	}
	return nil
}

// SopNode 流程节点。
//
// 字段并非对所有类型都生效：Executor/TaskPrompt/TaskRefs/ExtraRules/Skills/MCP 只属于 agent；
// Script 属于 script 与 preview 的构建命令；ApproverHint 只属于 approval；
// ChildTemplateID 只属于 sop；PreviewEntry 只属于 preview；
// ArtifactOutputs 属于 agent/script/preview（本节点产出）与 sop（交给下一步的产物），approval 不使用。
type SopNode struct {
	ID              string              `json:"id"`
	Name            string              `json:"name"`
	Type            string              `json:"type"`             // agent | script | action | approval | sop | preview
	Executor        SopNodeExecutor     `json:"executor"`         // 仅 agent
	TaskPrompt      string              `json:"task_prompt"`      // 仅 agent
	TaskRefs        []string            `json:"task_refs"`        // 仅 agent
	ExtraRules      string              `json:"extra_rules"`      // 仅 agent
	Skills          []string            `json:"skills"`           // 仅 agent；nil=角色全部（JSON null）
	MCP             []string            `json:"mcp"`              // 仅 agent
	Action          *SopNodeAction      `json:"action,omitempty"` // 仅 action：确定性外部动作配置
	ArtifactOutputs []SopArtifactOutput `json:"artifact_outputs"` // agent/script/preview 产出；sop 交给下一步；approval/action 不使用
	GateCommands    []string            `json:"gate_commands"`    // 派生字段，AI/用户不直写
	GateExtra       string              `json:"gate_extra"`
	// AcceptanceCriteria 验收标准（仅 agent）：每条形如「报告需给出至少 3 个可执行建议」，
	// 由模型逐条判定。为空则只校验产物存在且非空，不做内容校验。
	AcceptanceCriteria []string `json:"acceptance_criteria"`
	OnFailure          string   `json:"on_failure"` // loop | reject | fail | human；approval 不设置
	RejectTo           string   `json:"reject_to"`  // reject 打回目标；approval 为默认打回目标
	// JoinPolicy 汇合策略：空/all_success（所有可达上游成功）或 none_failed_min_one_success。
	JoinPolicy        string            `json:"join_policy,omitempty"`
	MaxAttempts       int               `json:"max_attempts"`
	MaxReworks        int               `json:"max_reworks"`
	LoopMaxIterations int               `json:"loop_max_iterations"`
	CarryOver         bool              `json:"carry_over"`
	SerialGroup       string            `json:"serial_group"`
	TimeoutMinutes    int               `json:"timeout_minutes"`
	Position          SopPosition       `json:"position"`
	Script            string            `json:"script,omitempty"` // script 的正文 / preview 的构建命令
	CredentialEnv     map[string]string `json:"credential_env,omitempty"`
	ApproverHint      string            `json:"approver_hint,omitempty"` // 仅 approval：需要确认什么
	Notification      string            `json:"notification,omitempty"`
	// ApprovalTimeoutHours 0=无限等待（spec §6 默认）。
	ApprovalTimeoutHours int `json:"approval_timeout_hours,omitempty"`
	// ApprovalTimeoutAction notify（默认，提醒）| fail（自动失败）。
	ApprovalTimeoutAction string `json:"approval_timeout_action,omitempty"`
	// ApproverUserIDs 仅 approval：指定审批人（租户成员 user id）。
	// 为空=不限制处理人；配置后仅这些用户或空间管理员可审批/打回/重跑/终止。
	ApproverUserIDs []string `json:"approver_user_ids,omitempty"`
	// EscalateTo 仅 approval：超时升级通知对象（租户成员 user id）。
	// 一级升级，只通知不代批，绝不自动通过。
	EscalateTo []string `json:"escalate_to,omitempty"`
	// AutoIngest 门禁通过后产物自动入绑定 KB（T36）。
	AutoIngest bool `json:"auto_ingest,omitempty"`
	// ChildTemplateID 仅 sop：引用的子流程模板。
	ChildTemplateID string `json:"child_template_id,omitempty"`
	// PreviewEntry 仅 preview：构建完成后供评审打开的入口页（工作区相对路径）。
	// 为空时由引擎按 SopDefaultPreviewEntry 补默认。
	PreviewEntry string `json:"preview_entry,omitempty"`
	// ProducesChildItems 门禁通过后读 out/child-items.json 自动建子事项（T63）。
	ProducesChildItems bool `json:"produces_child_items,omitempty"`
	// WebSearchEnabled 仅 agent（平台智能体生效）：允许本节点联网搜索与读取网页，
	// 开启后覆盖角色的联网搜索配置；需平台已配置可用的搜索服务。
	WebSearchEnabled bool `json:"web_search_enabled,omitempty"`
}

// sopNodeListFields 是 AI 最容易把形状写错的 ID 列表字段（本应是字符串数组）。
var sopNodeListFields = []string{"skills", "mcp", "task_refs", "gate_commands", "acceptance_criteria"}

// sopNodeTextFields 是 AI 容易误写成数组/对象的正文字段（本应是字符串）。
var sopNodeTextFields = []string{"task_prompt", "extra_rules", "script", "approver_hint", "preview_entry"}

// ParseSopNodeText 把模型给的正文字段归一成字符串：兼容字符串、字符串数组与对象写法。
//
// 模型偶尔把 extra_rules/task_prompt 写成字符串数组（如 ["规则一","规则二"]），
// 默认解码会让整份草稿解析失败，这里按行合并成单段文本。
func ParseSopNodeText(data json.RawMessage) string {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		return s
	}
	var items []json.RawMessage
	if err := json.Unmarshal(data, &items); err == nil {
		parts := make([]string, 0, len(items))
		for _, item := range items {
			if part := strings.TrimSpace(ParseSopNodeText(item)); part != "" {
				parts = append(parts, part)
			}
		}
		return strings.Join(parts, "\n")
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err == nil {
		// 单条对象（如 {"rule":"..."} / {"text":"..."}）取常见正文字段。
		for _, key := range []string{"text", "content", "value", "prompt", "description", "rule", "detail"} {
			if value, ok := obj[key]; ok {
				if part := strings.TrimSpace(ParseSopNodeText(value)); part != "" {
					return part
				}
			}
		}
		return ""
	}
	return ""
}

// UnmarshalJSON 容忍模型把 ID 列表写成对象数组（如 "mcp":[{"name":"know-kb"}]）。
//
// 模型只写错一个字段形状时，默认解码会让整份流程草稿失败，前端只能看到
// 「AI 返回的内容无法解析」。这里先把这些字段摘出来归一，其余字段照常解码。
func (n *SopNode) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	lists := make(map[string][]string, len(sopNodeListFields))
	for _, key := range sopNodeListFields {
		value, ok := raw[key]
		if !ok {
			continue
		}
		lists[key] = parseSopIDList(value)
		delete(raw, key)
	}
	texts := make(map[string]string, len(sopNodeTextFields))
	for _, key := range sopNodeTextFields {
		value, ok := raw[key]
		if !ok {
			continue
		}
		// 只有非字符串形状才需要摘出来改写：字符串交给标准解码，避免不必要的语义变化。
		var probe string
		if json.Unmarshal(value, &probe) != nil {
			texts[key] = ParseSopNodeText(value)
			delete(raw, key)
		}
	}
	clean, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	// 解码到原值上：JSON 里缺失的字段保持调用方原有值，与默认解码语义一致。
	type plain SopNode
	if err := json.Unmarshal(clean, (*plain)(n)); err != nil {
		return err
	}
	for key, list := range lists {
		switch key {
		case "skills":
			n.Skills = list
		case "mcp":
			n.MCP = list
		case "task_refs":
			n.TaskRefs = list
		case "gate_commands":
			n.GateCommands = list
		case "acceptance_criteria":
			n.AcceptanceCriteria = list
		}
	}
	for key, text := range texts {
		switch key {
		case "task_prompt":
			n.TaskPrompt = text
		case "extra_rules":
			n.ExtraRules = text
		case "script":
			n.Script = text
		case "approver_hint":
			n.ApproverHint = text
		case "preview_entry":
			n.PreviewEntry = text
		}
	}
	return nil
}

// parseSopIDList 把模型给的 ID 列表归一成字符串数组，兼容这些写法：
// ["id"] / [{"id":"id"}] / [{"name":"id"}] / {"know-kb":true} / 单个字符串。
func parseSopIDList(data json.RawMessage) []string {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		return compactSopIDs([]string{s})
	}
	// 数组：元素可能是字符串、对象或嵌套数组，逐个归一。
	var items []json.RawMessage
	if err := json.Unmarshal(data, &items); err == nil {
		out := make([]string, 0, len(items))
		for _, item := range items {
			out = append(out, parseSopIDList(item)...)
		}
		return compactSopIDs(out)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return nil // 数字/布尔等形状无法识别时按空列表处理，交由草稿校验提示
	}
	// 单条记录：按常见 id 字段名取值。
	for _, key := range []string{"id", "name", "server_name", "server", "key", "value", "label", "title"} {
		value, ok := obj[key]
		if !ok {
			continue
		}
		var id string
		if err := json.Unmarshal(value, &id); err == nil {
			if ids := compactSopIDs([]string{id}); len(ids) > 0 {
				return ids
			}
		}
	}
	// 映射写法（{"know-kb":{"..."}}）：只有值不是字符串时才把键当 id，
	// 避免把 {"transport":"stdio"} 这类配置对象误读成 id。
	keys := make([]string, 0, len(obj))
	for key, value := range obj {
		var ignored string
		if json.Unmarshal(value, &ignored) == nil {
			return nil
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return compactSopIDs(keys)
}

// compactSopIDs 去空白、去空项并保持原顺序。
func compactSopIDs(in []string) []string {
	out := make([]string, 0, len(in))
	for _, id := range in {
		if id = strings.TrimSpace(id); id != "" {
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// SopEdge 节点依赖边；失败打回不建边，写 node.reject_to。
type SopEdge struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
	When   string `json:"when"` // success（依赖边）
}

// UnmarshalJSON 兼容模型用 from/to 写连线（前端 helpers 同样接受这两种写法）：
// 只认 source/target 会让这类连线解析成空两端，画布上表现为「缺连线」。
func (e *SopEdge) UnmarshalJSON(data []byte) error {
	type plain SopEdge
	var obj plain
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	var alias struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	_ = json.Unmarshal(data, &alias)
	if obj.Source == "" {
		obj.Source = strings.TrimSpace(alias.From)
	}
	if obj.Target == "" {
		obj.Target = strings.TrimSpace(alias.To)
	}
	if obj.ID == "" && obj.Source != "" && obj.Target != "" {
		obj.ID = obj.Source + "->" + obj.Target
	}
	*e = SopEdge(obj)
	return nil
}

// SopDefinition 模板定义（发布即冻结；运行时引用 revision 的快照）。
//
// JSON 字段名是全计划前/后端契约，不得改名。
type SopDefinition struct {
	Nodes               []SopNode       `json:"nodes"`
	Edges               []SopEdge       `json:"edges"`
	InputSchema         []string        `json:"input_schema"`
	InputParams         []SopInputParam `json:"input_params,omitempty"`
	OnSuccessItemStatus string          `json:"on_success_item_status"`
}

// SopTemplate 流程模板：definition 是当前草稿，发布产生不可变 revision。
type SopTemplate struct {
	ID                  string         `gorm:"primaryKey;type:varchar(36)" json:"id"`
	TenantID            uint64         `gorm:"not null" json:"tenant_id"`
	ProjectID           string         `gorm:"type:varchar(36)" json:"project_id"` // 空=全局
	Name                string         `gorm:"type:varchar(200);not null" json:"name"`
	Description         string         `gorm:"type:text" json:"description"`
	Status              string         `gorm:"type:varchar(16);default:'draft'" json:"status"`
	Version             int            `gorm:"default:1" json:"version"`
	PublishedRevisionID string         `gorm:"type:varchar(36)" json:"published_revision_id"`
	Definition          SopDefinition  `gorm:"serializer:json" json:"definition"`
	IsBuiltin           bool           `gorm:"default:false" json:"is_builtin"`
	MetricCategory      string         `gorm:"type:varchar(32)" json:"metric_category"`
	CreatedBy           string         `gorm:"type:varchar(36)" json:"created_by"`
	CreatedAt           time.Time      `json:"created_at"`
	UpdatedAt           time.Time      `json:"updated_at"`
	DeletedAt           gorm.DeletedAt `gorm:"index" json:"-"`
}

func (SopTemplate) TableName() string { return "sop_templates" }

// BeforeCreate 补主键、时间戳与草稿默认值；definition 内的集合补空切片，
// 避免 JSON 列写成 NULL 或与列默认 '{}' 不一致。
func (t *SopTemplate) BeforeCreate(_ *gorm.DB) error {
	if t.ID == "" {
		t.ID = uuid.NewString()
	}
	now := time.Now()
	if t.CreatedAt.IsZero() {
		t.CreatedAt = now
	}
	if t.UpdatedAt.IsZero() {
		t.UpdatedAt = now
	}
	if t.Status == "" {
		t.Status = SopTemplateStatusDraft
	}
	if t.Version == 0 {
		t.Version = 1
	}
	EnsureSopDefinitionSlices(&t.Definition)
	return nil
}

// SopTemplateRevision 模板发布快照：发布即冻结，永不修改或删除（spec §3.3）。
type SopTemplateRevision struct {
	ID          string        `gorm:"primaryKey;type:varchar(36)" json:"id"`
	TenantID    uint64        `gorm:"not null" json:"tenant_id"`
	TemplateID  string        `gorm:"type:varchar(36);not null" json:"template_id"`
	Revision    int           `gorm:"not null" json:"revision"`
	Definition  SopDefinition `gorm:"serializer:json" json:"definition"`
	PublishedBy string        `gorm:"type:varchar(36)" json:"published_by"`
	CreatedAt   time.Time     `json:"created_at"`
}

func (SopTemplateRevision) TableName() string { return "sop_template_revisions" }

func (r *SopTemplateRevision) BeforeCreate(_ *gorm.DB) error {
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Now()
	}
	EnsureSopDefinitionSlices(&r.Definition)
	return nil
}

// EnsureSopDefinitionSlices 把 definition 里的集合 nil 补成空切片，
// 让落库 JSON 恒为数组而非 null（读回后前端无需判空）。
func EnsureSopDefinitionSlices(def *SopDefinition) {
	if def.Nodes == nil {
		def.Nodes = []SopNode{}
	}
	if def.Edges == nil {
		def.Edges = []SopEdge{}
	}
	if def.InputSchema == nil {
		def.InputSchema = []string{}
	}
	if def.InputParams == nil {
		def.InputParams = []SopInputParam{}
	}
}

// NormalizeSopDefinition 逐节点补默认值，只补零值、不覆盖显式配置。
//
// carry_over 没有「未设置」的表达位（bool 零值即 false，而 serializer 往返会丢掉
// 额外的 set 标记），因此只在「整个节点看起来还是新建态」（失败策略与三项次数预算
// 全为零）时置 true；一旦节点带任何显式预算（前端/AI 新建节点恒带 3/2/3/60），
// 显式的 carry_over=false 就被保留。Normalize 对同一节点幂等。
func NormalizeSopDefinition(def *SopDefinition) {
	if def == nil {
		return
	}
	for i := range def.Nodes {
		n := &def.Nodes[i]
		isFreshNode := n.OnFailure == "" && n.MaxAttempts == 0 && n.MaxReworks == 0 &&
			n.LoopMaxIterations == 0 && n.TimeoutMinutes == 0

		if n.MaxAttempts == 0 {
			n.MaxAttempts = SopDefaultMaxAttempts
		}
		if n.MaxReworks == 0 {
			n.MaxReworks = SopDefaultMaxReworks
		}
		if n.LoopMaxIterations == 0 {
			n.LoopMaxIterations = SopDefaultLoopMaxIterations
		}
		if n.TimeoutMinutes == 0 {
			n.TimeoutMinutes = SopDefaultTimeoutMinutes
		}
		// 人工关口不预置失败策略：通过/打回/终止由确认人当场决定。
		if n.OnFailure == "" && n.Type != SopNodeTypeApproval {
			n.OnFailure = SopOnFailureLoop
		}
		// MCP：仅智能体默认挂 know-kb；nil=未设置→补默认，显式空数组=用户全取消，必须保留。
		if n.MCP == nil && (n.Type == "" || n.Type == SopNodeTypeAgent) {
			n.MCP = []string{SopDefaultMCPServer}
		}
		// 预览构建：入口页是这一类型的必填约定，未声明产物时按入口页补一条 exists 校验，
		// 让「构建成功但没产出页面」在门禁上直接暴露。
		if n.Type == SopNodeTypePreview {
			if strings.TrimSpace(n.PreviewEntry) == "" {
				n.PreviewEntry = SopDefaultPreviewEntry
			}
			if len(n.ArtifactOutputs) == 0 {
				n.ArtifactOutputs = []SopArtifactOutput{{
					Name:      "预览入口",
					Path:      strings.TrimSpace(n.PreviewEntry),
					MediaType: "text/html",
					Required:  true,
					Check:     SopArtifactCheck{Type: SopArtifactCheckExists},
				}}
			}
		}
		if n.Executor.KBScope == "" {
			n.Executor.KBScope = SopDefaultKBScope
		}
		for j := range n.ArtifactOutputs {
			if n.ArtifactOutputs[j].Check.Type == "" {
				n.ArtifactOutputs[j].Check.Type = SopArtifactCheckExists
			}
		}
		// 验收标准只属于智能体节点；其余类型清空，避免脏数据被误判。
		if n.Type != SopNodeTypeAgent && len(n.AcceptanceCriteria) > 0 {
			n.AcceptanceCriteria = nil
		}
		// 联网搜索只属于智能体节点；其余类型强制关闭，避免无意义脏数据。
		if n.Type != "" && n.Type != SopNodeTypeAgent {
			n.WebSearchEnabled = false
		}
		if n.AcceptanceCriteria == nil {
			n.AcceptanceCriteria = []string{}
		}
		if isFreshNode {
			n.CarryOver = true
		}
	}
	// 连线 id 必须唯一：同一对上下游允许并存多条条件边（如 route:feasible 与 default），
	// 只按 source->target 命名会撞 id，前端画布会合并同 id 边，选中/编辑/删除也会串线。
	usedEdgeIDs := make(map[string]bool, len(def.Edges))
	for i := range def.Edges {
		e := &def.Edges[i]
		base := strings.TrimSpace(e.ID)
		if base == "" && e.Source != "" && e.Target != "" {
			base = e.Source + "->" + e.Target
		}
		if base == "" {
			base = fmt.Sprintf("edge-%d", i+1)
		}
		id := base
		for n := 2; usedEdgeIDs[id]; n++ {
			id = fmt.Sprintf("%s#%d", base, n)
		}
		usedEdgeIDs[id] = true
		e.ID = id
	}
}
