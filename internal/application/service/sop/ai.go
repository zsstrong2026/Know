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
	text, sessionID, err := s.runner.Ask(ctx, AIRequest{
		TenantID:     tenantID,
		SessionID:    strings.TrimSpace(draft.SessionID),
		System:       breakdownSystemPrompt,
		Prompt:       prompt,
		AgentID:      strings.TrimSpace(draft.AgentID),
		SessionLabel: "breakdown",
		SessionTitle: strings.TrimSpace("需求梳理 · " + title),
	})
	if err != nil {
		return nil, err
	}
	card, err := parseBreakdownCard(text)
	if err != nil {
		return nil, err
	}
	card.SessionID = sessionID
	return card, nil
}

// parseBreakdownCard 解析拆解卡；模型偶尔只给数组或只给问题列表，逐级兼容。
func parseBreakdownCard(text string) (*BreakdownCard, error) {
	raw := extractJSON(text)
	var card BreakdownCard
	if err := json.Unmarshal([]byte(raw), &card); err == nil {
		normalized := normalizeCard(&card)
		// 有追问就当澄清阶段；否则按拆解阶段处理（子事项可能为 0，前端会提示补充描述）。
		if len(normalized.Questions) > 0 {
			normalized.Phase = BreakdownPhaseClarify
			normalized.SubItems = nil
			return normalized, nil
		}
		normalized.Phase = BreakdownPhaseBreakdown
		return normalized, nil
	}
	var items []SubItem
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, fmt.Errorf("%w：%v", ErrSopAIOutputInvalid, err)
	}
	card = *normalizeCard(&BreakdownCard{SubItems: items})
	card.Phase = BreakdownPhaseBreakdown
	return &card, nil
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
		for _, e := range def.Edges {
			if e.Source == op.FromID && e.Target == op.ToID {
				return "这条连线已经存在"
			}
		}
		if reachesNode(def, op.ToID, op.FromID) {
			return "这条连线会形成环依赖，已跳过"
		}
		id := op.EdgeID
		if id == "" {
			id = op.FromID + "-" + op.ToID
		}
		def.Edges = append(def.Edges, types.SopEdge{ID: id, Source: op.FromID, Target: op.ToID})
		return ""
	case "remove_edge":
		edges := def.Edges[:0]
		found := false
		for _, e := range def.Edges {
			if e.ID == op.EdgeID || (op.FromID != "" && e.Source == op.FromID && e.Target == op.ToID) {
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
			_ = json.Unmarshal(raw, &node.TaskPrompt)
		case "extra_rules":
			_ = json.Unmarshal(raw, &node.ExtraRules)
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
			_ = json.Unmarshal(raw, &node.Script)
		case "approver_hint":
			_ = json.Unmarshal(raw, &node.ApproverHint)
		case "child_template_id":
			_ = json.Unmarshal(raw, &node.ChildTemplateID)
		case "preview_entry":
			_ = json.Unmarshal(raw, &node.PreviewEntry)
		case "approval_timeout_hours":
			_ = json.Unmarshal(raw, &node.ApprovalTimeoutHours)
		case "approval_timeout_action":
			_ = json.Unmarshal(raw, &node.ApprovalTimeoutAction)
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
		case "name", "on_failure", "reject_to", "max_attempts", "max_reworks", "timeout_minutes", "script", "artifact_outputs":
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
			"skills", "mcp", "max_attempts", "max_reworks", "timeout_minutes", "executor", "artifact_outputs":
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
		if next.AgentID != "" && !hasInventoryItem(inv.Agents, next.AgentID) {
			return "执行角色不存在：" + next.AgentID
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

// OrchestrateSystemPrompt 是编排两模式的系统提示（导出供 handler 拼给 AgentQA）。
func OrchestrateSystemPrompt(mode string) (string, error) {
	switch mode {
	case OrchestrateModeFlow:
		return "你是 SOP 流程编排助手。只输出一份定义 JSON：{\"nodes\":[...],\"edges\":[...],\"capability_gaps\":[...]}。" +
			"节点 type 只能是 agent|script|approval|sop|preview 五种英文值，禁止 subprocess 等其它写法；配置面必须按类型收敛：" +
			"agent（智能体执行）写 executor、task_prompt、skills、mcp、artifact_outputs；" +
			"script（确定性脚本）只写 script（Shell 正文），不要写 task_prompt/skills/mcp；" +
			"approval（人工关口）只写 approver_hint（需要确认什么）和 reject_to（确认不通过默认打回），" +
			"不要写 task_prompt/artifact_outputs/executor/on_failure；" +
			"sop（子流程）写 child_template_id，artifact_outputs 表示交给下一步的产物；" +
			"preview（预览构建）写 script（构建命令）与 preview_entry（入口页相对路径，如 out/index.html）。" +
			"edges 只表达向前的顺序流转，元素写成 {\"source\":\"上游节点id\",\"target\":\"下游节点id\"}，" +
			"必须从上游指向下游，严禁反向边、自环或任何环依赖；" +
			"需要表达打回/返工/失败重试时，不要新增反向 edge，改用节点的 on_failure 与 reject_to" +
			"（on_failure 取 reject 时必须给 reject_to，且 reject_to 必须是该节点之前的上游节点 id，不能指向自己或下游）。" +
			"规则：gate_commands 是派生字段不要输出；carry_over 默认 true；" +
			"artifact_outputs 必须是数组，元素写成对象 {\"name\":\"报告\",\"path\":\"out/report.md\",\"media_type\":\"text/markdown\",\"required\":true,\"check\":{\"type\":\"exists\"}}，" +
			"不要写成字符串；executor 同样必须是对象；" +
			"skills、mcp 只能从给定清单中原样选择，禁止编造；清单没有合适的就留空或省略（沿用角色默认），" +
			"不要写不在清单里的名字；" +
			"skills、mcp、task_refs、acceptance_criteria 只能是字符串数组（如 \"mcp\":[\"know-kb\"]），不要写成对象数组；" +
			"agent/script/sop/preview 的 on_failure 只能取 loop|reject|fail|human。" +
			"选型规则：确定性外部采集/构建/脚本计算优先用 script；纯分析、写作、审阅用 agent；" +
			"需要联网/API 但清单里没有合适技能/MCP 时，优先用 script 节点完成确定性采集，不要把不存在的能力写进 skills/mcp。" +
			"若某步骤找不到合适的技能/MCP（含用户点名但未安装的），在 capability_gaps 里逐条说明：" +
			"[{\"node_id\":\"节点id\",\"need\":\"缺少的能力\",\"reason\":\"清单里为何没有合适项\",\"suggestion\":\"建议安装/配置什么或替代方案\"}]；" +
			"用户点名但未安装的技能/MCP 不要写进节点 skills/mcp（会被移除），只写进 capability_gaps；没有缺口输出 []。", nil
	case OrchestrateModeNode:
		return "你是 SOP 节点编排助手。只输出 {\"ops\":[...],\"capability_gaps\":[...]}，op 只能是 set|add_node|remove_node|add_edge|remove_edge。" +
			"add_edge 只能从上游指向下游，禁止生成反向边、自环或任何环依赖。" +
			"改字段前先看节点 type，只改该类型适用的字段：" +
			"agent→executor/task_prompt/extra_rules/skills/mcp/artifact_outputs；" +
			"script→script/artifact_outputs；" +
			"approval→approver_hint/reject_to/approval_timeout_hours/approval_timeout_action；" +
			"sop→child_template_id/artifact_outputs；" +
			"preview→script/preview_entry/artifact_outputs。" +
			"executor.agent_id / cli_kind / model / skills / mcp 必须来自给定清单，不要编造。" +
			"选型规则：确定性外部采集/构建/脚本计算优先用 script；纯分析、写作、审阅用 agent；" +
			"需要联网/API 但清单里没有合适技能/MCP 时，优先用 script 节点完成确定性采集；" +
			"找不到合适的能力（含用户点名但未安装的技能/MCP）时不要写进 skills/mcp，改写到 capability_gaps：" +
			"[{\"node_id\":\"节点id\",\"need\":\"缺少的能力\",\"reason\":\"清单里为何没有合适项\",\"suggestion\":\"建议安装/配置什么或替代方案\"}]；没有缺口输出 []。" +
			"artifact_outputs 的元素必须写成对象（{\"name\":...,\"path\":...}），不要写成字符串路径。", nil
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
