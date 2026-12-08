// sop.go 是智能体侧的 SOP 工具组：列项目 / 列已发布模板 / 建事项 / 发起运行 /
// 看运行 / 列运行。
//
// 三条口径：
//   - 窄依赖：工具只认本文件里的 SOPAssistant 接口与摘要结构体，不 import
//     internal/application/service/sop（适配器在 container 组装，见 Task 6），
//     这样工具的测试不必拉起整套 SOP 服务与 sqlite；
//   - 身份来自 ctx：租户与用户一律取 types.CallerFromContext，工具参数里没有
//     也永远不会有 tenant/user 字段——模型写不出「以别人身份建事项」；
//   - 确认闸门：sop_start_run 必须带 confirmed:true 才真正发起运行，这是服务端
//     侧的兜底（模型被提示词要求先向用户确认，但提示词不是保证）。
package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// SOP 工具名常量。放在本文件而非 definitions.go，避免与后续任务的定义表冲突。
const (
	ToolSOPListProjects  = "sop_list_projects"
	ToolSOPListTemplates = "sop_list_templates"
	ToolSOPCreateItem    = "sop_create_item"
	ToolSOPStartRun      = "sop_start_run"
	ToolSOPGetRun        = "sop_get_run"
	ToolSOPListRuns      = "sop_list_runs"
)

// 列运行的条数口径与 sop.Assistant 保持一致（默认 20，上限 100）。
const (
	sopRunLimitDefault = 20
	sopRunLimitMax     = 100
)

// sopStartRunTTL 是同一 (租户, 事项, 模板) 发起运行的进程内去重窗口。
const sopStartRunTTL = 60 * time.Second

// sopStartDedupe 是 sop_start_run 的短期去重表：key=(租户,事项,模板)，value=过期时间。
// 进程内即可：Lite 无 redis，且 60 秒窗口内跨进程重复发起的兜底在 SOP 服务侧。
var sopStartDedupe sync.Map

// SOPAssistant 是工具组对 SOP 业务层的窄契约（真实实现 = *sop.Assistant 的适配器）。
//
// 有意使用本包的摘要结构体，而不是 *types.SopItem / *types.SopRun：工具只需要
// 模型能读的字段，返回完整实体只会把项目/模板的字段图拖进工具层。
type SOPAssistant interface {
	ListProjects(ctx context.Context, tenantID uint64) ([]SOPProject, error)
	ListTemplates(ctx context.Context, tenantID uint64, projectID string) ([]SOPTemplate, error)
	CreateItem(
		ctx context.Context, tenantID uint64, userID, projectID, title, description, priority string,
	) (itemID, no string, err error)
	StartRun(ctx context.Context, tenantID uint64, userID, templateID, itemID string) (runID, status string, err error)
	GetRun(ctx context.Context, tenantID uint64, runID string) (SOPRunView, error)
	ListRuns(
		ctx context.Context, tenantID uint64, projectID, itemID, status string, limit int,
	) ([]SOPRunBrief, error)
}

// SOPProject 是项目的工具侧摘要。
type SOPProject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Code string `json:"code"`
}

// SOPTemplate 是模板的工具侧摘要（只含已发布模板）。
type SOPTemplate struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ProjectID string `json:"project_id"`
}

// SOPNode 是运行里单个节点的状态快照。
type SOPNode struct {
	NodeID string `json:"node_id"`
	Status string `json:"status"`
}

// SOPRunView 是运行详情的工具侧视图：状态 + 节点状态 + 产物条数。
type SOPRunView struct {
	ID        string    `json:"id"`
	Status    string    `json:"status"`
	Nodes     []SOPNode `json:"nodes"`
	Artifacts int       `json:"artifacts"`
}

// SOPRunBrief 是运行列表的一行摘要。
type SOPRunBrief struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	ItemID     string `json:"item_id"`
	TemplateID string `json:"template_id"`
}

// sopRequiresSignedInUser 是缺身份时的统一答复：绑定用户之外的调用方（API Key、
// 嵌入访客、IM 未绑定、系统合成用户）没有可归属的主体，不能建事项或发起运行。
const sopRequiresSignedInUser = "this action requires a signed-in user"

// sopRunner 是一个工具的具体动作；身份已由 Execute 校验并解出。
type sopRunner func(
	ctx context.Context, assistant SOPAssistant, caller types.Caller, raw json.RawMessage,
) (*types.ToolResult, error)

// SOPTool 是 SOP 工具组的统一外壳：名字/描述/参数模式来自 BaseTool，
// 行为来自各自的 sopRunner。
type SOPTool struct {
	BaseTool
	assistant SOPAssistant
	run       sopRunner
}

// NewSOPTools 构造 SOP 工具组的六个工具（顺序与 definitions 一致）。
func NewSOPTools(a SOPAssistant) []types.Tool {
	return []types.Tool{
		&SOPTool{BaseTool: sopListProjectsTool, assistant: a, run: runSOPListProjects},
		&SOPTool{BaseTool: sopListTemplatesTool, assistant: a, run: runSOPListTemplates},
		&SOPTool{BaseTool: sopCreateItemTool, assistant: a, run: runSOPCreateItem},
		&SOPTool{BaseTool: sopStartRunTool, assistant: a, run: runSOPStartRun},
		&SOPTool{BaseTool: sopGetRunTool, assistant: a, run: runSOPGetRun},
		&SOPTool{BaseTool: sopListRunsTool, assistant: a, run: runSOPListRuns},
	}
}

// sopAssistantUnavailable 是依赖缺失时的答复：装配漏了适配器时模型得到可读的失败，
// 而不是一次空指针 panic 把整个请求打崩。
const sopAssistantUnavailable = "SOP assistant is not available"

// Execute 校验身份后把调用交给对应动作。
func (t *SOPTool) Execute(ctx context.Context, args json.RawMessage) (*types.ToolResult, error) {
	if t.assistant == nil {
		return sopFailure(sopAssistantUnavailable), nil
	}
	caller := types.CallerFromContext(ctx)
	if caller.TenantID == 0 || strings.TrimSpace(caller.UserID) == "" ||
		types.IsSyntheticUserID(caller.UserID) {
		return sopFailure(sopRequiresSignedInUser), nil
	}
	return t.run(ctx, t.assistant, caller, args)
}

// ---- 工具定义 ----

var sopListProjectsTool = BaseTool{
	name: ToolSOPListProjects,
	description: "List the SOP projects in this workspace. Each entry carries the project_id that the other " +
		"sop_ tools accept.",
	schema: json.RawMessage(`{
  "type": "object",
  "properties": {}
}`),
}

var sopListTemplatesTool = BaseTool{
	name: ToolSOPListTemplates,
	description: "List SOP workflow templates available to this workspace, including the ones bound to a " +
		"project. Published templates can start runs.",
	schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "project_id": {
      "type": "string",
      "description": "Restrict to one project; omit for the whole workspace"
    }
  }
}`),
}

var sopCreateItemTool = BaseTool{
	name: ToolSOPCreateItem,
	description: "Create a work item in an SOP project. Returns the new item_id and its display number; " +
		"the item starts in the backlog.",
	schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "project_id": {
      "type": "string",
      "description": "Project id from sop_list_projects",
      "minLength": 1
    },
    "title": {
      "type": "string",
      "description": "Short title of the work item",
      "minLength": 1
    },
    "description": {
      "type": "string",
      "description": "Optional longer description of what has to be delivered"
    },
    "priority": {
      "type": "string",
      "description": "Optional priority (P0-P3); defaults to the project default"
    }
  },
  "required": ["project_id", "title"]
}`),
}

var sopStartRunTool = BaseTool{
	name: ToolSOPStartRun,
	description: "Start a SOP run from a published template, optionally attached to a work item. Only call " +
		"this after asking the user and getting an explicit yes; that call must pass confirmed:true. " +
		"Without confirmed:true the run is not started. The run executes asynchronously; poll sop_get_run " +
		"for progress.",
	schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "template_id": {
      "type": "string",
      "description": "Published template id from sop_list_templates",
      "minLength": 1
    },
    "item_id": {
      "type": "string",
      "description": "Optional work item id the run belongs to"
    },
    "confirmed": {
      "type": "boolean",
      "description": "Set to true only after the user has explicitly agreed to starting this run"
    }
  },
  "required": ["template_id"]
}`),
}

var sopGetRunTool = BaseTool{
	name:        ToolSOPGetRun,
	description: "Read one SOP run: overall status, per-node progress and the number of artifacts.",
	schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "run_id": {
      "type": "string",
      "description": "Run id",
      "minLength": 1
    }
  },
  "required": ["run_id"]
}`),
}

var sopListRunsTool = BaseTool{
	name: ToolSOPListRuns,
	description: "List SOP runs, newest first. Filter by project, item or status to find the run a request " +
		"refers to.",
	schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "project_id": {
      "type": "string",
      "description": "Only runs of this project"
    },
    "item_id": {
      "type": "string",
      "description": "Only runs of this work item"
    },
    "status": {
      "type": "string",
      "description": "queued|running|waiting|succeeded|failed|cancelled|paused"
    },
    "limit": {
      "type": "integer",
      "description": "Maximum runs to return (default 20, max 100)",
      "minimum": 1,
      "maximum": 100
    }
  }
}`),
}

// ---- 参数结构 ----

type sopListTemplatesArgs struct {
	ProjectID string `json:"project_id"`
}

type sopCreateItemArgs struct {
	ProjectID   string `json:"project_id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Priority    string `json:"priority"`
}

type sopStartRunArgs struct {
	TemplateID string `json:"template_id"`
	ItemID     string `json:"item_id"`
	Confirmed  bool   `json:"confirmed"`
}

type sopGetRunArgs struct {
	RunID string `json:"run_id"`
}

type sopListRunsArgs struct {
	ProjectID string `json:"project_id"`
	ItemID    string `json:"item_id"`
	Status    string `json:"status"`
	Limit     int    `json:"limit"`
}

// ---- 动作 ----

func runSOPListProjects(
	ctx context.Context, a SOPAssistant, caller types.Caller, _ json.RawMessage,
) (*types.ToolResult, error) {
	projects, err := a.ListProjects(ctx, caller.TenantID)
	if err != nil {
		return sopFailure(fmt.Sprintf("list SOP projects: %v", err)), nil
	}
	if projects == nil {
		projects = []SOPProject{}
	}
	return sopJSON(map[string]any{"projects": projects}), nil
}

func runSOPListTemplates(
	ctx context.Context, a SOPAssistant, caller types.Caller, raw json.RawMessage,
) (*types.ToolResult, error) {
	var args sopListTemplatesArgs
	if err := sopDecodeArgs(raw, &args); err != nil {
		return sopFailure("invalid arguments: " + err.Error()), nil
	}
	templates, err := a.ListTemplates(ctx, caller.TenantID, strings.TrimSpace(args.ProjectID))
	if err != nil {
		return sopFailure(fmt.Sprintf("list SOP templates: %v", err)), nil
	}
	if templates == nil {
		templates = []SOPTemplate{}
	}
	return sopJSON(map[string]any{"templates": templates}), nil
}

func runSOPCreateItem(
	ctx context.Context, a SOPAssistant, caller types.Caller, raw json.RawMessage,
) (*types.ToolResult, error) {
	var args sopCreateItemArgs
	if err := sopDecodeArgs(raw, &args); err != nil {
		return sopFailure("invalid arguments: " + err.Error()), nil
	}
	projectID := strings.TrimSpace(args.ProjectID)
	title := strings.TrimSpace(args.Title)
	if projectID == "" {
		return sopFailure("project_id is required"), nil
	}
	if title == "" {
		return sopFailure("title is required"), nil
	}
	itemID, no, err := a.CreateItem(ctx, caller.TenantID, caller.UserID, projectID, title,
		strings.TrimSpace(args.Description), strings.TrimSpace(args.Priority))
	if err != nil {
		return sopFailure(fmt.Sprintf("create SOP item: %v", err)), nil
	}
	return sopJSON(map[string]any{"item_id": itemID, "no": no}), nil
}

func runSOPStartRun(
	ctx context.Context, a SOPAssistant, caller types.Caller, raw json.RawMessage,
) (*types.ToolResult, error) {
	var args sopStartRunArgs
	if err := sopDecodeArgs(raw, &args); err != nil {
		return sopFailure("invalid arguments: " + err.Error()), nil
	}
	templateID := strings.TrimSpace(args.TemplateID)
	if templateID == "" {
		return sopFailure("template_id is required"), nil
	}
	// 服务端确认闸门：没有 confirmed:true 就绝不发起运行，避免模型自作主张。
	if !args.Confirmed {
		return sopFailure(
			"Please confirm with the user before starting a run (call again with confirmed:true)."), nil
	}
	// 短期幂等：同一 (租户, 事项, 模板) 在 60 秒内的第二次 confirmed 视为重复提交
	// （模型重试 / 用户连点 / IM 上重复的「好」），不再发起第二个运行。进程内去重，
	// 不引入 redis：Lite 无 redis，跨进程兜底在 SOP 服务侧。
	itemID := strings.TrimSpace(args.ItemID)
	dedupeKey := fmt.Sprintf("sop:start:%d:%s:%s", caller.TenantID, itemID, templateID)
	now := time.Now()
	if exp, ok := sopStartDedupe.Load(dedupeKey); ok {
		if until, _ := exp.(time.Time); now.Before(until) {
			return sopFailure("这次发起刚刚已经提交，请稍候再试（60 秒内同一事项+模板只发起一次）。"), nil
		}
	}
	sopStartDedupe.Store(dedupeKey, now.Add(sopStartRunTTL))

	runID, status, err := a.StartRun(ctx, caller.TenantID, caller.UserID, templateID, itemID)
	if err != nil {
		// 发起失败就释放去重键，让用户能立刻重试。
		sopStartDedupe.Delete(dedupeKey)
		return sopFailure(fmt.Sprintf("start SOP run: %v", err)), nil
	}
	return sopJSON(map[string]any{"run_id": runID, "status": status}), nil
}

func runSOPGetRun(
	ctx context.Context, a SOPAssistant, caller types.Caller, raw json.RawMessage,
) (*types.ToolResult, error) {
	var args sopGetRunArgs
	if err := sopDecodeArgs(raw, &args); err != nil {
		return sopFailure("invalid arguments: " + err.Error()), nil
	}
	runID := strings.TrimSpace(args.RunID)
	if runID == "" {
		return sopFailure("run_id is required"), nil
	}
	view, err := a.GetRun(ctx, caller.TenantID, runID)
	if err != nil {
		return sopFailure(fmt.Sprintf("read SOP run: %v", err)), nil
	}
	if view.Nodes == nil {
		view.Nodes = []SOPNode{}
	}
	return sopJSON(view), nil
}

func runSOPListRuns(
	ctx context.Context, a SOPAssistant, caller types.Caller, raw json.RawMessage,
) (*types.ToolResult, error) {
	var args sopListRunsArgs
	if err := sopDecodeArgs(raw, &args); err != nil {
		return sopFailure("invalid arguments: " + err.Error()), nil
	}
	limit := args.Limit
	if limit <= 0 {
		limit = sopRunLimitDefault
	}
	if limit > sopRunLimitMax {
		limit = sopRunLimitMax
	}
	runs, err := a.ListRuns(ctx, caller.TenantID, strings.TrimSpace(args.ProjectID),
		strings.TrimSpace(args.ItemID), strings.TrimSpace(args.Status), limit)
	if err != nil {
		return sopFailure(fmt.Sprintf("list SOP runs: %v", err)), nil
	}
	if runs == nil {
		runs = []SOPRunBrief{}
	}
	return sopJSON(map[string]any{"runs": runs}), nil
}

// sopDecodeArgs 解参数；空参数按 {} 处理（无参工具与模型省略入参是同一件事）。
func sopDecodeArgs(raw json.RawMessage, out any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		trimmed = json.RawMessage(`{}`)
	}
	return json.Unmarshal(trimmed, out)
}

// sopJSON 把结果编码成模型可读的 JSON 输出。
func sopJSON(v any) *types.ToolResult {
	encoded, err := json.Marshal(v)
	if err != nil {
		return sopFailure("encode SOP result: " + err.Error())
	}
	return &types.ToolResult{Success: true, Output: string(encoded)}
}

// sopFailure 构造一次失败的工具结果（不返回 error：这是模型该读懂的答复）。
func sopFailure(msg string) *types.ToolResult {
	return &types.ToolResult{Success: false, Error: msg}
}
