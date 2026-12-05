// ai_runner.go 是 AI 助手背后真正的问答执行器：把一次 Ask 翻译成一次 AgentQA 调用，
// 复用 Know 现有的智能体运行时（技能/知识库/MCP/模型），不另造一套。
//
// 会话口径与平台执行器一致：会话描述带 SOPSessionMarker，首页对话列表会隐藏它们；
// 追问复用同一会话（SessionID 非空时不新建）。
package sop

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
)

// QADeps 是问答执行器的外部依赖（真实实现都是会话/消息服务）。
type QADeps struct {
	Sessions interface {
		CreateSession(ctx context.Context, session *types.Session) (*types.Session, error)
		GetSessionByID(ctx context.Context, tenantID uint64, id string) (*types.Session, error)
	}
	Messages interface {
		CreateMessage(ctx context.Context, message *types.Message) (*types.Message, error)
		UpdateMessage(ctx context.Context, message *types.Message) error
	}
	QA interface {
		AgentQA(ctx context.Context, req *types.QARequest, bus *event.EventBus) error
	}
	// Role 提供技能/MCP 等基础配置（可 nil：用空配置，仅用提示词）。
	Role *types.CustomAgent
	// Agents 按 id + 租户取用户选中的智能体；未注入时忽略 AIRequest.AgentID。
	Agents AgentProvider
	// Prompts 解析智能体的 system_prompt_id 模板引用；可 nil。
	Prompts PromptResolver
	// Models 给没有配置模型的内置助手挑工作区默认聊天模型。
	//
	// 助手的角色对象是合成的，不带 model_id，也不属于 AgentQA 认可的内置角色，
	// 拿不到「工作区模型回退」；不在这里补上，AgentQA 会以「未配置模型」直接失败。
	Models interface {
		ListModels(ctx context.Context) ([]*types.Model, error)
	}
}

// AgentProvider 按 id 取智能体（租户取自 ctx，内置智能体由实现自行回退）。
type AgentProvider interface {
	GetAgentByID(ctx context.Context, id string) (*types.CustomAgent, error)
}

// PromptResolver 解析智能体的系统提示（含 system_prompt_id 模板引用）。
type PromptResolver interface {
	ResolveCustomAgentPrompts(agent *types.CustomAgent) (system, context string)
}

// QARunner 基于 AgentQA 的 AI 助手执行器。
type QARunner struct{ deps QADeps }

// NewQARunner 构造执行器。
func NewQARunner(deps QADeps) *QARunner { return &QARunner{deps: deps} }

// Ask 跑一次问答并返回最终正文与会话 id。
//
// 无人值守（RunModeUnattended）：助手不弹提问卡片——它只需要一次成文的回答；
// 需要追问时把问题写进正文，由前端转成澄清项或多轮对话。
func (r *QARunner) Ask(ctx context.Context, req AIRequest) (string, string, error) {
	return r.ask(ctx, req, nil)
}

// AskStream 与 Ask 语义一致，只是把回答增量实时回调给调用方（onDelta 可为 nil）。
//
// 应用场景：事项 AI 分析允许用户边看边随时停止，停止时已生成的部分要保留。
func (r *QARunner) AskStream(
	ctx context.Context, req AIRequest, onDelta func(StreamDelta),
) (string, string, error) {
	return r.ask(ctx, req, onDelta)
}

// ask 是 Ask / AskStream 的共同实现；onDelta 为 nil 时退化为纯阻塞收集。
func (r *QARunner) ask(
	ctx context.Context, req AIRequest, onDelta func(StreamDelta),
) (string, string, error) {
	if r == nil || r.deps.QA == nil || r.deps.Sessions == nil || r.deps.Messages == nil {
		return "", "", errors.New("AI 助手未就绪：问答服务未注入")
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return "", "", errors.New("AI 助手的输入为空")
	}
	agent, err := r.agent(ctx, req)
	if err != nil {
		return "", "", err
	}
	// 没有可用聊天模型时直接给出可执行的提示，而不是让 AgentQA 抛内部错误、
	// 前端只看到一句笼统的 500。
	if strings.TrimSpace(agent.Config.ModelID) == "" {
		return "", "", ErrSopAINoModel
	}
	session, err := r.session(ctx, req)
	if err != nil {
		return "", "", err
	}
	now := time.Now()
	userMsg, err := r.deps.Messages.CreateMessage(ctx, &types.Message{
		SessionID: session.ID, Role: "user", Content: req.Prompt,
		IsCompleted: true, CreatedAt: now, Channel: types.ChannelWeb,
	})
	if err != nil {
		return "", "", fmt.Errorf("记录助手输入失败：%w", err)
	}
	answerMsg, err := r.deps.Messages.CreateMessage(ctx, &types.Message{
		SessionID: session.ID, Role: "assistant", CreatedAt: now, Channel: types.ChannelWeb,
	})
	if err != nil {
		return "", "", fmt.Errorf("记录助手输出失败：%w", err)
	}

	bus := event.NewEventBus()
	var (
		mu  sync.Mutex
		out strings.Builder
	)
	bus.On(event.EventAgentFinalAnswer, func(_ context.Context, evt event.Event) error {
		if data, ok := evt.Data.(event.AgentFinalAnswerData); ok && data.Content != "" {
			mu.Lock()
			out.WriteString(data.Content)
			mu.Unlock()
			// 实时增量：停止分析时前端已渲染的内容要能保留，所以逐块回调。
			if onDelta != nil && !data.Done {
				onDelta(StreamDelta{Content: data.Content})
			}
		}
		return nil
	})
	bus.On(event.EventAgentComplete, func(_ context.Context, evt event.Event) error {
		data, ok := evt.Data.(event.AgentCompleteData)
		if !ok {
			return nil
		}
		mu.Lock()
		if out.Len() == 0 && data.FinalAnswer != "" {
			out.WriteString(data.FinalAnswer)
		}
		mu.Unlock()
		return nil
	})

	qaReq := &types.QARequest{
		Session:            session,
		Query:              req.Prompt,
		AssistantMessageID: answerMsg.ID,
		UserMessageID:      userMsg.ID,
		CustomAgent:        agent,
		Mode:               types.RunModeUnattended,
		RunNote: "这是 SOP 工作台的 AI 助手请求：一次成文回答，不要向用户弹出提问卡片；" +
			"需要更多信息时把问题写进正文。",
	}
	if err := r.deps.QA.AgentQA(ctx, qaReq, bus); err != nil {
		return "", session.ID, err
	}
	mu.Lock()
	text := strings.TrimSpace(out.String())
	mu.Unlock()

	answerMsg.Content = text
	answerMsg.IsCompleted = true
	answerMsg.UpdatedAt = time.Now()
	if saveErr := r.deps.Messages.UpdateMessage(context.WithoutCancel(ctx), answerMsg); saveErr != nil && text != "" {
		// 正文已拿到，落库失败只影响历史回看，不当作回答失败。
		_ = saveErr
	}
	return text, session.ID, nil
}

// session 复用或新建 SOP 助手会话。
func (r *QARunner) session(ctx context.Context, req AIRequest) (*types.Session, error) {
	if id := strings.TrimSpace(req.SessionID); id != "" {
		session, err := r.deps.Sessions.GetSessionByID(ctx, req.TenantID, id)
		if err != nil || session == nil {
			return nil, fmt.Errorf("复用助手会话失败：%w", err)
		}
		return session, nil
	}
	created, err := r.deps.Sessions.CreateSession(ctx, &types.Session{
		Title:       firstNonEmptyStr(req.SessionTitle, "SOP 助手"),
		Description: strings.TrimSpace(types.SOPSessionMarker + "ai " + req.SessionLabel),
		TenantID:    req.TenantID,
	})
	if err != nil {
		return nil, fmt.Errorf("创建助手会话失败：%w", err)
	}
	if created == nil {
		return nil, errors.New("创建助手会话失败：会话服务没有返回会话")
	}
	return created, nil
}

// aiAgent 组装一次问答用的角色配置。
//
// 提示词按「助手基线 → 智能体自身提示词 → 本次任务的输出契约」顺序拼接：
// 越靠后越具体，模型才会按拆解卡的 JSON 契约输出，而不是照智能体的自由问答风格。
//
// 角色对象深拷贝后再改：同一角色可能被并行请求共用，就地改写会让约束串台。
func aiAgent(system string, base *types.CustomAgent) *types.CustomAgent {
	var clone types.CustomAgent
	if base != nil {
		clone = *base
	}
	parts := []string{"你是 SOP 工作台的 AI 助手，回答简洁、对事不对人，直接给结论与要点。"}
	if own := strings.TrimSpace(clone.Config.SystemPrompt); own != "" {
		parts = append(parts, own)
	}
	if s := strings.TrimSpace(system); s != "" {
		parts = append(parts, s)
	}
	clone.Config.SystemPrompt = strings.Join(parts, "\n\n")
	return &clone
}

// agent 组装本次请求的角色：助手不检索、不挂工具，模型缺省时取工作区默认。
//
// 用户选了智能体时，只借用它的系统提示词、模型与生成参数（温度 / 上限 / 思考），
// 知识库、MCP、技能、工具、沙箱一律不继承——后台助手不该因为选了某个智能体
// 就突然具备改数据的能力。
//
// AgentQA 要求 CustomAgent.Config.ModelID 有值（只有两个内建角色能走工作区回退），
// 而这里合成的是无角色来源的对象，所以模型必须由本函数显式补齐。
func (r *QARunner) agent(ctx context.Context, req AIRequest) (*types.CustomAgent, error) {
	base, err := r.pickBaseAgent(ctx, req)
	if err != nil {
		return nil, err
	}
	role := aiAgent(req.System, base)
	if role.ID == "" {
		role.ID = "sop-ai-assistant"
	}
	if role.TenantID == 0 {
		role.TenantID = req.TenantID
	}
	role.IsBuiltin = false
	// 助手只输出文字：不检索知识库，也就不会被要求配重排模型。
	role.Config.KBSelectionMode = "none"
	role.Config.MCPSelectionMode = "none"
	role.Config.SkillsSelectionMode = "none"
	role.Config.AllowedTools = []string{}
	// 即使将来放开工具，也不该让后台助手改动任何数据。
	role.Config.AccessLevel = types.AssistantAccessReadOnly
	if strings.TrimSpace(role.Config.ModelID) == "" {
		role.Config.ModelID = r.defaultChatModelID(ctx)
	}
	return role, nil
}

// pickBaseAgent 选本次问答的角色来源：请求指定了智能体就先校验它可用，
// 否则回落到容器注入的固定角色（通常为 nil = 只用助手提示词）。
func (r *QARunner) pickBaseAgent(ctx context.Context, req AIRequest) (*types.CustomAgent, error) {
	agentID := strings.TrimSpace(req.AgentID)
	if agentID == "" {
		return r.deps.Role, nil
	}
	if r.deps.Agents == nil {
		return nil, ErrSopAIAgentUnavailable
	}
	agent, err := r.deps.Agents.GetAgentByID(ctx, agentID)
	if err != nil || agent == nil {
		// 已删除 / 跨租户 / 不存在：给一句能照做的提示，而不是内部错误。
		return nil, ErrSopAIAgentUnavailable
	}
	// 深拷贝：解析提示词会就地改写 Config，不能污染被并行请求共用的事实对象。
	clone := *agent
	if r.deps.Prompts != nil {
		if system, _ := r.deps.Prompts.ResolveCustomAgentPrompts(&clone); strings.TrimSpace(system) != "" {
			clone.Config.SystemPrompt = system
		}
	}
	return &clone, nil
}

// defaultChatModelID 挑工作区默认聊天模型；没有可用模型时返回空，
// 由调用方给出「去配置模型」的白话提示。
func (r *QARunner) defaultChatModelID(ctx context.Context) string {
	if r.deps.Models == nil {
		return ""
	}
	models, err := r.deps.Models.ListModels(ctx)
	if err != nil {
		return ""
	}
	if model := types.PickChatModel(models, ""); model != nil {
		return model.ID
	}
	return ""
}
