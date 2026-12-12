package types

import (
	"errors"
	"fmt"
	"strings"
)

// 工作台「AI 新建目标」的请求与结果契约。
//
// 与「事项识别」的分工：识别是「文档正文 → 候选事项」的单次抽取；这里是
// 「用户困境 → 多轮追问 → 目标 + 子事项 + 决策文档」的两阶段规划，对话历史由
// 前端整段带回（服务端不落会话），因此同一端点天然无状态、可随时中断重来。

// WorkbenchAIPlanMaxRounds 是追问轮数上限：到上限后只允许出方案。
//
// 与前端「直接出方案」共用同一个上限：轮次由请求里的 round 声明，服务端强制兜底，
// 避免前端被绕过时无限追问。
const WorkbenchAIPlanMaxRounds = 3

// 长度上限：困境原文与单条对话消息都按用户可见字符计数。
const (
	WorkbenchAIPlanGoalMaxRunes    = 4000
	WorkbenchAIPlanMessageMaxRunes = 4000
	// WorkbenchAIPlanHistoryMax 是带回的历史消息条数上限（一轮问答 2 条）。
	WorkbenchAIPlanHistoryMax = 24
	// WorkbenchAIPlanTasksMax 是子事项条数上限。
	WorkbenchAIPlanTasksMax = 12
	// WorkbenchAIPlanMarkdownMaxRunes 是决策文档 Markdown 的上限。
	WorkbenchAIPlanMarkdownMaxRunes = 30000
)

// 两个阶段：clarify 只追问，plan 给方案。
const (
	WorkbenchAIPlanPhaseClarify = "clarify"
	WorkbenchAIPlanPhasePlan    = "plan"
)

var (
	// ErrWorkbenchAIPlanEmptyGoal 表示首轮没带困境原文。
	ErrWorkbenchAIPlanEmptyGoal = errors.New("workbench plan ai: goal is required")
	// ErrWorkbenchAIPlanBadPayload 表示模型输出不是合法的规划 JSON。
	ErrWorkbenchAIPlanBadPayload = errors.New("workbench plan ai: model output is not valid plan")
)

// WorkbenchAIPlanMessage 是前端带回的一条对话消息。
type WorkbenchAIPlanMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// WorkbenchAIPlanRequest 一次规划请求。
//
// Goal 始终是用户最初的困境原文（每轮都带），History 是此前的完整问答；
// Round 是已完成的追问轮数，到上限或 ForcePlan 为真时服务端只出方案。
type WorkbenchAIPlanRequest struct {
	Goal      string                   `json:"goal"`
	History   []WorkbenchAIPlanMessage `json:"history"`
	Round     int                      `json:"round"`
	ForcePlan bool                     `json:"force_plan"`
	AgentID   string                   `json:"agent_id"`
	// UseKnowledge 缺省为 true：默认检索当前用户的私有工作知识库。
	UseKnowledge   *bool    `json:"use_knowledge"`
	ExistingTitles []string `json:"existing_titles"`
}

// WorkbenchAIPlanQuestion 是澄清阶段的一个追问；Guess 是模型的推测答案。
type WorkbenchAIPlanQuestion struct {
	Question string `json:"question"`
	Guess    string `json:"guess"`
}

// WorkbenchAIPlanGoal 是目标事项的字段投影（写入事项表时按列配置补值）。
type WorkbenchAIPlanGoal struct {
	Title    string `json:"title"`
	Summary  string `json:"summary,omitempty"`
	Due      string `json:"due,omitempty"`
	Priority string `json:"priority,omitempty"`
}

// WorkbenchAIPlanTask 是一条子事项。
type WorkbenchAIPlanTask struct {
	Title string `json:"title"`
	Due   string `json:"due,omitempty"`
	// DurationDays 是模型估算的工期（天）；子事项起止日由客户端按目标截止日倒排。
	DurationDays int    `json:"duration_days,omitempty"`
	Priority     string `json:"priority,omitempty"`
	Note         string `json:"note,omitempty"`
}

// WorkbenchAIPlanCard 是本端点的返回体：两个阶段共用一张卡，靠 Phase 区分。
type WorkbenchAIPlanCard struct {
	Phase      string                    `json:"phase"`
	Round      int                       `json:"round"`
	Questions  []WorkbenchAIPlanQuestion `json:"questions,omitempty"`
	Goal       *WorkbenchAIPlanGoal      `json:"goal,omitempty"`
	Tasks      []WorkbenchAIPlanTask     `json:"tasks,omitempty"`
	Acceptance string                    `json:"acceptance,omitempty"`
	// Markdown 是可直接存档的完整决策记录。
	Markdown   string                 `json:"markdown,omitempty"`
	References []WorkbenchAIReference `json:"references,omitempty"`
	ModelID    string                 `json:"model_id,omitempty"`
	AgentID    string                 `json:"agent_id,omitempty"`
}

// UseKnowledgeBase 判断本次是否检索工作知识库（缺省开启）。
func (r *WorkbenchAIPlanRequest) UseKnowledgeBase() bool {
	if r == nil || r.UseKnowledge == nil {
		return true
	}
	return *r.UseKnowledge
}

// Normalize 归一化请求：去空白、裁剪超限的历史与参考列表。
func (r *WorkbenchAIPlanRequest) Normalize() {
	if r == nil {
		return
	}
	r.Goal = strings.TrimSpace(r.Goal)
	r.AgentID = strings.TrimSpace(r.AgentID)
	if r.Round < 0 {
		r.Round = 0
	}
	if r.Round > WorkbenchAIPlanMaxRounds {
		r.Round = WorkbenchAIPlanMaxRounds
	}
	// 历史只保留最近若干条：更早的内容已折叠进模型前几轮的结论里。
	if len(r.History) > WorkbenchAIPlanHistoryMax {
		r.History = r.History[len(r.History)-WorkbenchAIPlanHistoryMax:]
	}
	normalized := make([]WorkbenchAIPlanMessage, 0, len(r.History))
	for _, message := range r.History {
		role := strings.ToLower(strings.TrimSpace(message.Role))
		if role != "user" && role != "assistant" {
			continue
		}
		content := strings.TrimSpace(message.Content)
		if content == "" {
			continue
		}
		normalized = append(normalized, WorkbenchAIPlanMessage{
			Role:    role,
			Content: truncateWorkbenchRunes(content, WorkbenchAIPlanMessageMaxRunes),
		})
	}
	r.History = normalized
	r.ExistingTitles = trimList(r.ExistingTitles, 200)
}

// Validate 校验困境原文与规模；错误交给 handler 映射成 400 / 2402。
func (r *WorkbenchAIPlanRequest) Validate() error {
	if r == nil || strings.TrimSpace(r.Goal) == "" {
		return ErrWorkbenchAIPlanEmptyGoal
	}
	if runeLen(r.Goal) > WorkbenchAIPlanGoalMaxRunes {
		return &WorkbenchAILengthError{
			Field: "goal", Limit: WorkbenchAIPlanGoalMaxRunes, Actual: runeLen(r.Goal),
		}
	}
	return nil
}

// WorkbenchAIPlanPayload 是模型必须返回的 JSON 结构（与 Card 同形，少引用与模型标识）。
type WorkbenchAIPlanPayload struct {
	Phase      string                    `json:"phase"`
	Questions  []WorkbenchAIPlanQuestion `json:"questions"`
	Goal       *WorkbenchAIPlanGoal      `json:"goal"`
	Tasks      []WorkbenchAIPlanTask     `json:"tasks"`
	Acceptance string                    `json:"acceptance"`
	Markdown   string                    `json:"markdown"`
}

// Validate 归一化模型输出，并按「轮次上限 / 强制出方案」纠正阶段。
//
// 模型偶尔会在信息足够时仍继续追问、或在信息不足时提前出方案：
// 这里只做硬约束纠偏，不因为格式小瑕疵整批作废。
func (p *WorkbenchAIPlanPayload) Validate(forcePlan bool) error {
	if p == nil {
		return fmt.Errorf("%w: payload is nil", ErrWorkbenchAIPlanBadPayload)
	}
	p.Phase = strings.ToLower(strings.TrimSpace(p.Phase))

	// 强制出方案：忽略追问，按方案卡校验。
	if forcePlan {
		p.Phase = WorkbenchAIPlanPhasePlan
	}
	if p.Phase == "" {
		// 没声明阶段时按内容判断：有方案就出方案，否则继续追问。
		if p.Goal != nil && strings.TrimSpace(p.Goal.Title) != "" {
			p.Phase = WorkbenchAIPlanPhasePlan
		} else {
			p.Phase = WorkbenchAIPlanPhaseClarify
		}
	}

	if p.Phase == WorkbenchAIPlanPhaseClarify {
		questions := make([]WorkbenchAIPlanQuestion, 0, len(p.Questions))
		for _, question := range p.Questions {
			text := strings.TrimSpace(question.Question)
			if text == "" {
				continue
			}
			questions = append(questions, WorkbenchAIPlanQuestion{
				Question: truncateWorkbenchRunes(text, 200),
				Guess:    truncateWorkbenchRunes(strings.TrimSpace(question.Guess), 400),
			})
			if len(questions) >= 5 {
				break
			}
		}
		if len(questions) == 0 {
			// 声称追问却一个问题都没有：视为输出跑偏，触发前端重试而不是空转。
			return fmt.Errorf("%w: clarify phase has no questions", ErrWorkbenchAIPlanBadPayload)
		}
		p.Questions = questions
		p.Goal = nil
		p.Tasks = nil
		p.Markdown = ""
		p.Acceptance = ""
		return nil
	}

	// 方案阶段：目标标题必填，其余字段做长度与枚举清洗。
	if p.Goal == nil || strings.TrimSpace(p.Goal.Title) == "" {
		return fmt.Errorf("%w: plan phase missing goal title", ErrWorkbenchAIPlanBadPayload)
	}
	p.Goal.Title = truncateWorkbenchRunes(strings.TrimSpace(p.Goal.Title), 80)
	p.Goal.Summary = truncateWorkbenchRunes(strings.TrimSpace(p.Goal.Summary), 500)
	p.Goal.Due = normalizeDueDate(p.Goal.Due)
	p.Goal.Priority = normalizePriority(p.Goal.Priority)

	tasks := make([]WorkbenchAIPlanTask, 0, len(p.Tasks))
	for _, task := range p.Tasks {
		title := strings.TrimSpace(task.Title)
		if title == "" {
			continue
		}
		tasks = append(tasks, WorkbenchAIPlanTask{
			Title: truncateWorkbenchRunes(title, 80),
			Due:   normalizeDueDate(task.Due),
			// 工期夹到 0–90 天：0 表示模型没给，前端会补默认工期再倒排。
			DurationDays: clampDurationDays(task.DurationDays),
			Priority:     normalizePriority(task.Priority),
			Note:         truncateWorkbenchRunes(strings.TrimSpace(task.Note), 300),
		})
		if len(tasks) >= WorkbenchAIPlanTasksMax {
			break
		}
	}
	if len(tasks) == 0 {
		return fmt.Errorf("%w: plan phase has no tasks", ErrWorkbenchAIPlanBadPayload)
	}
	p.Tasks = tasks
	p.Acceptance = truncateWorkbenchRunes(strings.TrimSpace(p.Acceptance), 1000)
	p.Markdown = truncateWorkbenchRunes(strings.TrimSpace(p.Markdown), WorkbenchAIPlanMarkdownMaxRunes)
	p.Questions = nil
	return nil
}

// clampDurationDays 把工期夹到 0–90 天：0 表示模型没给，由前端补默认工期。
func clampDurationDays(value int) int {
	if value < 0 {
		return 0
	}
	if value > 90 {
		return 90
	}
	return value
}

// normalizePriority 只留 P0 / P1 / P2，其它写法一律清空（交给列默认值）。
func normalizePriority(value string) string {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "P0":
		return "P0"
	case "P1":
		return "P1"
	case "P2":
		return "P2"
	default:
		return ""
	}
}
