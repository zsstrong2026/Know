// content_judge.go 交付物内容的 AI 校验实现（engine.ContentJudgeFunc 的真实实现）。
//
// 模型选路沿用评测服务的口径：优先取工作区默认的 KnowledgeQA 聊天模型，
// 没有再退到第一个可用的同类模型；都不存在就返回明确错误，由引擎按「放行 + 说明」处理。
package sop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/application/service/sop/engine"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
)

// contentJudgeMaxSamples 单次送审的交付物份数上限（再多 prompt 会失控）。
const contentJudgeMaxSamples = 4

// ContentJudgeDeps 内容校验的外部依赖。
type ContentJudgeDeps struct {
	Models interface {
		ListModels(ctx context.Context) ([]*types.Model, error)
		GetChatModel(ctx context.Context, modelID string) (chat.Chat, error)
	}
}

// ContentJudgeService 把交付物正文交给聊天模型逐条核对验收标准。
type ContentJudgeService struct {
	d ContentJudgeDeps
}

// NewContentJudgeService 构造内容校验服务；Models 为 nil 时判定一律失败（引擎侧放行）。
func NewContentJudgeService(d ContentJudgeDeps) *ContentJudgeService {
	return &ContentJudgeService{d: d}
}

// Judge 实现 engine.ContentJudgeFunc。
func (s *ContentJudgeService) Judge(
	ctx context.Context, req engine.ContentJudgeRequest,
) (engine.ContentJudgeResult, error) {
	if s == nil || s.d.Models == nil {
		return engine.ContentJudgeResult{}, errors.New("内容校验未配置模型服务")
	}
	criteria := make([]string, 0, len(req.Criteria))
	for _, c := range req.Criteria {
		if text := strings.TrimSpace(c); text != "" {
			criteria = append(criteria, text)
		}
	}
	if len(criteria) == 0 {
		return engine.ContentJudgeResult{Pass: true}, nil
	}
	if len(req.Samples) == 0 {
		return engine.ContentJudgeResult{Pass: true}, nil
	}
	samples := req.Samples
	if len(samples) > contentJudgeMaxSamples {
		samples = samples[:contentJudgeMaxSamples]
	}

	model, err := s.resolveModel(ctx)
	if err != nil {
		return engine.ContentJudgeResult{}, err
	}
	resp, err := model.Chat(ctx, []chat.Message{
		{Role: "user", Content: buildContentJudgePrompt(req.NodeName, req.TaskPrompt, criteria, samples)},
	}, &chat.ChatOptions{})
	if err != nil {
		return engine.ContentJudgeResult{}, fmt.Errorf("调用判定模型失败：%w", err)
	}
	if resp == nil || strings.TrimSpace(resp.Content) == "" {
		return engine.ContentJudgeResult{}, errors.New("判定模型没有返回内容")
	}
	return parseContentJudgeOutput(resp.Content, criteria)
}

// resolveModel 挑一个聊天模型：优先工作区默认的 KnowledgeQA 模型。
func (s *ContentJudgeService) resolveModel(ctx context.Context) (chat.Chat, error) {
	models, err := s.d.Models.ListModels(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取模型列表失败：%w", err)
	}
	var fallback *types.Model
	for _, m := range models {
		if m == nil || m.Type != types.ModelTypeKnowledgeQA {
			continue
		}
		if m.IsDefault {
			return s.d.Models.GetChatModel(ctx, m.ID)
		}
		if fallback == nil {
			fallback = m
		}
	}
	if fallback == nil {
		return nil, errors.New("工作区没有可用的聊天模型，无法做内容校验")
	}
	return s.d.Models.GetChatModel(ctx, fallback.ID)
}

// buildContentJudgePrompt 组装判定提示词。要求模型只输出 JSON 数组，
// 每条对应一条验收标准，便于逐条定位返工意见。
func buildContentJudgePrompt(nodeName, taskPrompt string, criteria []string, samples []engine.ContentSample) string {
	var b strings.Builder
	b.WriteString("你是交付物质量审核员。请逐条核对下面每一份交付物是否满足全部验收标准。\n\n")
	if strings.TrimSpace(nodeName) != "" {
		b.WriteString("这一步的名称：" + strings.TrimSpace(nodeName) + "\n")
	}
	if strings.TrimSpace(taskPrompt) != "" {
		b.WriteString("这一步要做的事：" + strings.TrimSpace(taskPrompt) + "\n")
	}
	b.WriteString("\n验收标准：\n")
	for i, c := range criteria {
		fmt.Fprintf(&b, "%d. %s\n", i+1, c)
	}
	b.WriteString("\n交付物：\n")
	for _, sample := range samples {
		fmt.Fprintf(&b, "\n=== %s（%s） ===\n%s\n", sample.Name, sample.MediaType, sample.Text)
		if sample.Truncated {
			b.WriteString("（注意：该文件内容过长，上文已截断；不要因为看不见尾部而判定不通过）\n")
		}
	}
	b.WriteString("\n只输出 JSON 数组，不要任何解释文字。数组元素与验收标准一一对应，顺序一致：\n")
	b.WriteString(`[{"index":1,"pass":true,"reason":"一句话说明"}]`)
	return b.String()
}

// parseContentJudgeOutput 容错解析判定结果。
//
// 允许的偏差：
//   - 代码块围栏、JSON 前后夹着说明文字（截取首个 [ 到末个 ]）；
//   - 条目数与判据数不一致 —— 视为校验异常，交由引擎放行，不误判返工；
//   - 单条 reason 缺失 —— 用判据原文兜底，保证返工意见可读。
func parseContentJudgeOutput(text string, criteria []string) (engine.ContentJudgeResult, error) {
	start := strings.Index(text, "[")
	end := strings.LastIndex(text, "]")
	if start < 0 || end <= start {
		return engine.ContentJudgeResult{}, errors.New("判定结果不是 JSON 数组")
	}
	var items []struct {
		Index  int    `json:"index"`
		Pass   bool   `json:"pass"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(text[start:end+1]), &items); err != nil {
		return engine.ContentJudgeResult{}, fmt.Errorf("判定结果解析失败：%w", err)
	}
	if len(items) != len(criteria) {
		return engine.ContentJudgeResult{}, fmt.Errorf(
			"判定条目数（%d）与验收标准条数（%d）不一致", len(items), len(criteria))
	}
	result := engine.ContentJudgeResult{Pass: true}
	for i, item := range items {
		if item.Pass {
			continue
		}
		reason := strings.TrimSpace(item.Reason)
		criterion := criteria[i]
		if idx := item.Index - 1; idx >= 0 && idx < len(criteria) {
			criterion = criteria[idx]
		}
		if reason == "" {
			result.Failures = append(result.Failures, criterion+"：未满足")
		} else {
			result.Failures = append(result.Failures, criterion+"："+reason)
		}
		result.Pass = false
	}
	return result, nil
}
