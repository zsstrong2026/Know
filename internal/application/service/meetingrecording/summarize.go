// 会议纪要的结构化生成与容错解析。
//
// 与 slice.go 一样，本文件只依赖 chat 抽象，不碰 DB / HTTP。解析器
// ParseSummaryJSON 单独导出，让「不调模型」的单测能覆盖全部脏格式分支；
// 提示词与重试逻辑留在内部，调用方只看到 Summarize 一个入口。
package meetingrecording

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
)

const (
	// summarizeCompletionBudget 是单次纪要生成的 token 上限。
	// 一小时的会议纪要（几十条要点 + 事项）在 8192 内足够；再多说明模型
	// 在复述转写而不是抽取纪要。
	summarizeCompletionBudget = 8192
	// 生成温度压得很低：纪要是抽取值，不是创作值。
	summarizeTemperature = 0.2
)

// summaryRetryInstruction 是解析失败或被截断后追加给模型的唯一要求。
//
// 与 insight 包同形但刻意不复用：那边是洞察业务域的提示词预算与错误类型，
// 跨域引用会让两处各自演进时互相牵制。
const summaryRetryInstruction = "只输出完整、合法的单个 JSON 对象，不要任何解释、前缀或 Markdown 代码围栏；" +
	"内容保持精炼，确保 JSON 在输出上限内闭合。"

// errSummaryOutputTruncated 表示模型输出撞到 token 上限，JSON 必然不完整。
var errSummaryOutputTruncated = errors.New("model output truncated by token limit")

// Summarizer 从带时间轴的转写生成结构化纪要。
type Summarizer struct {
	model chat.Chat
}

// NewSummarizer 绑定一个 chat 模型。模型由调用方按租户配置拉起，这里不做缓存。
func NewSummarizer(model chat.Chat) *Summarizer {
	return &Summarizer{model: model}
}

// Summarize 从带时间轴的转写生成结构化纪要。
//
// transcript 应已是 BuildTranscript 的输出（"HH:MM:SS 说话人: 文本"），
// atMs 由模型按行首时间换算。speakerMap 只用于给模型提供「spk0=张三」的
// 对照，参会人与负责人仍由模型从转写里取，这里不做任何推断：
// 负责人填错比空着更糟，补人名的活留给用户在界面上确认。
//
// 唯一在本地覆盖的字段是 DurationMin——模型经常把时长留空或算错，
// 而实测时长是调用方已经知道的确定值，所以有实测值时不采信模型值。
func (s *Summarizer) Summarize(
	ctx context.Context, transcript string, speakerMap map[string]string, durationMs int64,
) (*types.MeetingSummary, error) {
	if s == nil || s.model == nil {
		return nil, errors.New("会议纪要生成器缺少 chat 模型")
	}
	if strings.TrimSpace(transcript) == "" {
		return nil, errors.New("转写为空，无法生成会议纪要")
	}

	summary, err := s.callSummaryJSON(ctx, buildSummaryMessages(transcript, speakerMap, durationMs))
	if err != nil {
		return nil, fmt.Errorf("生成会议纪要失败: %w", err)
	}
	summary.DurationMin = resolveDurationMin(summary.DurationMin, durationMs)
	return summary, nil
}

// resolveDurationMin 决定纪要里的「会议时长」取哪个值。
//
// durationMs 是调用方实测的确定值，模型算出来的是估计值：只要实测值可用就
// 无条件采用，模型值只在没有实测值（durationMs == 0）时保留，避免同一段
// 录音的时长在提示词里和纪要里对不上。
func resolveDurationMin(modelValue int, durationMs int64) int {
	if durationMs > 0 {
		return durationMinutes(durationMs)
	}
	return modelValue
}

// buildSummaryMessages 组装纪要生成的两条消息。
func buildSummaryMessages(
	transcript string, speakerMap map[string]string, durationMs int64,
) []chat.Message {
	return []chat.Message{
		{Role: "system", Content: summarySystemPrompt},
		{Role: "user", Content: buildSummaryUserPrompt(transcript, speakerMap, durationMs)},
	}
}

// summarySystemPrompt 是纪要生成的系统提示词。
//
// 三条硬要求逐字来自设计文档：每条带 atMs、evidence 逐字摘录、
// 没有的信息不补。它们不是风格建议而是质量门——前端靠 atMs 回听核对，
// 靠 evidence 判断这条事项是不是模型编的。
const summarySystemPrompt = `你是会议纪要助手，从带时间轴的会议转写中抽取结构化纪要。
输出只包含一个 JSON 对象，结构必须严格匹配给定 schema。

硬要求：
1. 每一条都必须带 atMs，取该结论在转写里出现的时间点（毫秒），不得编造；
2. actionItems[].evidence 必须是转写原文的连续摘录，逐字复制，不得改写；
3. 原文没有的信息不要补，宁可少给几条，也不要推测负责人或截止日期。

输出 schema：
{"title":"会议标题","durationMinutes":47,"attendees":["张三"],"keyPoints":[{"text":"要点","atMs":521000}],"decisions":[{"text":"结论","atMs":521000}],"openQuestions":[{"text":"待定问题","atMs":521000}],"blockers":[{"text":"阻塞项","atMs":521000}],"actionItems":[{"description":"要做的事","owner":"张三","due":"2026-12-05","evidence":"张三：我出方案","atMs":2490000}]}

字段说明：
- title：不超过 20 字的会议标题，取转写里实际讨论的主题；
- durationMinutes：会议时长（分钟），与用户给出的时长一致；
- attendees：只列说话人映射里出现过的姓名，不要凭空加人；
- keyPoints / decisions / openQuestions / blockers 的 text 不超过 60 字；
- actionItems[].owner 只填转写里明确指派的负责人，没提到就留空串；
- actionItems[].due 只填转写里明确说出的日期，没提到就留空串，不要换算或推测；
- atMs 取该内容所在转写行行首的时间（HH:MM:SS 换算成毫秒）；
- 某一类没有内容时输出空数组 []，不要省略字段、不要输出 null；
- 只输出 JSON 对象本身：不要 Markdown 代码围栏，不要任何解释文字。`

// buildSummaryUserPrompt 组装用户消息：时长 + 说话人映射 + 转写全文。
//
// 说话人映射按标签排序后再拼接：map 的遍历顺序随机，不稳定会让同一段
// 音频两次生成拿到不同提示词，既破坏可复现性，也让提示词缓存失效。
func buildSummaryUserPrompt(transcript string, speakerMap map[string]string, durationMs int64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "会议时长：%d 分钟\n", durationMinutes(durationMs))
	fmt.Fprintf(&b, "说话人映射：%s\n\n", formatSpeakerMap(speakerMap))
	b.WriteString("转写全文：\n")
	b.WriteString(transcript)
	return b.String()
}

// formatSpeakerMap 渲染 "spk0=张三, spk1=李四"；空映射给出显式说明，
// 避免模型看到空值后自己编一个说话人列表。
func formatSpeakerMap(speakerMap map[string]string) string {
	if len(speakerMap) == 0 {
		return "（未提供，按转写里的原始标签称呼）"
	}
	labels := make([]string, 0, len(speakerMap))
	for label := range speakerMap {
		labels = append(labels, label)
	}
	sort.Strings(labels)

	parts := make([]string, 0, len(labels))
	for _, label := range labels {
		name := strings.TrimSpace(speakerMap[label])
		if name == "" {
			parts = append(parts, label)
			continue
		}
		parts = append(parts, label+"="+name)
	}
	return strings.Join(parts, ", ")
}

// durationMinutes 把毫秒换成分钟，不足一分钟按一分钟算。
//
// 取整方向是有意的：向上取整让 90 秒的短会显示「2 分钟」而不是「1 分钟」，
// 也避免几十秒的录音在提示词里变成「会议时长：0 分钟」——那会让模型
// 误以为没有内容可抽。
func durationMinutes(durationMs int64) int {
	if durationMs <= 0 {
		return 0
	}
	return int((durationMs + 59999) / 60000)
}

// callSummaryJSON 调模型并解析；失败或被截断时追加「只输出完整 JSON」重试一次。
//
// 与 insight 包 callChatJSON 同构，但错误类型与预算都是本域的，
// 不 import 那个包——洞察的业务错误不该出现在会议纪要的错误链里。
func (s *Summarizer) callSummaryJSON(
	ctx context.Context, messages []chat.Message,
) (*types.MeetingSummary, error) {
	first, firstErr := s.attempt(ctx, messages)
	if firstErr == nil {
		return first, nil
	}

	retryMessages := make([]chat.Message, 0, len(messages)+1)
	retryMessages = append(retryMessages, messages...)
	retryMessages = append(retryMessages, chat.Message{Role: "user", Content: summaryRetryInstruction})

	second, secondErr := s.attempt(ctx, retryMessages)
	if secondErr == nil {
		return second, nil
	}
	return nil, fmt.Errorf("%w (第一次尝试: %v)", secondErr, firstErr)
}

// attempt 执行一次调用 + 解析，把「调用失败 / 被截断 / 解析失败」统一成 error。
func (s *Summarizer) attempt(ctx context.Context, messages []chat.Message) (*types.MeetingSummary, error) {
	resp, err := s.model.Chat(ctx, messages, &chat.ChatOptions{
		Temperature:         summarizeTemperature,
		MaxCompletionTokens: summarizeCompletionBudget,
	})
	if err != nil {
		return nil, fmt.Errorf("model call failed: %w", err)
	}
	if resp == nil {
		return nil, errors.New("model returned empty response")
	}
	if isTruncatedFinish(resp.FinishReason) {
		return nil, fmt.Errorf("%w (budget=%d)", errSummaryOutputTruncated, summarizeCompletionBudget)
	}
	if strings.TrimSpace(resp.Content) == "" {
		return nil, errors.New("model returned empty content")
	}
	return ParseSummaryJSON(resp.Content)
}

// isTruncatedFinish 判断 finish_reason 是否表示输出不完整
// （OpenAI 系用 length，部分厂商用 max_tokens；流被中断时由本仓库的
// types.FinishReasonIncomplete 标记）。
func isTruncatedFinish(reason string) bool {
	switch strings.ToLower(strings.TrimSpace(reason)) {
	case "length", "max_tokens", types.FinishReasonIncomplete:
		return true
	default:
		return false
	}
}

// ParseSummaryJSON 解析模型输出。
//
// 容错顺序：去 BOM → 去代码围栏 → 截取第一个 { 到最后一个 } → 反序列化。
// 截取区间而不是直接 Unmarshal，是为了容忍「好的，这是结果：」这类前缀和
// 「以上。」这类后缀——它们极常见，为此重试一次模型并不划算。
//
// 截断或语法错误的 JSON 一律报错，绝不做「补齐括号」式的修复：补出来的
// 纪要看起来完整却是编的，比直接失败危险得多。
func ParseSummaryJSON(raw string) (*types.MeetingSummary, error) {
	text := stripCodeFence(strings.TrimPrefix(strings.TrimSpace(raw), "\ufeff"))

	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start < 0 || end < start {
		return nil, errors.New("模型输出里没有完整的 JSON 对象")
	}

	var summary types.MeetingSummary
	if err := json.Unmarshal([]byte(text[start:end+1]), &summary); err != nil {
		return nil, fmt.Errorf("解析会议纪要 JSON 失败: %w", err)
	}
	normalizeSummary(&summary)
	dropUntraceableSummaryItems(&summary)
	return &summary, nil
}

// stripCodeFence 去掉 ```json ... ``` / ``` ... ``` 两种围栏。
//
// 没有围栏时原样返回；围栏内的语言标记（json / JSON）一并去掉，否则
// 「json{...}」这种带标记的残片会干扰后续截取。
func stripCodeFence(text string) string {
	idx := strings.Index(text, "```")
	if idx < 0 {
		return text
	}
	text = strings.TrimSpace(text[idx+3:])
	if strings.HasPrefix(strings.ToLower(text), "json") {
		text = text[4:]
	}
	if end := strings.Index(text, "```"); end >= 0 {
		text = text[:end]
	}
	return strings.TrimSpace(text)
}

// dropUntraceableSummaryItems 剔除无法回溯到转写时间点的条目。
//
// 提示词里的「宁可少给几条」只是劝导，模型仍可能给 atMs=0 或空 evidence 的
// 条目——前者会让前端跳到 00:00，后者等于一条没有原文支撑的编造事项。
// 所以这里按同一规则在代码里兜底：atMs 非正、文本为空、actionItem 的
// description 或 evidence 为空/纯空白，一律丢弃；宁可少一条，不留不可核对的条目。
func dropUntraceableSummaryItems(s *types.MeetingSummary) {
	s.KeyPoints = filterTraceablePoints(s.KeyPoints)
	s.Decisions = filterTraceablePoints(s.Decisions)
	s.OpenQuestions = filterTraceablePoints(s.OpenQuestions)
	s.Blockers = filterTraceablePoints(s.Blockers)

	items := make([]types.MeetingActionItem, 0, len(s.ActionItems))
	for _, item := range s.ActionItems {
		if item.AtMs <= 0 || strings.TrimSpace(item.Description) == "" ||
			strings.TrimSpace(item.Evidence) == "" {
			continue
		}
		items = append(items, item)
	}
	s.ActionItems = items
}

// filterTraceablePoints 保留同时具备正时间锚点与非空文本的条目。
func filterTraceablePoints(points []types.MeetingPoint) []types.MeetingPoint {
	kept := make([]types.MeetingPoint, 0, len(points))
	for _, p := range points {
		if p.AtMs <= 0 || strings.TrimSpace(p.Text) == "" {
			continue
		}
		kept = append(kept, p)
	}
	return kept
}

// normalizeSummary 把 nil 切片换成空切片。
//
// 不换的话序列化出来是 null，前端要同时处理 null 和 [] 两种空态；
// 而模型在「某一类没有内容」时既可能省略字段也可能给 null，所以兜底只能在这里做。
func normalizeSummary(s *types.MeetingSummary) {
	if s.Attendees == nil {
		s.Attendees = []string{}
	}
	if s.KeyPoints == nil {
		s.KeyPoints = []types.MeetingPoint{}
	}
	if s.Decisions == nil {
		s.Decisions = []types.MeetingPoint{}
	}
	if s.OpenQuestions == nil {
		s.OpenQuestions = []types.MeetingPoint{}
	}
	if s.Blockers == nil {
		s.Blockers = []types.MeetingPoint{}
	}
	if s.ActionItems == nil {
		s.ActionItems = []types.MeetingActionItem{}
	}
}
