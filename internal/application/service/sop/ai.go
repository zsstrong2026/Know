// ai.go 是 SOP 的 AI 助手能力：事项拆解、事项分析会话、澄清生成、流程/节点编排。
//
// 三条硬口径：
//   - 草稿-only：AI 产出永远不落库。编排只返回定义草稿，「应用」由前端逐条确认后
//     走 PUT 保存——让模型直接改线上流程是事故来源，不是效率；
//   - 清单校验：节点编排里出现的 agent/cli/model/skill/mcp 必须在当前可用清单内，
//     不在就跳过并附白话原因（模型编造 id 是常态）；
//   - 派生化字段不接收：gate_commands 一律按定义重算，AI 写了也覆盖。
package sop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/service/sop/engine"
	"github.com/Tencent/WeKnora/internal/application/service/sop/executor"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// 编排模式。
const (
	OrchestrateModeFlow = "flow"
	OrchestrateModeNode = "node"
)

// AI 层的业务错误。
var (
	ErrSopAIModeInvalid   = errors.New("模式只能是 flow 或 node")
	ErrSopAIOutputInvalid = errors.New("AI 返回的内容无法解析")
	// ErrSopAINoModel 工作区没有任何可用聊天模型：提示去配置，而不是重试。
	ErrSopAINoModel = errors.New("工作区还没有配置聊天模型：请先在「模型管理」里设置默认模型，再让助手拆解")
	// ErrSopAIAgentUnavailable 选中的智能体已删除或不属于当前空间：让用户重选。
	ErrSopAIAgentUnavailable = errors.New("所选智能体不可用（可能已被删除或不属于当前空间），请重新选择或改用默认智能体")
)

// Runner 是 AI 能力的执行依赖（真实实现 = AgentQA + 会话/消息服务，T26 接线）。
//
// 只声明一个方法：一次问答拿最终文本（流式直播由底层事件总线负责）。
type Runner interface {
	// Ask 跑一次问答并返回最终正文；sessionID 非空时复用该会话。
	Ask(ctx context.Context, req AIRequest) (text string, sessionID string, err error)
}

// StreamDelta 流式回答的一帧增量。
type StreamDelta struct {
	Content string
}

// StreamingRunner 是可选能力：支持逐块回调回答正文的执行器。
//
// 只有「事项分析」需要边生成边展示（用户可随时停止）；其余助手能力
// （拆解/澄清/编排）仍走阻塞式 Ask，不必实现该接口。
type StreamingRunner interface {
	AskStream(ctx context.Context, req AIRequest, onDelta func(StreamDelta)) (text string, sessionID string, err error)
}

// AIRequest 一次 AI 助手的问答请求。
type AIRequest struct {
	TenantID  uint64
	SessionID string // 复用会话（追问/多轮编排）
	System    string // 额外的角色约束
	Prompt    string
	// AgentID 指定本次使用的智能体；空表示用工作区默认模型与助手基础提示词。
	AgentID string
	// SessionLabel 新建会话时追加在描述里的归属标记（如 item=<事项 id>）：
	// 事项详情要按事项把分析会话列出来，没有标记就只能靠标题猜。
	SessionLabel string
	// SessionTitle 新建会话的标题；空=通用「SOP 助手」。
	SessionTitle string
}

// AIService AI 助手能力集合。
type AIService struct {
	runner Runner
	items  ItemServiceAPI
	// itemsWrite 回写事项字段（分析结论落 domain_data）；未注入时跳过回写。
	itemsWrite ItemWriteAPI
	extras     interface {
		AddClarification(ctx context.Context, c *types.SopItemClarification) error
	}
	// templates 供模板匹配读取已发布模板；未注入时匹配返回空库结论。
	templates interfaces.SopTemplateRepository
}

// WithTemplates 注入模板仓储：拆解时同步给出模板匹配结论，并提供独立匹配端点。
func (s *AIService) WithTemplates(templates interfaces.SopTemplateRepository) *AIService {
	s.templates = templates
	return s
}

// ItemServiceAPI 是 AI 层需要的事项读能力（真实实现 = *ItemService）。
type ItemServiceAPI interface {
	Get(ctx context.Context, tenantID uint64, id string) (*types.SopItem, error)
	ListAttachments(ctx context.Context, tenantID uint64, itemID string) ([]types.SopItemAttachment, error)
}

// ItemWriteAPI 是 AI 层需要的事项写能力（真实实现 = *ItemService）。
type ItemWriteAPI interface {
	// SaveAIAnalysis 把分析结论写进事项 domain_data（保留其它领域字段）。
	SaveAIAnalysis(ctx context.Context, tenantID uint64, itemID, content string) error
}

// WithItemWriter 注入事项写能力（分析结论回写 domain_data）。
func (s *AIService) WithItemWriter(w ItemWriteAPI) *AIService {
	s.itemsWrite = w
	return s
}

// NewAIService 构造 AI 助手服务；extras 可 nil（澄清落库能力缺失时直接失败）。
func NewAIService(runner Runner, items ItemServiceAPI, extras interface {
	AddClarification(ctx context.Context, c *types.SopItemClarification) error
},
) *AIService {
	return &AIService{runner: runner, items: items, extras: extras}
}

// ItemDraft 事项初稿（拆解输入）。
type ItemDraft struct {
	Title       string
	Description string
	// Instruction 用户的追问或「直接给结果」提示；空=首次拆解。
	Instruction string
	// AgentID 拆解使用的智能体；空=跟随工作区默认模型。
	AgentID string
	// SessionID 上一轮澄清的助手会话：复用后模型能看到此前的问题与回答，
	// 不会把已经答过的内容再问一遍。
	SessionID string
}

// BreakdownQuestion 澄清阶段的一条追问（附模型推测答案，用户可整段答复）。
type BreakdownQuestion struct {
	Question string `json:"question"`
	Guess    string `json:"guess,omitempty"`
}

// SubItem 拆解产出的一条建议子事项。
type SubItem struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Priority    string `json:"priority,omitempty"`
	Executor    string `json:"executor,omitempty"`
}

// BreakdownCard 拆解卡：澄清阶段只给追问，澄清充分后给目标 + 建议子事项 + 验收口径。
//
// 与前端 `SopBreakdownCard` 一一对应，前端直接把结果渲染成问答 / 勾选卡片，
// 不需要再从中抠 JSON。两个阶段共用一张卡，靠 Phase 区分：
//   - Phase=clarify：只填 Questions，前端展示这一轮追问，用户答复后带上 SessionID 再问；
//   - Phase=breakdown：给出 Goal / SubItems / Acceptance，并用 RecommendSplit 表态拆不拆。
type BreakdownCard struct {
	Phase string `json:"phase"`
	// Questions 澄清阶段的追问（每题带模型的推测答案，用户可直接采纳）。
	Questions  []BreakdownQuestion `json:"questions,omitempty"`
	Goal       string              `json:"goal"`
	SubItems   []SubItem           `json:"sub_items"`
	Acceptance string              `json:"acceptance"`
	// RecommendSplit 模型建议是否拆成子事项；SplitReason 是白话理由。
	RecommendSplit bool   `json:"recommend_split"`
	SplitReason    string `json:"split_reason,omitempty"`
	// SessionID 本轮实际使用的助手会话（下一次追问带回来，模型才知道聊过什么）。
	SessionID string `json:"session_id,omitempty"`
	// TemplateMatch 模板匹配结论（仅 phase=breakdown 且已注入模板仓储时返回）。
	TemplateMatch *TemplateMatch `json:"template_match,omitempty"`
	// TemplateMatchError 匹配失败时的简要原因（不阻塞拆解卡返回，前端据此展示重试）。
	TemplateMatchError string `json:"template_match_error,omitempty"`
}

// 拆解卡的两个阶段。
const (
	BreakdownPhaseClarify   = "clarify"
	BreakdownPhaseBreakdown = "breakdown"
)

// breakdownSystemPrompt 拆解助手的输出契约：先追问澄清，澄清充分后给拆解卡。
//
// 两阶段同一条提示词而不是两个接口：模型自己判断信息够不够，
// 前端只需要按 phase 渲染「问答」或「勾选」，不必猜轮次。
const breakdownSystemPrompt = "你是需求梳理助手，要先追问澄清再拆解。只输出一个 JSON 对象，不要解释、不要用 Markdown 代码块。" +
	"第一步（信息不足时）：输出 {\"phase\":\"clarify\",\"questions\":[{\"question\":\"要问的问题\",\"guess\":\"你的推测答案\"}]}，" +
	"每轮 3–5 个问题，只问最影响范围与验收的；每个问题都要给出推测答案，让用户可以整段采纳；" +
	"不要重复用户已经写清的内容，也不要重复此前已经回答过的问题。" +
	"第二步（信息足够时）：输出 {\"phase\":\"breakdown\",\"goal\":\"目标\",\"recommend_split\":true," +
	"\"split_reason\":\"为什么拆/不拆\",\"sub_items\":[{\"title\":\"...\",\"description\":\"...\",\"priority\":\"P1\"}]," +
	"\"acceptance\":\"怎么算做完\"}。子事项要独立可交付，3–8 条，标题不超过 40 字；" +
	"拆分维度必须是需求本身：按功能模块、用户场景或业务规则切分子需求，" +
	"不要按开发任务、实施步骤或人员分工拆成工作项。若这条需求体量小、拆开会碎，就 recommend_split=false 并给出更少的子事项或不给。"

// Breakdown 跑一轮需求梳理：信息不足返回追问，充分则返回拆解卡。
//
// sessionID 非空时复用上一轮助手会话，模型能看到此前的问答，
// 这是「多轮追问不重复提问」的关键；返回的 SessionID 要交给前端下一轮带回来。
func (s *AIService) Breakdown(
	ctx context.Context, tenantID uint64, projectID string, draft ItemDraft,
) (*BreakdownCard, error) {
	title := strings.TrimSpace(draft.Title)
	if title == "" {
		return nil, ErrSopItemTitleRequired
	}
	prompt := fmt.Sprintf("项目：%s\n需求标题：%s\n需求描述：%s", projectID, title, draft.Description)
	if instruction := strings.TrimSpace(draft.Instruction); instruction != "" {
		prompt += "\n用户补充/答复：" + instruction
	}
	if strings.TrimSpace(draft.SessionID) != "" {
		prompt += "\n（这是同一轮梳理的后续：已经问过的不要再问，直接基于上面用户答复继续）"
	}
	// 候选模板摘要随同一次拆解请求带入：第二阶段输出拆解卡时一并给出 template_match。
	candidates := s.templateCandidates(ctx, tenantID, projectID)
	system := breakdownSystemPrompt
	if len(candidates) > 0 {
		system += "\n注意：第二步输出 breakdown 时，必须在同一个 JSON 对象里附带 template_match 字段。" +
			matchRulesPrompt(candidates)
	}
	text, sessionID, err := s.runner.Ask(ctx, AIRequest{
		TenantID:     tenantID,
		SessionID:    strings.TrimSpace(draft.SessionID),
		System:       system,
		Prompt:       prompt,
		AgentID:      strings.TrimSpace(draft.AgentID),
		SessionLabel: "breakdown",
		SessionTitle: strings.TrimSpace("需求梳理 · " + title),
	})
	if err != nil {
		return nil, err
	}
	card, rawMatch, err := parseBreakdownResponse(text)
	if err != nil {
		return nil, err
	}
	card.SessionID = sessionID
	if card.Phase == BreakdownPhaseBreakdown {
		matchInput := TemplateMatchInput{
			ProjectID: projectID, Title: title, Description: draft.Description,
			Goal: card.Goal, Acceptance: card.Acceptance, SubItems: card.SubItems,
			Basis: TemplateBasisBreakdown,
		}
		switch {
		case len(candidates) == 0:
			card.TemplateMatch = normalizeTemplateMatch(nil, matchInput, candidates)
		case rawMatch != nil:
			card.TemplateMatch = normalizeTemplateMatch(rawMatch, matchInput, candidates)
		default:
			card.TemplateMatchError = "AI 未返回模板匹配结果"
		}
	}
	return card, nil
}

// breakdownEnvelope 拆解卡 + 同一次模型调用返回的 template_match 原始结构。
type breakdownEnvelope struct {
	BreakdownCard
	TemplateMatch *rawTemplateMatch `json:"template_match"`
}

// parseBreakdownResponse 解析拆解响应（卡 + 可选匹配原始结构）；
// 模型偶尔只给数组或只给问题列表，逐级兼容。
func parseBreakdownResponse(text string) (*BreakdownCard, *rawTemplateMatch, error) {
	raw := extractJSON(text)
	var env breakdownEnvelope
	if err := json.Unmarshal([]byte(raw), &env); err == nil {
		normalized := normalizeCard(&env.BreakdownCard)
		// 有追问就当澄清阶段；否则按拆解阶段处理（子事项可能为 0，前端会提示补充描述）。
		if len(normalized.Questions) > 0 {
			normalized.Phase = BreakdownPhaseClarify
			normalized.SubItems = nil
			return normalized, nil, nil
		}
		normalized.Phase = BreakdownPhaseBreakdown
		return normalized, env.TemplateMatch, nil
	}
	var items []SubItem
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, nil, fmt.Errorf("%w：%v", ErrSopAIOutputInvalid, err)
	}
	card := *normalizeCard(&BreakdownCard{SubItems: items})
	card.Phase = BreakdownPhaseBreakdown
	return &card, nil, nil
}

// parseBreakdownCard 解析拆解卡（保留给现有测试与调用方的兼容入口）。
func parseBreakdownCard(text string) (*BreakdownCard, error) {
	card, _, err := parseBreakdownResponse(text)
	return card, err
}

// normalizeCard 过滤空标题/空问题并截断过长文案。
func normalizeCard(card *BreakdownCard) *BreakdownCard {
	filtered := make([]SubItem, 0, len(card.SubItems))
	for _, it := range card.SubItems {
		it.Title = strings.TrimSpace(it.Title)
		if it.Title == "" {
			continue
		}
		it.Title = truncateRunes(it.Title, 60)
		filtered = append(filtered, it)
	}
	questions := make([]BreakdownQuestion, 0, len(card.Questions))
	for _, q := range card.Questions {
		q.Question = strings.TrimSpace(q.Question)
		if q.Question == "" {
			continue
		}
		q.Guess = strings.TrimSpace(q.Guess)
		questions = append(questions, q)
	}
	card.Questions = questions
	card.Goal = strings.TrimSpace(card.Goal)
	card.Acceptance = strings.TrimSpace(card.Acceptance)
	card.SplitReason = strings.TrimSpace(card.SplitReason)
	card.SubItems = filtered
	return card
}

// AnalyzeItem 为事项建分析会话，返回会话 id 与本次分析正文。
//
// 上下文 = 事项字段 + 附件文本 + 项目 KB 说明（由调用方拼进 Prompt 的部分在
// buildItemContext 里）。会话描述带 SOP 标记 + item=<id> 归属标记：首页对话列表
// 会隐藏它们，事项详情的「会话」tab 则能按事项把分析会话列出来。
//
// 正文同时回写事项 domain_data.ai_analysis：分析入口只开一次对话页、结论就散了，
// 回写后用户回到事项详情仍能看到上一次结论。
func (s *AIService) AnalyzeItem(ctx context.Context, tenantID uint64, itemID string) (*ItemAnalysis, error) {
	return s.analyzeItem(ctx, tenantID, itemID, nil)
}

// AnalyzeItemStream 与 AnalyzeItem 相同，但把回答增量实时回调；ctx 取消（用户
// 主动停止）时停止生成，并把已生成的部分作为结论返回并落库。
func (s *AIService) AnalyzeItemStream(
	ctx context.Context, tenantID uint64, itemID string, onDelta func(StreamDelta),
) (*ItemAnalysis, error) {
	return s.analyzeItem(ctx, tenantID, itemID, onDelta)
}

// analyzeItem 是首轮分析的共同实现；onDelta 非 nil 且执行器支持流式时边生成边回调。
func (s *AIService) analyzeItem(
	ctx context.Context, tenantID uint64, itemID string, onDelta func(StreamDelta),
) (*ItemAnalysis, error) {
	item, err := s.items.Get(ctx, tenantID, itemID)
	if err != nil {
		return nil, err
	}
	atts, _ := s.items.ListAttachments(ctx, tenantID, itemID)
	prompt := buildItemContext(item, atts)
	req := AIRequest{
		TenantID:  tenantID,
		SessionID: "",
		System: "你是 SOP 工作台的分析助手。基于下面的事项与附件回答用户追问；" +
			"信息不足时先列 1–3 个最关键的问题，每个问题附上你的推测答案。",
		Prompt:       prompt,
		SessionTitle: analysisSessionTitle(item),
	}
	var (
		text      string
		sessionID string
	)
	if streamer, ok := s.runner.(StreamingRunner); ok && onDelta != nil {
		req.SessionLabel = itemAnalysisLabel(itemID)
		text, sessionID, err = streamer.AskStream(ctx, req, onDelta)
	} else {
		req.SessionLabel = itemAnalysisLabel(itemID)
		text, sessionID, err = s.runner.Ask(ctx, req)
	}
	if err != nil {
		// 用户主动停止：ctx 已取消且已拿到部分正文时按成功处理（保留已生成内容）。
		if ctx.Err() == nil || strings.TrimSpace(text) == "" {
			return nil, err
		}
	}
	text = strings.TrimSpace(text)
	// 正文已拿到：回写失败只影响详情页展示，不当作分析失败。
	// 用 WithoutCancel：用户停止时请求 ctx 已取消，但结论仍要落库。
	_ = s.saveAnalysis(context.WithoutCancel(ctx), tenantID, item, text)
	return &ItemAnalysis{SessionID: sessionID, Content: text}, nil
}

// ItemAnalysis 一次事项分析的结果：会话 id + 本次结论正文。
type ItemAnalysis struct {
	SessionID string `json:"session_id"`
	Content   string `json:"content"`
}

// FollowUpItemAnalysis 在同一分析会话里继续追问：模型能看到首轮结论与上下文。
//
// 追问不覆盖 domain_data.ai_analysis：卡片上保留的是最近一次「整段分析」，
// 追问细节留在会话与弹窗里，避免把完整结论盖成一句补充。
// 会话 id 为空（例如历史事项没跑过分析）时退回完整事项上下文，保证仍能回答。
func (s *AIService) FollowUpItemAnalysis(
	ctx context.Context, tenantID uint64, itemID, sessionID, query string,
) (*ItemAnalysis, error) {
	return s.followUpItemAnalysis(ctx, tenantID, itemID, sessionID, query, nil)
}

// FollowUpItemAnalysisStream 与 FollowUpItemAnalysis 相同，但把回答增量实时回调；
// ctx 取消（用户主动停止）时停止生成，并返回已生成的部分正文。
func (s *AIService) FollowUpItemAnalysisStream(
	ctx context.Context, tenantID uint64, itemID, sessionID, query string, onDelta func(StreamDelta),
) (*ItemAnalysis, error) {
	return s.followUpItemAnalysis(ctx, tenantID, itemID, sessionID, query, onDelta)
}

// followUpItemAnalysis 是追问的共同实现；onDelta 非 nil 且执行器支持流式时边生成边回调。
func (s *AIService) followUpItemAnalysis(
	ctx context.Context, tenantID uint64, itemID, sessionID, query string,
	onDelta func(StreamDelta),
) (*ItemAnalysis, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("请输入要追问的内容")
	}
	item, err := s.items.Get(ctx, tenantID, itemID)
	if err != nil {
		return nil, err
	}
	prompt := query
	label := ""
	// 没有可复用会话时退回完整事项上下文，保证首轮结论仍可见。
	if strings.TrimSpace(sessionID) == "" {
		atts, _ := s.items.ListAttachments(ctx, tenantID, itemID)
		prompt = buildItemContext(item, atts) + "\n\n" + query
		label = itemAnalysisLabel(itemID)
	}
	req := AIRequest{
		TenantID:  tenantID,
		SessionID: strings.TrimSpace(sessionID),
		System: "你是 SOP 工作台的分析助手。基于这段会话已有的分析结论继续回答用户追问；" +
			"回答要具体、可执行，信息不足时明确指出缺什么。",
		Prompt:       prompt,
		SessionLabel: label,
		SessionTitle: analysisSessionTitle(item),
	}
	var (
		text string
		sid  string
	)
	if streamer, ok := s.runner.(StreamingRunner); ok && onDelta != nil {
		text, sid, err = streamer.AskStream(ctx, req, onDelta)
	} else {
		text, sid, err = s.runner.Ask(ctx, req)
	}
	if err != nil {
		// 用户主动停止：ctx 已取消且已拿到部分正文时按成功返回（保留已生成内容）。
		if ctx.Err() == nil || strings.TrimSpace(text) == "" {
			return nil, err
		}
	}
	return &ItemAnalysis{SessionID: sid, Content: strings.TrimSpace(text)}, nil
}

// analysisSessionTitle 分析会话标题：编号 + 标题，会话列表里一眼能认出来。
func analysisSessionTitle(item *types.SopItem) string {
	if item == nil {
		return "SOP 分析"
	}
	return strings.TrimSpace("分析 · " + firstNonEmptyStr(item.No, item.Title))
}

// itemAnalysisLabel 是分析会话在 description 里的归属标记（与 SOPSessionMarker 拼接）。
func itemAnalysisLabel(itemID string) string {
	return "ai item=" + strings.TrimSpace(itemID)
}

// saveAnalysis 把分析正文写进事项 domain_data.ai_analysis（保留其它领域字段）。
func (s *AIService) saveAnalysis(
	ctx context.Context, tenantID uint64, item *types.SopItem, text string,
) error {
	if s.itemsWrite == nil || item == nil || strings.TrimSpace(text) == "" {
		return nil
	}
	return s.itemsWrite.SaveAIAnalysis(ctx, tenantID, item.ID, strings.TrimSpace(text))
}

// buildItemContext 把事项与附件拼成分析上下文（附件只取抽取文本，限量）。
func buildItemContext(item *types.SopItem, atts []types.SopItemAttachment) string {
	var b strings.Builder
	fmt.Fprintf(&b, "事项编号：%s\n标题：%s\n状态：%s\n优先级：%s\n来源：%s\n",
		item.No, item.Title, item.Status, item.Priority, types.SopSourceLabel(item.Source))
	if desc := strings.TrimSpace(item.Description); desc != "" {
		fmt.Fprintf(&b, "描述：%s\n", desc)
	}
	for i, a := range atts {
		if i >= 5 { // 附件过多时只取前 5 个，避免上下文失控
			break
		}
		text := strings.TrimSpace(a.TextContent)
		if text == "" {
			fmt.Fprintf(&b, "附件：%s（%s，未抽取正文）\n", a.Name, a.MediaType)
			continue
		}
		fmt.Fprintf(&b, "附件：%s\n%s\n", a.Name, truncateRunes(text, 4000))
	}
	return strings.TrimRight(b.String(), "\n")
}

// GenerateClarifications 让 AI 生成待澄清问题并落库（status=open, source=ai）。
func (s *AIService) GenerateClarifications(
	ctx context.Context, tenantID uint64, itemID string,
) ([]types.SopItemClarification, error) {
	if s.extras == nil {
		return nil, errors.New("澄清写入通道未就绪")
	}
	item, err := s.items.Get(ctx, tenantID, itemID)
	if err != nil {
		return nil, err
	}
	atts, _ := s.items.ListAttachments(ctx, tenantID, itemID)
	text, _, err := s.runner.Ask(ctx, AIRequest{
		TenantID: tenantID,
		System: "你是需求澄清助手。只输出 JSON 数组，元素是 {\"question\":\"...\",\"guess\":\"你的推测答案\"}，" +
			"最多 3 条，问最关键、问了就能开工的问题；不要重复需求里已写清的内容。",
		Prompt: buildItemContext(item, atts),
	})
	if err != nil {
		return nil, err
	}
	var raw []struct {
		Question string `json:"question"`
		Guess    string `json:"guess"`
	}
	if err := json.Unmarshal([]byte(extractJSON(text)), &raw); err != nil {
		return nil, fmt.Errorf("%w：%v", ErrSopAIOutputInvalid, err)
	}
	out := make([]types.SopItemClarification, 0, len(raw))
	for _, q := range raw {
		question := strings.TrimSpace(q.Question)
		if question == "" {
			continue
		}
		if guess := strings.TrimSpace(q.Guess); guess != "" {
			question = question + "（推测答案：" + guess + "）"
		}
		c := &types.SopItemClarification{
			TenantID: tenantID, ItemID: itemID, Question: question,
			Status: types.SopClarificationStatusOpen, Source: "ai",
		}
		if err := s.extras.AddClarification(ctx, c); err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, nil
}

// FlowDraft 整份流程草稿（flow 模式产出，永不自动发布）。
type FlowDraft struct {
	Definition types.SopDefinition `json:"definition"`
	Warnings   []string            `json:"warnings"`
	// Notes 是「已替你做的修正」说明（如自动串联连线），与 warnings 的问题清单区分开。
	Notes  []string `json:"notes,omitempty"`
	Status string   `json:"status"` // 恒为 draft
	// CapabilityGaps 是 AI 识别出的「需求没有合适已安装技能/MCP」的能力缺口。
	CapabilityGaps []CapabilityGap `json:"capability_gaps,omitempty"`
}

// CapabilityGap 一条能力缺口：某步骤需要某项能力，但当前真实清单里没有合适项。
// 与「编造引用」不同：缺口是建议性信息，不阻断发布/运行，只提示用户补装或改用替代表达。
type CapabilityGap struct {
	NodeID     string `json:"node_id"`
	Need       string `json:"need"`
	Reason     string `json:"reason"`
	Suggestion string `json:"suggestion,omitempty"`
}

// maxCapabilityGaps 能力缺口条数上限，防止模型输出膨胀。
const maxCapabilityGaps = 20

// maxCapabilityGapFieldRunes 单个缺口字段的字符上限，避免模型输出超长段落灌进日志与界面。
const maxCapabilityGapFieldRunes = 500

// clipGapText 按字符数截断缺口字段（按 rune，避免截断中文乱码）。
func clipGapText(s string, max int) string {
	rs := []rune(strings.TrimSpace(s))
	if len(rs) <= max {
		return string(rs)
	}
	return string(rs[:max]) + "…"
}

// normalizeCapabilityGaps 归一化模型给的能力缺口：去空、去重、限量、截断；
// node_id 若是节点名称则尽量映射回 id，方便前端/日志定位。
func normalizeCapabilityGaps(gaps []CapabilityGap, def *types.SopDefinition) []CapabilityGap {
	if len(gaps) == 0 {
		return nil
	}
	byName := map[string]string{}
	if def != nil {
		for i := range def.Nodes {
			n := &def.Nodes[i]
			if name := strings.TrimSpace(n.Name); name != "" {
				byName[name] = n.ID
			}
		}
	}
	out := make([]CapabilityGap, 0, len(gaps))
	seen := map[string]bool{}
	for _, g := range gaps {
		g.NodeID = clipGapText(g.NodeID, 128)
		if id, ok := byName[g.NodeID]; ok {
			g.NodeID = id
		}
		g.Need = clipGapText(g.Need, maxCapabilityGapFieldRunes)
		g.Reason = clipGapText(g.Reason, maxCapabilityGapFieldRunes)
		g.Suggestion = clipGapText(g.Suggestion, maxCapabilityGapFieldRunes)
		if g.Need == "" {
			continue
		}
		key := g.NodeID + "\x00" + g.Need
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, g)
		if len(out) >= maxCapabilityGaps {
			break
		}
	}
	if out == nil {
		return nil
	}
	return out
}

// capabilityGapWarnings 把能力缺口转成用户可读的 warnings（同时保留结构化字段）。
func capabilityGapWarnings(gaps []CapabilityGap, def *types.SopDefinition) []string {
	if len(gaps) == 0 {
		return nil
	}
	labelByID := map[string]string{}
	if def != nil {
		for i := range def.Nodes {
			n := &def.Nodes[i]
			if n.Name != "" {
				labelByID[n.ID] = n.Name
			}
		}
	}
	out := make([]string, 0, len(gaps))
	for _, g := range gaps {
		label := g.NodeID
		if name := labelByID[g.NodeID]; name != "" {
			label = name
		}
		if label == "" {
			label = "流程"
		}
		msg := fmt.Sprintf("能力缺口（%s）：需要 %s", label, g.Need)
		if g.Reason != "" {
			msg += "；原因：" + g.Reason
		}
		if g.Suggestion != "" {
			msg += "；建议：" + g.Suggestion
		}
		msg += "。可到「平台设置 → 技能管理 / MCP 服务」安装或配置后重试"
		out = append(out, msg)
	}
	return out
}

// ParseFlowDraft 解析整份定义 JSON 草稿：归一化 → 重算派生命令 → 校验（允许缺执行器）。
func (s *AIService) ParseFlowDraft(ctx context.Context, raw string) (*FlowDraft, error) {
	return s.ParseFlowDraftWithInventory(ctx, raw, Inventory{})
}

// ParseFlowDraftWithInventory 解析整份定义草稿，并按服务端真实清单剥离未知技能/MCP。
//
// 未知引用不会留在草稿里：直接移除并写入 warnings，避免「模型编一个名字就落进
// 模板、运行期静默失效」。若清理后节点原显式清单为空，则回退为继承角色默认。
func (s *AIService) ParseFlowDraftWithInventory(
	_ context.Context, raw string, inv Inventory,
) (*FlowDraft, error) {
	var payload struct {
		types.SopDefinition
		CapabilityGaps []CapabilityGap `json:"capability_gaps"`
	}
	if err := json.Unmarshal([]byte(extractJSON(raw)), &payload); err != nil {
		return nil, fmt.Errorf("%w：%v", ErrSopAIOutputInvalid, err)
	}
	def := payload.SopDefinition
	types.NormalizeSopDefinition(&def)
	types.EnsureSopDefinitionSlices(&def)
	// 模型常把「打回/返工」写成反向流转边，导致环依赖无法分层：
	// 在服务端统一清理成环回边，保证所有提示词产出的草稿都是可排版、可发布的 DAG。
	cycleNotes := stripCycleEdges(&def)
	engine.RefreshDerived(&def)
	// 模型自报的能力缺口（先归一化，节点名映射回 id）。
	modelGaps := normalizeCapabilityGaps(payload.CapabilityGaps, &def)
	// 兜底 1：被清理掉的未知/越权技能与 MCP 也视为能力缺口（清理前采集）。
	droppedGaps := CollectDroppedInventoryGaps(&def, inv)
	// 技能/MCP 必须来自真实清单与角色范围；未知/越权引用剥离并告警。
	sanitizeNotes := SanitizeInventoryRefs(&def, inv)
	if len(sanitizeNotes) > 0 {
		types.NormalizeSopDefinition(&def)
		engine.RefreshDerived(&def)
	}
	// 兜底 2：模型漏报 capability_gaps 时，节点无可用技能/外部 MCP 但任务明显联网则补缺口。
	baseGaps := append(append([]CapabilityGap{}, modelGaps...), droppedGaps...)
	gaps := normalizeCapabilityGaps(
		append(append([]CapabilityGap{}, baseGaps...), FallbackCapabilityGaps(&def, inv, baseGaps)...), &def)
	// 草稿允许缺执行器（用户还没选角色）；其余结构问题逐条作为 warnings 返回，
	// 不阻塞——前端要在画布上标出问题，而不是让整份草稿「解析失败」。
	warnings := engine.ValidateDefinition(&def, true)
	warnings = append(warnings, sanitizeNotes...)
	warnings = append(warnings, capabilityGapWarnings(gaps, &def)...)
	notes := chainMissingEdges(&def)
	notes = append(notes, cycleNotes...)
	return &FlowDraft{
		Definition: def, Warnings: warnings, Notes: notes, Status: "draft",
		CapabilityGaps: gaps,
	}, nil
}

// stripCycleEdges 按 DFS 回边清理流程里的环，返回给用户看的修正说明。
//
// 只删除「从下游指回上游」的多余流转边；节点自己的 reject_to / on_failure
// 才是打回与返工的唯一表达方式。自环同样视为成环并移除。
func stripCycleEdges(def *types.SopDefinition) []string {
	if def == nil || len(def.Nodes) == 0 || len(def.Edges) == 0 {
		return nil
	}
	known := make(map[string]bool, len(def.Nodes))
	ids := make([]string, 0, len(def.Nodes))
	for _, n := range def.Nodes {
		if n.ID == "" || known[n.ID] {
			continue
		}
		known[n.ID] = true
		ids = append(ids, n.ID)
	}
	next := make(map[string][]string, len(ids))
	for _, e := range def.Edges {
		if e.Source == "" || e.Target == "" || e.Source == e.Target {
			continue
		}
		if !known[e.Source] || !known[e.Target] {
			continue
		}
		next[e.Source] = append(next[e.Source], e.Target)
	}
	// 0=未访问 1=访问中（在当前路径上） 2=已完成
	state := make(map[string]int, len(ids))
	backEdges := make(map[string]bool)
	var visit func(string)
	visit = func(id string) {
		state[id] = 1
		for _, target := range next[id] {
			switch state[target] {
			case 1:
				backEdges[id+"\x00"+target] = true
			case 0:
				visit(target)
			}
		}
		state[id] = 2
	}
	for _, id := range ids {
		if state[id] == 0 {
			visit(id)
		}
	}
	if len(backEdges) == 0 {
		var hasSelfLoop bool
		for _, e := range def.Edges {
			if e.Source != "" && e.Source == e.Target {
				hasSelfLoop = true
				break
			}
		}
		if !hasSelfLoop {
			return nil
		}
	}
	kept := make([]types.SopEdge, 0, len(def.Edges))
	removed := 0
	for _, e := range def.Edges {
		if (e.Source != "" && e.Source == e.Target) || backEdges[e.Source+"\x00"+e.Target] {
			removed++
			continue
		}
		kept = append(kept, e)
	}
	if removed == 0 {
		return nil
	}
	def.Edges = kept
	return []string{fmt.Sprintf("已移除 %d 条造成环依赖的反向连线（打回/返工请用节点的失败策略配置）", removed)}
}

// chainMissingEdges 模型只给节点不给连线时，按节点顺序补一条主干，
// 避免画布上是一盘散沙；补了什么作为 note 返回，让用户自己确认上下游。
func chainMissingEdges(def *types.SopDefinition) []string {
	if def == nil || len(def.Edges) > 0 || len(def.Nodes) < 2 {
		return nil
	}
	for i := 0; i+1 < len(def.Nodes); i++ {
		from, to := def.Nodes[i].ID, def.Nodes[i+1].ID
		if from == "" || to == "" {
			continue
		}
		def.Edges = append(def.Edges, types.SopEdge{
			ID: from + "->" + to, Source: from, Target: to, When: "success",
		})
	}
	if len(def.Edges) == 0 {
		return nil
	}
	return []string{"AI 没有给出步骤之间的连线，已按步骤顺序自动串联，请在画布上确认上下游关系"}
}

// Inventory 影响编排可选的执行器/模型/技能/MCP 清单（来自当前租户配置）。
type Inventory struct {
	Agents     []InventoryItem
	CLIs       []string
	Models     []InventoryItem
	Skills     []string
	MCPs       []string
	RejectToBy []string // 允许的打回目标节点 id（按节点逐个校验时由调用方给）
	// Enforce 为 true 表示 Skills/MCPs 是服务端读取的真实全量清单：即使为空也是
	// 「确实没有可用项」，不能再按「未提供清单就不限制」放行。
	Enforce bool `json:"-"`
	// RoleScopes 按 agent_id 记录执行角色的技能范围（由 RealInventory 读取角色配置生成）。
	// 节点显式引用技能时，除了「已安装」还要满足角色允许范围。
	RoleScopes map[string]RoleSkillScope `json:"-"`
}

// InventoryItem 清单项（id + 展示名）。
type InventoryItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// NodeOp 一条节点编排指令。
type NodeOp struct {
	Op     string                     `json:"op"` // set|add_node|remove_node|add_edge|remove_edge
	NodeID string                     `json:"node_id"`
	Fields map[string]json.RawMessage `json:"fields"`
	FromID string                     `json:"from_id"`
	ToID   string                     `json:"to_id"`
	EdgeID string                     `json:"edge_id"`
	// When 仅 add_edge 使用：空/success=普通顺序边，route:<标签>=条件分支，default=默认分支。
	When string `json:"when"`
}

// OpSkip 被跳过的一条指令与白话原因。
type OpSkip struct {
	Op     string `json:"op"`
	Reason string `json:"reason"`
}

// ApplyOpsResult 编排应用结果（草稿，永不落库）。
type ApplyOpsResult struct {
	Definition types.SopDefinition `json:"definition"`
	Applied    []string            `json:"applied"`
	Skipped    []OpSkip            `json:"skipped"`
	// Warnings 是服务端对 AI 产物做的修正说明（如剥离不存在的技能/MCP）。
	Warnings []string `json:"warnings,omitempty"`
	// CapabilityGaps 是 AI 识别出的能力缺口（需求没有合适的已安装技能/MCP）。
	CapabilityGaps []CapabilityGap `json:"capability_gaps,omitempty"`
}

// ApplyNodeOps 把模型给出的节点编排指令逐条校验后应用到定义副本。
//
// 清单校验（不在清单里的引用一律跳过）：executor.agent_id / cli_kind / model /
// skills / mcp；结构校验：node_id 必须存在（add_node 除外）、打回目标必须是上游。
func (s *AIService) ApplyNodeOps(
	_ context.Context, def types.SopDefinition, opsJSON string, inv Inventory,
) (*ApplyOpsResult, error) {
	var payload struct {
		Ops            []NodeOp        `json:"ops"`
		CapabilityGaps []CapabilityGap `json:"capability_gaps"`
	}
	if err := json.Unmarshal([]byte(extractJSON(opsJSON)), &payload); err != nil {
		return nil, fmt.Errorf("%w：%v", ErrSopAIOutputInvalid, err)
	}
	work := def // 值拷贝：ops 只改副本，调用方的定义不受影响
	res := &ApplyOpsResult{Applied: []string{}, Skipped: []OpSkip{}}
	for _, op := range payload.Ops {
		if reason := applyNodeOp(&work, op, inv); reason != "" {
			res.Skipped = append(res.Skipped, OpSkip{Op: op.Op, Reason: reason})
			continue
		}
		res.Applied = append(res.Applied, op.Op+"@ "+op.NodeID)
	}
	modelGaps := normalizeCapabilityGaps(payload.CapabilityGaps, &work)
	droppedGaps := CollectDroppedInventoryGaps(&work, inv)
	sanitizeNotes := SanitizeInventoryRefs(&work, inv)
	types.NormalizeSopDefinition(&work)
	engine.RefreshDerived(&work)
	baseGaps := append(append([]CapabilityGap{}, modelGaps...), droppedGaps...)
	gaps := normalizeCapabilityGaps(
		append(append([]CapabilityGap{}, baseGaps...), FallbackCapabilityGaps(&work, inv, baseGaps)...), &work)
	res.Definition = work
	res.Warnings = sanitizeNotes
	res.Warnings = append(res.Warnings, capabilityGapWarnings(gaps, &work)...)
	res.CapabilityGaps = gaps
	return res, nil
}

// applyNodeOp 应用单条指令；返回非空字符串表示跳过原因（白话）。
func applyNodeOp(def *types.SopDefinition, op NodeOp, inv Inventory) string {
	switch op.Op {
	case "set":
		idx := indexNode(def, op.NodeID)
		if idx < 0 {
			return "节点不存在：" + op.NodeID
		}
		return applyNodeFields(&def.Nodes[idx], op.Fields, def, inv)
	case "add_node":
		// 新节点只接受 id/name/type/task_prompt；执行器等配置必须走 set 再校验。
		node := types.SopNode{ID: op.NodeID, Type: types.SopNodeTypeAgent}
		if reason := applyNodeFields(&node, op.Fields, def, inv); reason != "" {
			return reason
		}
		if strings.TrimSpace(node.ID) == "" {
			return "新节点缺少 id"
		}
		if indexNode(def, node.ID) >= 0 {
			return "节点 id 已存在：" + node.ID
		}
		def.Nodes = append(def.Nodes, node)
		return ""
	case "remove_node":
		idx := indexNode(def, op.NodeID)
		if idx < 0 {
			return "节点不存在：" + op.NodeID
		}
		def.Nodes = append(def.Nodes[:idx], def.Nodes[idx+1:]...)
		// 连带删掉相关连线，避免留下悬空边
		edges := def.Edges[:0]
		for _, e := range def.Edges {
			if e.Source != op.NodeID && e.Target != op.NodeID {
				edges = append(edges, e)
			}
		}
		def.Edges = edges
		return ""
	case "add_edge":
		if indexNode(def, op.FromID) < 0 || indexNode(def, op.ToID) < 0 {
			return "连线两端必须都是已有节点"
		}
		if op.FromID == op.ToID {
			return "连线不能指向节点自己"
		}
		when := strings.TrimSpace(op.When)
		if when == "" {
			when = types.SopEdgeWhenSuccess
		}
		// 同一对上下游允许并存多条不同条件的连线（如 route:feasible 与 default 指向同一节点），
		// 只拦截条件完全相同的重复连线。
		for _, e := range def.Edges {
			if e.Source == op.FromID && e.Target == op.ToID && sameSopEdgeWhen(e.When, when) {
				return "这条连线已经存在"
			}
		}
		if reachesNode(def, op.ToID, op.FromID) {
			return "这条连线会形成环依赖，已跳过"
		}
		baseID := strings.TrimSpace(op.EdgeID)
		if baseID == "" {
			baseID = op.FromID + "->" + op.ToID
		}
		used := make(map[string]bool, len(def.Edges))
		for _, e := range def.Edges {
			used[e.ID] = true
		}
		id := baseID
		for n := 2; used[id]; n++ {
			id = fmt.Sprintf("%s#%d", baseID, n)
		}
		def.Edges = append(def.Edges, types.SopEdge{ID: id, Source: op.FromID, Target: op.ToID, When: when})
		return ""
	case "remove_edge":
		edgeID := strings.TrimSpace(op.EdgeID)
		edges := def.Edges[:0]
		found := false
		for _, e := range def.Edges {
			match := false
			if edgeID != "" {
				match = e.ID == edgeID
			} else if op.FromID != "" && op.ToID != "" {
				match = e.Source == op.FromID && e.Target == op.ToID
			}
			if match {
				found = true
				continue
			}
			edges = append(edges, e)
		}
		def.Edges = edges
		if !found {
			return "要删除的连线不存在"
		}
		return ""
	default:
		return "不认识的指令：" + op.Op
	}
}

// sameSopEdgeWhen 判断两条连线的条件是否等价（空串与 success 都表示无条件顺序边；
// route 标签区分大小写，与引擎匹配口径一致）。
func sameSopEdgeWhen(a, b string) bool {
	na, nb := strings.TrimSpace(a), strings.TrimSpace(b)
	isSuccess := func(s string) bool {
		return s == "" || strings.EqualFold(s, types.SopEdgeWhenSuccess)
	}
	if isSuccess(na) && isSuccess(nb) {
		return true
	}
	if strings.EqualFold(na, types.SopEdgeWhenDefault) && strings.EqualFold(nb, types.SopEdgeWhenDefault) {
		return true
	}
	return strings.HasPrefix(na, types.SopEdgeRoutePrefix) &&
		strings.HasPrefix(nb, types.SopEdgeRoutePrefix) && na == nb
}

// reachesNode 判断从 from 沿现有流转边能否到达 target（用于阻止新增连线成环）。
func reachesNode(def *types.SopDefinition, from, target string) bool {
	if from == target {
		return true
	}
	seen := map[string]bool{}
	stack := []string{from}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if cur == target {
			return true
		}
		if seen[cur] {
			continue
		}
		seen[cur] = true
		for _, e := range def.Edges {
			if e.Source == cur && e.Target != "" {
				stack = append(stack, e.Target)
			}
		}
	}
	return false
}

// indexNode 返回节点下标（不存在 -1）。
func indexNode(def *types.SopDefinition, id string) int {
	for i := range def.Nodes {
		if def.Nodes[i].ID == id {
			return i
		}
	}
	return -1
}

// nodeTextOrUnmarshal 正文字段解码：优先按字符串解码，模型误写成数组/对象时归一成文本。
func nodeTextOrUnmarshal(raw json.RawMessage, fallback string) string {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	if text := types.ParseSopNodeText(raw); text != "" {
		return text
	}
	return fallback
}

// applyNodeFields 把 fields 合并进节点并做清单校验（只认白名单字段）。
func applyNodeFields(
	node *types.SopNode, fields map[string]json.RawMessage, def *types.SopDefinition, inv Inventory,
) string {
	// 先落 type：后续字段是否适用取决于节点类型（map 遍历无序，不能放到循环里）。
	if raw, ok := fields["type"]; ok {
		_ = json.Unmarshal(raw, &node.Type)
	}
	for key, raw := range fields {
		if key == "type" {
			continue
		}
		// 按类型裁剪字段：人工关口不接收任务书/交付物，脚本不接收智能体字段。
		if !fieldAllowedForNodeType(node.Type, key) {
			continue
		}
		switch key {
		case "name":
			_ = json.Unmarshal(raw, &node.Name)
		case "task_prompt":
			node.TaskPrompt = nodeTextOrUnmarshal(raw, node.TaskPrompt)
		case "extra_rules":
			node.ExtraRules = nodeTextOrUnmarshal(raw, node.ExtraRules)
		case "on_failure":
			_ = json.Unmarshal(raw, &node.OnFailure)
		case "reject_to":
			_ = json.Unmarshal(raw, &node.RejectTo)
		case "carry_over":
			_ = json.Unmarshal(raw, &node.CarryOver)
		case "skills":
			_ = json.Unmarshal(raw, &node.Skills)
		case "mcp":
			_ = json.Unmarshal(raw, &node.MCP)
		case "web_search_enabled":
			_ = json.Unmarshal(raw, &node.WebSearchEnabled)
		case "max_attempts":
			_ = json.Unmarshal(raw, &node.MaxAttempts)
		case "max_reworks":
			_ = json.Unmarshal(raw, &node.MaxReworks)
		case "timeout_minutes":
			_ = json.Unmarshal(raw, &node.TimeoutMinutes)
		case "executor":
			if reason := applyExecutor(&node.Executor, raw, inv); reason != "" {
				return reason
			}
		case "artifact_outputs":
			_ = json.Unmarshal(raw, &node.ArtifactOutputs)
		case "script":
			node.Script = nodeTextOrUnmarshal(raw, node.Script)
		case "approver_hint":
			node.ApproverHint = nodeTextOrUnmarshal(raw, node.ApproverHint)
		case "child_template_id":
			_ = json.Unmarshal(raw, &node.ChildTemplateID)
		case "preview_entry":
			node.PreviewEntry = nodeTextOrUnmarshal(raw, node.PreviewEntry)
		case "approval_timeout_hours":
			_ = json.Unmarshal(raw, &node.ApprovalTimeoutHours)
		case "approval_timeout_action":
			_ = json.Unmarshal(raw, &node.ApprovalTimeoutAction)
		case "acceptance_criteria":
			_ = json.Unmarshal(raw, &node.AcceptanceCriteria)
		case "auto_ingest":
			_ = json.Unmarshal(raw, &node.AutoIngest)
		case "join_policy":
			_ = json.Unmarshal(raw, &node.JoinPolicy)
		case "action":
			var act types.SopNodeAction
			if err := json.Unmarshal(raw, &act); err == nil {
				node.Action = &act
			}
		default:
			// gate_commands 等派生字段与未知字段一律忽略（由 RefreshDerived 重算）。
		}
	}
	// 打回目标必须是上游（或自身）：模型常随手填一个邻居。
	// 人工关口没有 on_failure，但其默认打回目标同样必须是上游。
	if node.RejectTo != "" {
		ancestors := engine.Ancestors(def, node.ID)
		if node.OnFailure == types.SopOnFailureReject && node.RejectTo != node.ID && !ancestors[node.RejectTo] {
			return "打回目标必须是上游步骤：" + node.RejectTo
		}
		if node.Type == types.SopNodeTypeApproval && !ancestors[node.RejectTo] {
			return "打回目标必须是上游步骤：" + node.RejectTo
		}
	}
	return ""
}

// fieldAllowedForNodeType 判断某字段是否适用于该节点类型。
//
// 这是「节点类型明确定义」在 AI 应用侧的落点：approval 只允许确认说明与打回/超时，
// script 只允许脚本正文与产物，sop 只允许子模板与产物，agent 才允许任务书/技能/MCP/执行器。
func fieldAllowedForNodeType(nodeType, field string) bool {
	switch nodeType {
	case types.SopNodeTypeScript:
		switch field {
		case "name", "on_failure", "reject_to", "max_attempts", "max_reworks", "timeout_minutes", "script", "artifact_outputs", "join_policy":
			return true
		}
	case types.SopNodeTypeAction:
		switch field {
		case "name", "on_failure", "reject_to", "max_attempts", "max_reworks", "timeout_minutes", "action", "join_policy":
			return true
		}
	case types.SopNodeTypeApproval:
		switch field {
		case "name", "approver_hint", "reject_to", "approval_timeout_hours", "approval_timeout_action":
			return true
		}
	case types.SopNodeTypeSOP:
		switch field {
		case "name", "on_failure", "reject_to", "max_reworks", "child_template_id", "artifact_outputs":
			return true
		}
	case types.SopNodeTypePreview:
		switch field {
		case "name", "on_failure", "reject_to", "max_attempts", "max_reworks", "timeout_minutes",
			"script", "preview_entry", "artifact_outputs":
			return true
		}
	default: // agent（含历史数据缺省 type）
		switch field {
		case "name", "task_prompt", "extra_rules", "on_failure", "reject_to", "carry_over",
			"skills", "mcp", "web_search_enabled", "max_attempts", "max_reworks", "timeout_minutes",
			"executor", "artifact_outputs", "acceptance_criteria", "auto_ingest", "join_policy":
			return true
		}
	}
	return false
}

// applyExecutor 校验并应用执行器配置（清单白名单）。
func applyExecutor(exec *types.SopNodeExecutor, raw json.RawMessage, inv Inventory) string {
	// 模型把执行器写成字符串时（如 "executor":"工程师"）语义不明，跳过而不是清空原有配置。
	if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 && trimmed[0] == '"' {
		var s string
		_ = json.Unmarshal(trimmed, &s)
		switch strings.TrimSpace(s) {
		case "", types.SopExecutorPlatformAgent, types.SopExecutorCLI, "agent":
			// 能归一成 kind 的写法继续走结构体解析
		default:
			return "执行器要写成对象，例如 {\"kind\":\"platform_agent\",\"agent_id\":\"...\"}"
		}
	}
	var next types.SopNodeExecutor
	if err := json.Unmarshal(raw, &next); err != nil {
		return "执行器配置无法解析"
	}
	if next.Kind == types.SopExecutorPlatformAgent || next.Kind == "" {
		// 清单由服务端计算时（Enforce=true）空清单也不放行任意 agent_id；
		// 未提供清单的旧调用（测试/降级）才沿用「空=不限制」的兼容口径。
		if next.AgentID != "" {
			if inv.Enforce {
				if !agentInInventory(inv, next.AgentID) {
					return "执行角色不存在或不可用：" + next.AgentID
				}
			} else if !hasInventoryItem(inv.Agents, next.AgentID) {
				return "执行角色不存在：" + next.AgentID
			}
		}
	}
	if next.Kind == types.SopExecutorCLI {
		if next.CLIKind != "" && !hasString(inv.CLIs, next.CLIKind) {
			return "不支持的本地 CLI：" + next.CLIKind
		}
	}
	if next.Model != "" && !hasInventoryItem(inv.Models, next.Model) {
		return "模型不存在：" + next.Model
	}
	*exec = next
	// 技能与 MCP 是节点级字段，单独校验。
	return ""
}

// hasInventoryItem 判断 id 是否在清单里（清单为空视为「未提供」，不做限制）。
func hasInventoryItem(items []InventoryItem, id string) bool {
	if len(items) == 0 {
		return true
	}
	for _, it := range items {
		if it.ID == id {
			return true
		}
	}
	return false
}

// hasString 判断字符串是否在清单里（清单为空不做限制）。
func hasString(items []string, v string) bool {
	if len(items) == 0 {
		return true
	}
	for _, s := range items {
		if s == v {
			return true
		}
	}
	return false
}

// ValidateInventoryRefs 校验节点上的技能/MCP 是否都在清单内（返回白话原因）。
func ValidateInventoryRefs(node *types.SopNode, inv Inventory) string {
	for _, skill := range node.Skills {
		if (inv.Enforce || len(inv.Skills) > 0) && !hasString(inv.Skills, skill) {
			return "技能不存在：" + skill
		}
	}
	for _, mcp := range node.MCP {
		if isBuiltinMCPServer(mcp) {
			continue
		}
		if (inv.Enforce || len(inv.MCPs) > 0) && !hasString(inv.MCPs, mcp) {
			return "MCP 服务不存在：" + mcp
		}
	}
	return ""
}

// 与前端 SopAiPanel 的评审卡一一对应：
//   - Ready=true 表示没有待确认问题与阻断问题，前端才允许「确认并生成」；
//   - Questions 是最影响能否跑通、需要用户确认的问题（每题附建议答案）；
//   - Issues 是已识别的流程问题（引擎不支持的诉求、数据源缺失、能力缺口等），
//     level=block 时不允许直接生成，level=warn 只提醒不阻断；
//   - SessionID 用于多轮确认：下一轮评审带上它，模型能看到上一轮问答。
type FlowReview struct {
	Ready     bool                 `json:"ready"`
	Summary   string               `json:"summary"`
	Steps     []FlowReviewStep     `json:"steps,omitempty"`
	Questions []FlowReviewQuestion `json:"questions,omitempty"`
	Issues    []FlowReviewIssue    `json:"issues,omitempty"`
	SessionID string               `json:"session_id,omitempty"`
}

// FlowReviewStep 是拟生成的步骤概览（让用户在生成前先确认主链路）。
type FlowReviewStep struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Deliverable string `json:"deliverable,omitempty"`
}

// FlowReviewQuestion 一条待用户确认的问题（附建议答案）。
type FlowReviewQuestion struct {
	Question string `json:"question"`
	Guess    string `json:"guess,omitempty"`
}

// FlowReviewIssue 一条已识别的流程问题。
type FlowReviewIssue struct {
	Level      string `json:"level"` // block | warn
	Title      string `json:"title"`
	Detail     string `json:"detail,omitempty"`
	Suggestion string `json:"suggestion,omitempty"`
}

// 评审问题的严重级别。
const (
	ReviewIssueBlock = "block"
	ReviewIssueWarn  = "warn"
)

// orchestrateReviewPrompt 是生成前评审的系统提示：只做检查与追问，不产出流程 JSON。
const orchestrateReviewPrompt = "你是 SOP 流程编排前的需求评审助手。本轮只检查需求、反馈流程问题并请用户确认，" +
	"不要生成流程定义 JSON，不要解释，不要用 Markdown 代码块；只输出一个 JSON 对象：" +
	"{\"ready\":true|false,\"summary\":\"流程目标与主链路概述\",\"steps\":[{\"name\":\"步骤名\",\"type\":\"agent|script|approval|sop|preview\",\"deliverable\":\"这一步的交付物\"}]," +
	"\"questions\":[{\"question\":\"需要用户确认的问题\",\"guess\":\"建议答案\"}],\"issues\":[{\"level\":\"block|warn\",\"title\":\"问题标题\",\"detail\":\"影响哪个步骤/为什么\",\"suggestion\":\"怎么改\"}]}。" +
	"检查口径（必须逐项对照用户需求检查，结果写进 issues，没有写 []）：" +
	"1) 引擎支持 route 条件分支（节点返回 route 标签，出边 when=route:<标签>/default，汇合节点配 all_success 或 none_failed_min_one_success），也支持 action 节点的 HTTP 请求/通知/知识库写入；" +
	"但仍不支持循环、由系统自动对外升级审批或真实网络抓取等无边界动作；遇到不支持的诉求才写成 block，并给出可执行的替代写法；" +
	"2) 流程第一步的 script 读不到用户附件，script 只能读取上游产物 inputs/<本节点id>/<上游产物文件名>（工作目录为运行工作区根目录），也不能假设联网；别把需要读附件或外部数据的步骤设计成 script；" +
	"3) 用户需求依赖的可用执行角色/技能/MCP 在给定清单里没有时，要说明是写成 capability_gap 由用户补装，还是改用普通 agent/人工关口；" +
	"4) 缺少会显著影响能否跑通的信息（交付物格式、数据来源、审批环节、验收标准、是否归档、打回目标）时才提问；" +
	"questions 最多 3 个，只问最影响能否跑通的信息，每个都必须给 guess 默认建议；能从清单或常识合理推断的就不要问，直接写进 steps 或 issues 的 suggestion。" +
	"判定规则：没有待确认问题且没有 block 级问题时 ready=true；否则 ready=false。" +
	"如果用户本轮是在回答你上一轮的问题或给出调整，基于会话上下文更新结论，已确认的问题不要再问。" +
	"summary 用一两句话说明你理解的流程目标与主链路。"

// OrchestrateReviewPrompt 导出评审系统提示（测试与调用方复用）。
func OrchestrateReviewPrompt() string { return orchestrateReviewPrompt }

// ReviewFlowPlan 在生成流程草稿前检查用户需求：返回待确认问题与流程问题清单。
//
// 会话复用与 Breakdown 同口径：sessionID 非空时模型能看到上一轮评审问答，
// 这是「与 AI 相互确认」不重复问已答问题的关键。
func (s *AIService) ReviewFlowPlan(
	ctx context.Context, tenantID uint64, instruction, sessionID string, inv Inventory,
) (*FlowReview, error) {
	instruction = strings.TrimSpace(instruction)
	if instruction == "" {
		return nil, errors.New("请先描述你想要的流程")
	}
	prompt := instruction + "\n\n" + InventoryPromptBlock(inv)
	text, sid, err := s.runner.Ask(ctx, AIRequest{
		TenantID:     tenantID,
		SessionID:    strings.TrimSpace(sessionID),
		System:       orchestrateReviewPrompt,
		Prompt:       prompt,
		SessionLabel: "flow-review",
		SessionTitle: "SOP 流程编排评审",
	})
	if err != nil {
		return nil, err
	}
	review, err := parseFlowReview(text)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(review.SessionID) == "" {
		review.SessionID = sid
	}
	normalizeFlowReview(review)
	return review, nil
}

// parseFlowReview 解析评审 JSON；模型偶尔只给数组或字段形状不对，逐级兼容。
func parseFlowReview(text string) (*FlowReview, error) {
	raw := extractJSON(text)
	var review FlowReview
	if err := json.Unmarshal([]byte(raw), &review); err != nil {
		var steps []FlowReviewStep
		if err2 := json.Unmarshal([]byte(raw), &steps); err2 != nil {
			return nil, fmt.Errorf("%w：%v", ErrSopAIOutputInvalid, err)
		}
		review = FlowReview{Steps: steps}
	}
	return &review, nil
}

// normalizeFlowReview 归一化评审结果并收紧 ready 口径：
// 有待确认问题或 block 级问题时一律不可生成，避免模型自相矛盾放行。
func normalizeFlowReview(review *FlowReview) {
	if review == nil {
		return
	}
	review.Summary = clipGapText(review.Summary, maxCapabilityGapFieldRunes)
	steps := make([]FlowReviewStep, 0, len(review.Steps))
	for _, step := range review.Steps {
		step.Name = clipGapText(step.Name, 80)
		if step.Name == "" {
			continue
		}
		step.Type = normalizeReviewStepType(step.Type)
		step.Deliverable = clipGapText(step.Deliverable, 200)
		steps = append(steps, step)
		if len(steps) >= 16 {
			break
		}
	}
	review.Steps = steps
	questions := make([]FlowReviewQuestion, 0, len(review.Questions))
	for _, q := range review.Questions {
		q.Question = clipGapText(q.Question, 300)
		if q.Question == "" {
			continue
		}
		q.Guess = clipGapText(q.Guess, 300)
		questions = append(questions, q)
		if len(questions) >= 5 {
			break
		}
	}
	review.Questions = questions
	issues := make([]FlowReviewIssue, 0, len(review.Issues))
	hasBlock := false
	for _, issue := range review.Issues {
		issue.Title = clipGapText(issue.Title, 200)
		issue.Detail = clipGapText(issue.Detail, maxCapabilityGapFieldRunes)
		issue.Suggestion = clipGapText(issue.Suggestion, maxCapabilityGapFieldRunes)
		if issue.Title == "" && issue.Detail == "" {
			continue
		}
		if issue.Title == "" {
			issue.Title = issue.Detail
		}
		issue.Level = normalizeReviewIssueLevel(issue.Level)
		if issue.Level == ReviewIssueBlock {
			hasBlock = true
		}
		issues = append(issues, issue)
		if len(issues) >= 10 {
			break
		}
	}
	review.Issues = issues
	review.Ready = len(review.Questions) == 0 && !hasBlock
}

// normalizeReviewStepType 把步骤类型归一到合法五类（未知按 agent 处理）。
func normalizeReviewStepType(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case types.SopNodeTypeScript:
		return types.SopNodeTypeScript
	case types.SopNodeTypeApproval:
		return types.SopNodeTypeApproval
	case types.SopNodeTypeSOP:
		return types.SopNodeTypeSOP
	case types.SopNodeTypePreview:
		return types.SopNodeTypePreview
	default:
		return types.SopNodeTypeAgent
	}
}

// normalizeReviewIssueLevel 把问题级别归一到 block / warn（默认 warn）。
func normalizeReviewIssueLevel(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "block", "blocker", "error", "fatal":
		return ReviewIssueBlock
	default:
		return ReviewIssueWarn
	}
}

// OrchestrateSystemPrompt 是编排两模式的系统提示（导出供 handler 拼给 AgentQA）。
//
// 提示词必须覆盖引擎的真实运行契约（缺一项模型就会产出「能看不能跑」的草稿）：
//   - 节点 id 只能是 [A-Za-z0-9._-]（运行期物化上游产物会校验，中文/空格 id 直接失败）；
//   - agent 节点必须从可用执行角色清单里选 executor.agent_id（否则发布被拦）；
//   - 每个产出节点必须声明 artifact_outputs（下游才有文件可读、门禁才能校验）；
//   - script 在运行工作区根目录执行，上游产物在 inputs/<本节点id>/<文件名>，不能假设联网；
//   - 流程只支持向前流转与「上游成功后启动」一种条件，条件分支/反向边一律不支持；
//   - sop 节点需要已发布子模板，本次清单不含子模板，禁止使用。
func OrchestrateSystemPrompt(mode string) (string, error) {
	switch mode {
	case OrchestrateModeFlow:
		return "你是 SOP 流程编排助手。只输出一份定义 JSON 对象，不要解释、不要用 Markdown 代码块：" +
			"{\"nodes\":[...],\"edges\":[...],\"capability_gaps\":[...]}。" +
			"如果会话中已有与用户确认过的流程要点或补充说明，必须遵守确认结果。" +
			"【节点基本要求】每个节点必须有唯一 id（只能用小写英文、数字、下划线或连字符，如 analyze_req，不能用中文、空格或符号）、" +
			"name（中文步骤名）与 type；type 只能是 agent|script|approval|sop|preview 五种英文值，禁止 subprocess 等其它写法；配置面必须按类型收敛：" +
			"agent（智能体执行）写 executor、task_prompt、extra_rules、skills、mcp、web_search_enabled、artifact_outputs、acceptance_criteria；" +
			"executor 必须是对象，例如 {\"kind\":\"platform_agent\",\"agent_id\":\"<可用执行角色清单里的 id>\"}；" +
			"清单里有可用执行角色时，每个 agent 节点都必须从中选一个填 agent_id；清单为空时才写 {\"kind\":\"platform_agent\"}，不要编造角色；" +
			"script（确定性脚本）只写 script（bash 正文）与 artifact_outputs，不要写 task_prompt/skills/mcp/executor；" +
			"approval（人工关口）只写 approver_hint（需要确认什么）和 reject_to（确认不通过默认打回的上游节点 id），" +
			"不要写 task_prompt/artifact_outputs/executor/on_failure；" +
			"sop（子流程）写 child_template_id，但本次没有提供已发布子流程模板，禁止使用 sop 节点；" +
			"preview（预览构建）写 script（构建命令）与 preview_entry（入口页相对路径，如 out/index.html），只有交付物是 HTML 网页时才用。" +
			"task_prompt 用大白话写清这一步做什么、产出什么，不要写 {{变量}} 占位符，上游产物由系统在运行期自动附上。" +
			"【交付物】artifact_outputs 必须是数组、不要写成字符串，每个产出节点至少声明 1 个交付物，" +
			"元素写成 {\"name\":\"报告\",\"path\":\"out/report.md\",\"media_type\":\"text/markdown\",\"required\":true,\"check\":{\"type\":\"exists\"}}；" +
			"path 必须是工作区内相对路径（以 out/ 开头，不要以 / 开头、不要含 .. 或冒号），扩展名与 media_type 匹配" +
			"（text/markdown→.md、text/plain→.txt、application/json→.json、text/csv→.csv、text/html→.html、text/x-code→.txt）；" +
			"check.type 只能是 exists|contains|command，选 contains 时写 keyword，选 command 时写 command。" +
			"需要把最终产物归档到知识库时，在产出该交付物的节点上写 \"auto_ingest\": true，不要专门建一个只写「归档」的步骤。" +
			"【脚本节点】script 在运行工作区根目录用 bash 执行：上游交付物会物化到 inputs/<本节点id>/<上游产物文件名>，脚本必须从这些实际存在的文件读取；" +
			"输出写到 artifact_outputs 声明的路径（out/ 会自动按节点隔离）；脚本必须自包含、只依赖 bash 与工作区已有文件，" +
			"不要假设能访问网络、数据库或上游没产出的文件；流程第一步的 script 读不到用户附件，不要用它校验附件或外部数据。" +
			"【连线与条件分支】edges 只表达向前的顺序流转，元素写成 {\"source\":\"上游节点id\",\"target\":\"下游节点id\",\"when\":\"success\"}，" +
			"必须从上游指向下游，严禁反向边、自环或任何环依赖；when 可取三种：\"success\"（普通顺序边）、\"route:<标签>\"（上游返回的 route 等于该标签时选中）、\"default\"（上游没有命中任何 route 条件时选中，同一上游最多一条）。" +
			"需要按金额/结果/级别等业务条件分流时用 route 条件分支：上游节点返回 route 标签，出边用 when=route:<标签> 分别指向不同分支，可再配一条 when=default 的兜底边；" +
			"route 来源：agent 在 submit_node_result 的 route 字段提交、script 把 {\"route\":\"标签\"} 写入环境变量 SOP_ROUTE_FILE 指向的文件、action 用 route_on_success / route_on_failure 配置。" +
			"分支汇合节点用 join_policy 指定：\"all_success\"（默认，任一上游被跳过则汇合也跳过）或 \"none_failed_min_one_success\"（至少一个上游成功且没有失败即可继续，条件分支后汇合通常用这个）。" +
			"出边全部是 route 条件边且没有 default 时，节点返回的 route 必须命中其中一条，否则运行失败。仍不支持循环；" +
			"需要表达打回/返工/失败重试时，不要新增反向 edge，改用节点的 on_failure 与 reject_to" +
			"（on_failure 只能取 loop|reject|fail|human；取 reject 时必须给 reject_to，且 reject_to 必须是该节点之前的上游节点 id，不能指向自己或下游）；" +
			"从起点到终点要连成一条完整通路，不要留孤立节点。" +
			"【选型与清单】分析、写作、提取、审阅、规划用 agent；只有上游已经产出文件后的确定性文件处理/校验/构建才用 script；" +
			"需要检索公开网页/联网核验信息的 agent 节点把 web_search_enabled 设为 true（平台已配置搜索服务时可用）；" +
			"需要调用特定外部 API 但清单里没有合适技能/MCP 时，不要编造接口或写联网脚本，保持 agent 节点并写进 capability_gaps。" +
			"skills、mcp 只能从给定清单中原样选择，禁止编造，且技能必须在节点所选执行角色的允许范围内；清单没有合适的就留空或省略（沿用角色默认）；" +
			"skills、mcp、task_refs、acceptance_criteria 只能是字符串数组（如 \"mcp\":[\"know-kb\"]），不要写成对象数组；" +
			"task_prompt、extra_rules、script、approver_hint、preview_entry 必须是单个字符串（多行内容用 \\n 连接），不要写成数组或对象；" +
			"gate_commands 是派生字段不要输出；carry_over 默认 true。" +
			"若某步骤找不到合适的技能/MCP（含用户点名但未安装的），在 capability_gaps 里逐条说明：" +
			"[{\"node_id\":\"节点id\",\"need\":\"缺少的能力\",\"reason\":\"清单里为何没有合适项\",\"suggestion\":\"建议安装/配置什么或替代方案\"}]；" +
			"用户点名但未安装的技能/MCP 不要写进节点 skills/mcp（会被移除），只写进 capability_gaps；没有缺口输出 []。" +
			"【输出要完整且精炼】节点数量按用户步骤展开（一般 3–6 个），不要把循环/多轮迭代展开成多个节点（用 on_failure/reject_to 表达返工）；" +
			"task_prompt 不超过 150 字，extra_rules 不超过 80 字，acceptance_criteria 不超过 3 条，确保 JSON 完整闭合、不被长度截断。", nil
	case OrchestrateModeNode:
		return "你是 SOP 节点编排助手。只输出 {\"ops\":[...],\"capability_gaps\":[...]}，不要解释、不要用 Markdown 代码块。" +
			"op 只能是 set|add_node|remove_node|add_edge|remove_edge。" +
			"add_edge 只能从上游指向下游，严禁反向边、自环或任何环依赖；add_edge 可带 when：空/success 普通边、route:<标签> 条件边、default 默认边（每上游最多一条）。" +
			"按条件分流时让上游返回 route（agent 用 submit_node_result.route、script 写 SOP_ROUTE_FILE、action 配 route_on_success/route_on_failure），汇合节点用 join_policy=all_success|none_failed_min_one_success。" +
			"打回/返工不要加反向边，改用节点字段 on_failure=reject 且 reject_to 必须是上游节点 id（on_failure 只能取 loop|reject|fail|human）。" +
			"改字段前先看节点 type，只改该类型适用的字段：" +
			"agent→executor/task_prompt/extra_rules/skills/mcp/web_search_enabled/artifact_outputs/acceptance_criteria/on_failure/reject_to/auto_ingest/join_policy；" +
			"action→action（type=http_request|notify|kb_ingest 及对应参数、route_on_success/route_on_failure）/on_failure/reject_to/join_policy；" +
			"executor 必须是对象 {\"kind\":\"platform_agent\",\"agent_id\":\"...\"}，agent_id 必须从清单里的可用执行角色选择；" +
			"script→script/artifact_outputs（script 是 bash 正文，在运行工作区根目录执行，上游产物在 inputs/<本节点id>/<上游产物文件名>，只能读实际存在的文件，不要假设联网）；" +
			"approval→approver_hint/reject_to/approval_timeout_hours/approval_timeout_action；" +
			"sop→child_template_id/artifact_outputs；" +
			"preview→script/preview_entry/artifact_outputs。" +
			"artifact_outputs 的元素必须写成对象（{\"name\":...,\"path\":\"out/xxx.md\",\"media_type\":\"text/markdown\",\"required\":true,\"check\":{\"type\":\"exists\"}}），" +
			"不要写成字符串路径；path 用工作区内相对路径（以 out/ 开头，不要含 .. 或冒号），扩展名与 media_type 一致。" +
			"task_prompt、extra_rules、script、approver_hint 必须是单个字符串（多行内容用 \\n 连接），不要写成数组或对象；" +
			"executor.agent_id / cli_kind / model / skills / mcp 必须来自给定清单，不要编造。" +
			"选型规则：分析、写作、提取、审阅、规划用 agent；只有上游已经产出文件后的确定性文件处理/校验/构建才用 script；" +
			"需要检索公开网页/联网核验信息的 agent 节点把 web_search_enabled 设为 true（平台已配置搜索服务时可用）；" +
			"需要调用特定外部 API 但清单里没有合适技能/MCP 时，不要编造接口或写联网脚本，写进 capability_gaps；" +
			"找不到合适的能力（含用户点名但未安装的技能/MCP）时不要写进 skills/mcp，改写到 capability_gaps：" +
			"[{\"node_id\":\"节点id\",\"need\":\"缺少的能力\",\"reason\":\"清单里为何没有合适项\",\"suggestion\":\"建议安装/配置什么或替代方案\"}]；没有缺口输出 []。" +
			"【输出要完整且精炼】task_prompt 不超过 150 字，extra_rules 不超过 80 字，确保 JSON 完整闭合、不被长度截断。", nil
	default:
		return "", ErrSopAIModeInvalid
	}
}

// extractJSON 从模型输出里取 JSON 片段：兼容 ```json 代码块与前后废话。
func extractJSON(text string) string {
	s := strings.TrimSpace(text)
	if i := strings.Index(s, "```"); i >= 0 {
		s = s[i+3:]
		if j := strings.Index(s, "```"); j >= 0 {
			s = s[:j]
		}
		s = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(s), "json"))
	}
	// 再按首个 { 或 [ 起、最后一个 } 或 ] 止裁剪。
	startObj, startArr := strings.Index(s, "{"), strings.Index(s, "[")
	start := -1
	switch {
	case startObj >= 0 && (startArr < 0 || startObj < startArr):
		start = startObj
	case startArr >= 0:
		start = startArr
	}
	if start < 0 {
		return s
	}
	end := strings.LastIndexAny(s, "}]")
	if end < start {
		return s
	}
	return s[start : end+1]
}

// truncateRunes 按 rune 截断（避免切坏多字节字符）。
func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	rs := []rune(s)
	if len(rs) <= max {
		return s
	}
	return string(rs[:max]) + "…"
}

// 编译期占位：执行器包的事件常量在 handler SSE 端使用。
var _ = executor.StreamEventTextDelta
