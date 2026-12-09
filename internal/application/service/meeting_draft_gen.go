package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
)

// ErrItemDraftParse 模型输出无法解析为事项草稿（handler 映射 400，提示重试）。
var ErrItemDraftParse = errors.New("meeting: item drafts output is not valid JSON")

// ErrItemDraftEmpty 讨论中没有可整理为事项的内容。
var ErrItemDraftEmpty = errors.New("meeting: no actionable items in discussion")

// itemDraftPromptSchema 是要求模型输出的 JSON 结构说明。
// parent_seq 指向本批内更早条目的 seq（从 1 开始），0 表示顶层；最多两级。
const itemDraftPromptSchema = `{
  "items": [
    {
      "title": "事项标题（必填，动宾短语，不超过 60 字）",
      "description": "事项描述：背景、要做什么、完成标准，可含方案要点",
      "kind": "requirement | task | bug | tech_debt 之一",
      "priority": "P0 | P1 | P2 | P3 之一",
      "owner": "建议负责人（没有就留空字符串）",
      "acceptance": "可验证的验收标准",
      "parent_seq": 0
    }
  ]
}`

// buildItemDraftPrompt 组装「整理为事项」提示词（纯函数，单测覆盖）。
func buildItemDraftPrompt(
	room *types.MeetingRoom,
	messages []*types.MeetingMessage,
	progress string,
	nameOf func(agentID string) string,
) string {
	var b strings.Builder
	b.WriteString("你是会议室主持人。现在要把本次讨论收敛为可以直接进入 SOP 工作台的事项清单。\n")
	fmt.Fprintf(&b, "会议主题：%s\n", effectiveTopic(room))
	if room.Description != "" {
		b.WriteString("会议描述：" + room.Description + "\n")
	}
	if room.SourceKind == types.MeetingSourceKindSopItem && room.SourceID != "" {
		b.WriteString("本次会议由一条既有事项发起，讨论结果应围绕解决该事项展开。\n")
	}
	if progress != "" {
		b.WriteString("\n议程进度：\n" + progress + "\n")
	}
	fmt.Fprintf(&b, "\n【讨论记录（共 %d 条，按时间顺序）】\n", len(messages))
	for i, m := range messages {
		fmt.Fprintf(&b, "%d. %s：%s\n", i+1, nameOf(m.SenderID), truncate(m.Content, 800))
	}
	b.WriteString("\n【输出要求】\n")
	b.WriteString("1. 只输出一个 JSON 对象，不要输出解释、Markdown 代码块之外的任何文字。\n")
	b.WriteString("2. 结构严格如下：\n" + itemDraftPromptSchema + "\n")
	b.WriteString("3. 事项必须来自讨论记录中的结论、行动项或待办，不得凭空新增；没有可执行内容时输出 {\"items\": []}。\n")
	b.WriteString("4. 最多两级：子事项的 parent_seq 指向同一批次内更早条目的 seq，顶层填 0。\n")
	b.WriteString("5. 优先级按讨论中的紧迫性判断，未提及用 P2；负责人只在讨论中明确提及时填写。\n")
	return b.String()
}

// parseItemDraftSpecs 从模型输出中提取 JSON 并解析：
// 兼容 ```json 代码块与前后废话，只取第一个 { 到最后一个 } 的区间。
func parseItemDraftSpecs(content string) ([]types.MeetingItemDraftSpec, error) {
	text := strings.TrimSpace(content)
	if start := strings.Index(text, "{"); start >= 0 {
		if end := strings.LastIndex(text, "}"); end > start {
			text = text[start : end+1]
		}
	}
	var payload struct {
		Items []types.MeetingItemDraftSpec `json:"items"`
	}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrItemDraftParse, err)
	}
	specs := types.NormalizeMeetingItemDraftSpecs(payload.Items)
	if len(specs) == 0 {
		return nil, ErrItemDraftEmpty
	}
	return specs, nil
}

// GenerateItemDrafts 主持人基于讨论记录输出事项草稿规格：只生成不落库，落库由业务层负责。
func (e *meetingEngine) GenerateItemDrafts(ctx context.Context, room *types.MeetingRoom) ([]types.MeetingItemDraftSpec, error) {
	messages, progress := e.collectSolutionContext(ctx, room)
	if len(messages) == 0 {
		return nil, ErrNoDiscussionMessages
	}
	hostChat, err := e.resolveHostChat(ctx)
	if err != nil {
		return nil, err
	}
	nameOf := func(agentID string) string { return e.agentDisplayName(ctx, room.ID, agentID) }
	resp, err := hostChat.Chat(ctx,
		[]chat.Message{{Role: "user", Content: buildItemDraftPrompt(room, messages, progress, nameOf)}},
		&chat.ChatOptions{Temperature: 0.2},
	)
	if err != nil {
		return nil, fmt.Errorf("host generate item drafts: %w", err)
	}
	return parseItemDraftSpecs(resp.Content)
}
