// AI 辅助创建主题：把用户的一句需求描述扩写成可编辑的主题草稿（不落库）。
package insight

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
)

// insightInstructionsMaxRunes 是主题口径（instructions）的最大长度。
const insightInstructionsMaxRunes = 8000

// suggestOutput 是模型返回的主题草稿结构。
type suggestOutput struct {
	Name         string                   `json:"name"`
	Description  string                   `json:"description"`
	Sensitive    bool                     `json:"sensitive"`
	Instructions string                   `json:"instructions"`
	Dimensions   []types.InsightDimension `json:"dimensions"`
}

// SuggestTheme 调用模型生成主题草稿；结果只返回给前端预览，是否创建由用户确认。
func (s *Service) SuggestTheme(
	ctx context.Context, requirement string,
) (*types.CreateInsightThemeRequest, error) {
	if _, _, err := callerScope(ctx); err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(requirement)
	if trimmed == "" {
		return nil, apperrors.NewValidationError("requirement is required")
	}
	if utf8.RuneCountInString(trimmed) > types.InsightSuggestRequirementMaxRunes {
		return nil, apperrors.NewValidationError("requirement is too long")
	}
	model, err := s.chatModelFor(ctx)
	if err != nil {
		return nil, err
	}
	var out suggestOutput
	if err := callChatJSON(ctx, model, buildSuggestMessages(trimmed), &out); err != nil {
		logger.Warnf(ctx, "insight suggest: model call failed: %v", err)
		return nil, apperrors.NewInternalServerError("insight theme suggestion failed")
	}
	return buildSuggestedTheme(out, trimmed), nil
}

// buildSuggestMessages 组装主题扩写提示词。
//
// 强调「只声明看什么、怎么判断」：报告结构由系统统一，模型不要写报告骨架，
// 否则生成的维度会和模板报告骨架冲突。
func buildSuggestMessages(requirement string) []chat.Message {
	system := `你是「墨匣·洞察」的主题设计助手。用户会用一句话描述他想从自己的文档里看什么，
你需要把它扩写成一个可编辑的洞察主题草稿。

主题只声明「看什么、怎么判断」，报告结构由系统统一，所以不要写报告骨架、不要写章节标题。

规则：
- name：不超过 12 个字，能直接作为主题名；
- description：一句话，说明这个主题回答什么问题（不超过 40 个字）；
- dimensions：3-6 个分析维度，每个维度必须能被文档证据判断；
  name 是不超过 8 个字的维度名，criteria 是「怎么判断」的口径（不超过 40 个字），scale 固定 "0-100"；
- instructions：给分析模型的口径说明，2-4 句，强调看实际行为与代价、区分原文与推断、不用标签替代证据；
- sensitive：只有涉及价值观、人格倾向、亲密关系等隐私判断时才为 true；
- 严格输出单个 JSON 对象，不要 Markdown 代码围栏或额外解释。

输出结构：
{"name":"","description":"","sensitive":false,"instructions":"","dimensions":[{"name":"","criteria":"","scale":"0-100"}]}`
	return []chat.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: fmt.Sprintf("我的需求：%s", requirement)},
	}
}

// buildSuggestedTheme 把模型输出收敛成合法草稿：去空、限长、维度 1–8 个。
//
// 这里刻意不报错而是补默认值：结果只是预览稿，用户可以继续编辑，
// 因为一个字段不合规就让整次生成失败对用户没有帮助。
func buildSuggestedTheme(out suggestOutput, requirement string) *types.CreateInsightThemeRequest {
	name := truncateRunes(strings.TrimSpace(out.Name), 80)
	if name == "" {
		name = truncateRunes(requirement, 20)
	}
	description := truncateRunes(strings.TrimSpace(out.Description), 200)

	dims := make([]types.InsightDimension, 0, len(out.Dimensions))
	for _, dim := range out.Dimensions {
		if len(dims) >= 8 {
			break
		}
		dimName := strings.TrimSpace(dim.Name)
		if dimName == "" || utf8.RuneCountInString(dimName) > types.InsightDimensionMaxLen {
			continue
		}
		scale := strings.TrimSpace(dim.Scale)
		if scale == "" {
			scale = "0-100"
		}
		dims = append(dims, types.InsightDimension{
			Name:     dimName,
			Criteria: strings.TrimSpace(dim.Criteria),
			Scale:    scale,
		})
	}
	if len(dims) == 0 {
		dims = append(dims, types.InsightDimension{
			Name:     "核心结论",
			Criteria: "从文档中提炼与该主题相关的结论",
			Scale:    "0-100",
		})
	}

	return &types.CreateInsightThemeRequest{
		Name:         name,
		Description:  description,
		Sensitive:    out.Sensitive,
		Instructions: truncateRunes(strings.TrimSpace(out.Instructions), insightInstructionsMaxRunes),
		Dimensions:   dims,
	}
}
