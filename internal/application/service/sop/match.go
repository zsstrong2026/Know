package sop

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

// ---- 匹配结论三态与骨架形态常量 ----
const (
	TemplateMatchStatusMatched       = "matched"
	TemplateMatchStatusNoTemplate    = "no_template"
	TemplateMatchStatusOutOfBoundary = "out_of_boundary"

	TemplateBasisBreakdown = "breakdown"
	TemplateBasisDraft     = "draft"

	TemplateShapeSingleStep    = "single_step"
	TemplateShapeReviewLoop    = "review_loop"
	TemplateShapeMultiStep     = "multi_step"
	TemplateShapeIterativeLoop = "iterative_loop"
	TemplateShapeOther         = "other"

	TemplateOutReasonNoDeliverable         = "no_deliverable"
	TemplateOutReasonOneOff                = "one_off"
	TemplateOutReasonUnsupportedCapability = "unsupported_capability"

	TemplateSuggestionNoTemplate = "create_without_template"
	TemplateSuggestionAdjust     = "adjust_scope"
	TemplateSuggestionSplit      = "split_into_sub_items"
)

var templateMissingLabels = map[string]string{
	"title":       "标题",
	"description": "初步想法",
	"attachments": "附件",
}

var templateOutReasonLabels = map[string]string{
	TemplateOutReasonNoDeliverable:         "无交付物 / 无完成判据",
	TemplateOutReasonOneOff:                "一次性事项，无需复用流程",
	TemplateOutReasonUnsupportedCapability: "需要模板暂不支持的能力",
}

var templateShapeLabels = map[string]string{
	TemplateShapeSingleStep:    "单步生成",
	TemplateShapeReviewLoop:    "生成→人工确认→打回返工",
	TemplateShapeMultiStep:     "多步串行→汇总报告",
	TemplateShapeIterativeLoop: "闭环迭代→不过返工直到过检",
}

var templateValidSuggestions = map[string]bool{
	TemplateSuggestionNoTemplate: true,
	TemplateSuggestionAdjust:     true,
	TemplateSuggestionSplit:      true,
}

// TemplateMatchInput 模板匹配的输入上下文（breakdown 与独立端点共用）。
type TemplateMatchInput struct {
	ProjectID   string
	Title       string
	Description string
	Kind        string
	Attachments []string
	Goal        string
	Acceptance  string
	SubItems    []SubItem
	Basis       string
	AgentID     string
}

// TemplateMissingInput 缺失输入提示（由服务端按 input_required 与已有输入确定性计算）。
type TemplateMissingInput struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// TemplateSkeleton 流程骨架摘要（从模板 definition 自动推导）。
type TemplateSkeleton struct {
	Shape                string   `json:"shape"`
	NodeCount            int      `json:"node_count"`
	HasHumanGate         bool     `json:"has_human_gate"`
	AdvancedCapabilities []string `json:"advanced_capabilities"`
}

// TemplateOutput 交付物摘要。
type TemplateOutput struct {
	Name      string `json:"name"`
	MediaType string `json:"media_type"`
}

// TemplateCapabilitySummary 模板能力摘要（供人看与模型匹配共用）。
type TemplateCapabilitySummary struct {
	TemplateID          string           `json:"template_id"`
	Name                string           `json:"name"`
	Description         string           `json:"description"`
	AppliesToKinds      []string         `json:"applies_to_kinds"`
	InputRequired       []string         `json:"input_required"`
	Skeleton            TemplateSkeleton `json:"skeleton"`
	Outputs             []TemplateOutput `json:"outputs"`
	OnSuccessItemStatus string           `json:"on_success_item_status,omitempty"`
}

// TemplateMatchCandidate 推荐模板条目（主选 / 备选共用）。
type TemplateMatchCandidate struct {
	TemplateID    string                 `json:"template_id"`
	Name          string                 `json:"name"`
	Reason        string                 `json:"reason"`
	MissingInputs []TemplateMissingInput `json:"missing_inputs"`
}

// TemplateMatchClosest 最接近的模板及差异。
type TemplateMatchClosest struct {
	TemplateID string   `json:"template_id"`
	Name       string   `json:"name"`
	Diffs      []string `json:"diffs"`
}

// TemplateOutOfBoundaryReason 超出能力边界的一条原因。
type TemplateOutOfBoundaryReason struct {
	Code   string `json:"code"`
	Label  string `json:"label"`
	Detail string `json:"detail"`
}

// TemplateOutOfBoundary 超出能力边界的原因与替代建议。
type TemplateOutOfBoundary struct {
	Reasons     []TemplateOutOfBoundaryReason `json:"reasons"`
	Suggestions []string                      `json:"suggestions"`
}

// TemplateMatch 模板匹配结论（三态之一）。
type TemplateMatch struct {
	Basis          string                   `json:"basis"`
	Status         string                   `json:"status"`
	Reason         string                   `json:"reason"`
	LibraryEmpty   bool                     `json:"library_empty"`
	Primary        *TemplateMatchCandidate  `json:"primary"`
	Alternatives   []TemplateMatchCandidate `json:"alternatives"`
	Closest        *TemplateMatchClosest    `json:"closest"`
	OutOfBoundary  *TemplateOutOfBoundary   `json:"out_of_boundary"`
	SuggestedShape string                   `json:"suggested_shape,omitempty"`
	TemplateCount  int                      `json:"template_count"`
}

// rawTemplateMatch 模型输出的原始匹配结构（字段以 id 引用，名称与缺失项由服务端回填）。
type rawTemplateMatch struct {
	Status                 string `json:"status"`
	Reason                 string `json:"reason"`
	PrimaryTemplateID      string `json:"primary_template_id"`
	PrimaryReason          string `json:"primary_reason"`
	AlternativeTemplateIDs []struct {
		TemplateID string `json:"template_id"`
		Reason     string `json:"reason"`
	} `json:"alternative_template_ids"`
	ClosestTemplateID string   `json:"closest_template_id"`
	ClosestDiffs      []string `json:"closest_diffs"`
	OutOfBoundary     *struct {
		Reasons []struct {
			Code   string `json:"code"`
			Detail string `json:"detail"`
		} `json:"reasons"`
		Suggestions []string `json:"suggestions"`
	} `json:"out_of_boundary"`
	SuggestedShape string `json:"suggested_shape"`
}

// publishedTemplates 取参与匹配的候选模板：仅已发布，含全局与本项目（含内置）。
func (s *AIService) publishedTemplates(
	ctx context.Context, tenantID uint64, projectID string,
) []types.SopTemplate {
	if s.templates == nil {
		return nil
	}
	list, err := s.templates.ListByTenant(ctx, tenantID, projectID)
	if err != nil {
		return nil
	}
	out := make([]types.SopTemplate, 0, len(list))
	for _, tpl := range list {
		if tpl.Status == types.SopTemplateStatusPublished {
			out = append(out, tpl)
		}
	}
	return out
}

// BuildTemplateCapabilitySummary 从模板定义推导能力摘要（§3.2 四要素）。
func BuildTemplateCapabilitySummary(tpl types.SopTemplate) TemplateCapabilitySummary {
	def := tpl.Definition
	inputRequired := make([]string, 0, len(def.InputSchema))
	for _, k := range def.InputSchema {
		if k = strings.TrimSpace(k); k != "" {
			inputRequired = append(inputRequired, k)
		}
	}
	if len(inputRequired) == 0 {
		inputRequired = []string{"title", "description", "attachments"}
	}

	var (
		hasApproval bool
		hasReject   bool
		agentCount  int
		advanced    = map[string]bool{}
		outputs     = make([]TemplateOutput, 0)
		seenOutput  = map[string]bool{}
	)
	for _, n := range def.Nodes {
		switch n.Type {
		case types.SopNodeTypeApproval:
			hasApproval = true
		case types.SopNodeTypeAgent, "":
			agentCount++
		case types.SopNodeTypeScript:
			advanced["script"] = true
		case types.SopNodeTypeSOP:
			advanced["sub_sop"] = true
		case types.SopNodeTypePreview:
			advanced["preview"] = true
		}
		if strings.TrimSpace(n.RejectTo) != "" && n.Type != types.SopNodeTypeApproval {
			hasReject = true
		}
		for _, a := range n.ArtifactOutputs {
			name := strings.TrimSpace(a.Name)
			if name == "" || seenOutput[name] {
				continue
			}
			seenOutput[name] = true
			outputs = append(outputs, TemplateOutput{Name: name, MediaType: a.MediaType})
		}
	}
	shape := TemplateShapeOther
	switch {
	case hasApproval:
		shape = TemplateShapeReviewLoop
	case len(def.Nodes) <= 1 && agentCount == 1:
		shape = TemplateShapeSingleStep
	case hasReject:
		shape = TemplateShapeIterativeLoop
	case agentCount >= 2:
		shape = TemplateShapeMultiStep
	case len(def.Nodes) == 0:
		shape = TemplateShapeOther
	}
	advList := make([]string, 0, 3)
	for _, k := range []string{"script", "sub_sop", "preview"} {
		if advanced[k] {
			advList = append(advList, k)
		}
	}
	return TemplateCapabilitySummary{
		TemplateID:     tpl.ID,
		Name:           tpl.Name,
		Description:    tpl.Description,
		AppliesToKinds: []string{},
		InputRequired:  inputRequired,
		Skeleton: TemplateSkeleton{
			Shape:                shape,
			NodeCount:            len(def.Nodes),
			HasHumanGate:         hasApproval,
			AdvancedCapabilities: advList,
		},
		Outputs:             outputs,
		OnSuccessItemStatus: def.OnSuccessItemStatus,
	}
}

// templateCandidates 取候选模板并转成能力摘要。
func (s *AIService) templateCandidates(
	ctx context.Context, tenantID uint64, projectID string,
) []TemplateCapabilitySummary {
	tpls := s.publishedTemplates(ctx, tenantID, projectID)
	out := make([]TemplateCapabilitySummary, 0, len(tpls))
	for _, tpl := range tpls {
		out = append(out, BuildTemplateCapabilitySummary(tpl))
	}
	return out
}

// missingInputsFor 服务端确定性计算：模板 input_required 中当前缺失的输入。
func missingInputsFor(cand TemplateCapabilitySummary, in TemplateMatchInput) []TemplateMissingInput {
	missing := make([]TemplateMissingInput, 0)
	for _, key := range cand.InputRequired {
		absent := false
		switch key {
		case "title":
			absent = strings.TrimSpace(in.Title) == ""
		case "description":
			absent = strings.TrimSpace(in.Description) == ""
		case "attachments":
			absent = len(in.Attachments) == 0
		}
		if absent {
			label := templateMissingLabels[key]
			if label == "" {
				label = key
			}
			missing = append(missing, TemplateMissingInput{Key: key, Label: label})
		}
	}
	return missing
}

// matchRulesPrompt 匹配规则与输出契约（breakdown 与独立端点共用）。
func matchRulesPrompt(candidates []TemplateCapabilitySummary) string {
	if len(candidates) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n【模板匹配】在输出流程匹配结论时必须遵守以下规则：\n")
	b.WriteString("1. 先判断事项是否超出流程模板能力边界：无交付物/无完成判据（纯讨论、纯记录、开放探索）、一次性不可复用不构成步骤流程、或需要模板表达不了的能力（实时多轮对话、条件分支等），满足任一即 status=\"out_of_boundary\"。\n")
	b.WriteString("2. 在边界内：有匹配 → status=\"matched\"，从候选清单选 1 个 primary_template_id + primary_reason，可给 0~2 个 alternative_template_ids；无匹配 → status=\"no_template\"，可给 closest_template_id 与 closest_diffs。\n")
	b.WriteString("3. 只能引用候选清单里的 template_id，禁止编造；没有合适模板时不要硬凑。\n")
	b.WriteString("4. 缺失输入（如缺少附件）属于部分匹配，不视为不匹配。\n")
	b.WriteString("5. 匹配字段结构：{\"template_match\":{\"status\":\"matched|no_template|out_of_boundary\",\"reason\":\"总体结论\",\"primary_template_id\":\"\",\"primary_reason\":\"\",\"alternative_template_ids\":[{\"template_id\":\"\",\"reason\":\"\"}],\"closest_template_id\":\"\",\"closest_diffs\":[\"差异说明\"],\"out_of_boundary\":{\"reasons\":[{\"code\":\"no_deliverable|one_off|unsupported_capability\",\"detail\":\"具体原因\"}],\"suggestions\":[\"create_without_template\",\"adjust_scope\",\"split_into_sub_items\"]},\"suggested_shape\":\"single_step|review_loop|multi_step|iterative_loop\"}}\n")
	b.WriteString("【候选流程模板清单】\n")
	raw, _ := json.Marshal(candidates)
	b.Write(raw)
	b.WriteString("\n")
	return b.String()
}

// matchContextPrompt 拼接事项侧上下文（梳理结果优先，未梳理退回标题与想法）。
func matchContextPrompt(in TemplateMatchInput) string {
	var b strings.Builder
	fmt.Fprintf(&b, "事项标题：%s\n", strings.TrimSpace(in.Title))
	if v := strings.TrimSpace(in.Kind); v != "" {
		fmt.Fprintf(&b, "事项类型：%s\n", v)
	}
	if v := strings.TrimSpace(in.Description); v != "" {
		fmt.Fprintf(&b, "初步想法：%s\n", v)
	}
	if len(in.Attachments) > 0 {
		fmt.Fprintf(&b, "已有附件：%s\n", strings.Join(in.Attachments, "、"))
	}
	if v := strings.TrimSpace(in.Goal); v != "" {
		fmt.Fprintf(&b, "梳理后的目标：%s\n", v)
	}
	if v := strings.TrimSpace(in.Acceptance); v != "" {
		fmt.Fprintf(&b, "验收口径：%s\n", v)
	}
	if len(in.SubItems) > 0 {
		lines := make([]string, 0, len(in.SubItems))
		for _, sub := range in.SubItems {
			line := sub.Title
			if strings.TrimSpace(sub.Description) != "" {
				line += "：" + sub.Description
			}
			lines = append(lines, line)
		}
		fmt.Fprintf(&b, "建议步骤/子项：%s\n", strings.Join(lines, "；"))
	}
	return b.String()
}

const matchOnlySystemPrompt = "你是流程模板匹配助手。只输出一个 JSON 对象，不要解释、不要用 Markdown 代码块。" +
	"只输出 {\"template_match\":{...}} 结构（规则见下方【模板匹配】）。不能引用候选清单之外的模板 id。" +
	"不评估模板质量之外的事情。"

// MatchTemplate 独立匹配端点：按标题+想法（draft）或梳理结果（breakdown）给出三态结论。
func (s *AIService) MatchTemplate(
	ctx context.Context, tenantID uint64, in TemplateMatchInput,
) (*TemplateMatch, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, ErrSopItemTitleRequired
	}
	in.Title = title
	basis := strings.TrimSpace(in.Basis)
	if basis != TemplateBasisBreakdown && basis != TemplateBasisDraft {
		if strings.TrimSpace(in.Goal) != "" || strings.TrimSpace(in.Acceptance) != "" {
			basis = TemplateBasisBreakdown
		} else {
			basis = TemplateBasisDraft
		}
	}
	in.Basis = basis
	candidates := s.templateCandidates(ctx, tenantID, in.ProjectID)
	if len(candidates) == 0 {
		return normalizeTemplateMatch(nil, in, candidates), nil
	}
	system := matchOnlySystemPrompt + matchRulesPrompt(candidates)
	prompt := matchContextPrompt(in) + "\n请按系统规则输出模板匹配结论。"
	text, _, err := s.runner.Ask(ctx, AIRequest{
		TenantID:     tenantID,
		System:       system,
		Prompt:       prompt,
		AgentID:      strings.TrimSpace(in.AgentID),
		SessionLabel: "template_match",
		SessionTitle: truncateRunes("模板匹配 · "+title, 80),
	})
	if err != nil {
		return nil, err
	}
	raw, err := parseRawTemplateMatch(text)
	if err != nil {
		return nil, err
	}
	return normalizeTemplateMatch(raw, in, candidates), nil
}

// parseRawTemplateMatch 解析模型输出（兼容直接输出 template_match 对象或包一层）。
func parseRawTemplateMatch(text string) (*rawTemplateMatch, error) {
	body := extractJSON(text)
	var wrapped struct {
		TemplateMatch *rawTemplateMatch `json:"template_match"`
	}
	if err := json.Unmarshal([]byte(body), &wrapped); err == nil && wrapped.TemplateMatch != nil {
		return wrapped.TemplateMatch, nil
	}
	var raw rawTemplateMatch
	if err := json.Unmarshal([]byte(body), &raw); err != nil {
		return nil, fmt.Errorf("%w：%v", ErrSopAIOutputInvalid, err)
	}
	return &raw, nil
}

// normalizeTemplateMatch 按 §3.7 做白名单校验、一致性修复、名称回填与缺失输入重算。
func normalizeTemplateMatch(
	raw *rawTemplateMatch, in TemplateMatchInput, candidates []TemplateCapabilitySummary,
) *TemplateMatch {
	basis := in.Basis
	if basis == "" {
		basis = TemplateBasisDraft
	}
	res := &TemplateMatch{
		Basis:         basis,
		Status:        TemplateMatchStatusNoTemplate,
		Primary:       nil,
		Alternatives:  []TemplateMatchCandidate{},
		Closest:       nil,
		OutOfBoundary: nil,
		TemplateCount: len(candidates),
		LibraryEmpty:  len(candidates) == 0,
	}
	if len(candidates) == 0 {
		res.Reason = "还没有可用流程模板"
		return res
	}
	byID := make(map[string]TemplateCapabilitySummary, len(candidates))
	for _, c := range candidates {
		byID[c.TemplateID] = c
	}
	findCand := func(id string) (TemplateCapabilitySummary, bool) {
		c, ok := byID[strings.TrimSpace(id)]
		return c, ok
	}
	buildCandidate := func(id, reason string) (TemplateMatchCandidate, bool) {
		c, ok := findCand(id)
		if !ok {
			return TemplateMatchCandidate{}, false
		}
		return TemplateMatchCandidate{
			TemplateID:    c.TemplateID,
			Name:          c.Name,
			Reason:        truncateRunes(strings.TrimSpace(reason), 200),
			MissingInputs: missingInputsFor(c, in),
		}, true
	}

	if raw == nil {
		res.Reason = "未从模型返回匹配结论"
		return res
	}
	status := strings.TrimSpace(raw.Status)
	if status != TemplateMatchStatusMatched &&
		status != TemplateMatchStatusNoTemplate &&
		status != TemplateMatchStatusOutOfBoundary {
		status = TemplateMatchStatusNoTemplate
	}
	res.Reason = truncateRunes(strings.TrimSpace(raw.Reason), 200)
	if shape := strings.TrimSpace(raw.SuggestedShape); templateShapeLabels[shape] != "" {
		res.SuggestedShape = shape
	}

	switch status {
	case TemplateMatchStatusOutOfBoundary:
		res.Status = TemplateMatchStatusOutOfBoundary
		ob := &TemplateOutOfBoundary{
			Reasons:     []TemplateOutOfBoundaryReason{},
			Suggestions: []string{},
		}
		if raw.OutOfBoundary != nil {
			for _, r := range raw.OutOfBoundary.Reasons {
				code := strings.TrimSpace(r.Code)
				if templateOutReasonLabels[code] == "" {
					code = TemplateOutReasonUnsupportedCapability
				}
				detail := truncateRunes(strings.TrimSpace(r.Detail), 120)
				if detail == "" {
					detail = res.Reason
				}
				ob.Reasons = append(ob.Reasons, TemplateOutOfBoundaryReason{
					Code: code, Label: templateOutReasonLabels[code], Detail: detail,
				})
			}
			for _, s := range raw.OutOfBoundary.Suggestions {
				if templateValidSuggestions[strings.TrimSpace(s)] {
					ob.Suggestions = append(ob.Suggestions, strings.TrimSpace(s))
				}
			}
		}
		if len(ob.Reasons) == 0 {
			ob.Reasons = append(ob.Reasons, TemplateOutOfBoundaryReason{
				Code:   TemplateOutReasonUnsupportedCapability,
				Label:  templateOutReasonLabels[TemplateOutReasonUnsupportedCapability],
				Detail: res.Reason,
			})
		}
		if len(ob.Suggestions) == 0 {
			ob.Suggestions = []string{TemplateSuggestionNoTemplate, TemplateSuggestionAdjust, TemplateSuggestionSplit}
		}
		res.OutOfBoundary = ob
		if c, ok := findCand(raw.ClosestTemplateID); ok {
			res.Closest = &TemplateMatchClosest{
				TemplateID: c.TemplateID, Name: c.Name,
				Diffs: truncateDiffs(raw.ClosestDiffs),
			}
		}
		if res.Reason == "" {
			res.Reason = "事项超出当前流程模板能力边界"
		}
		return res

	case TemplateMatchStatusMatched:
		primary, ok := buildCandidate(raw.PrimaryTemplateID, raw.PrimaryReason)
		alts := make([]TemplateMatchCandidate, 0, 2)
		for _, a := range raw.AlternativeTemplateIDs {
			if len(alts) >= 2 {
				break
			}
			if strings.TrimSpace(a.TemplateID) == strings.TrimSpace(raw.PrimaryTemplateID) {
				continue
			}
			if cand, ok := buildCandidate(a.TemplateID, a.Reason); ok {
				alts = append(alts, cand)
			}
		}
		if !ok && len(alts) > 0 {
			// 主选无效时提升第一个有效备选
			primary = alts[0]
			alts = alts[1:]
			ok = true
		}
		if !ok {
			res.Status = TemplateMatchStatusNoTemplate
			if res.Reason == "" {
				res.Reason = "未找到可直接匹配的模板"
			}
			if c, ok := findCand(raw.ClosestTemplateID); ok {
				res.Closest = &TemplateMatchClosest{
					TemplateID: c.TemplateID, Name: c.Name,
					Diffs: truncateDiffs(raw.ClosestDiffs),
				}
			}
			return res
		}
		res.Status = TemplateMatchStatusMatched
		res.Primary = &primary
		// 去重备选
		dedup := alts[:0]
		seen := map[string]bool{primary.TemplateID: true}
		for _, a := range alts {
			if !seen[a.TemplateID] {
				seen[a.TemplateID] = true
				dedup = append(dedup, a)
			}
		}
		res.Alternatives = dedup
		if res.Reason == "" {
			res.Reason = "现有模板中有 1 个可覆盖本事项"
		}
		return res

	default: // no_template
		res.Status = TemplateMatchStatusNoTemplate
		if c, ok := findCand(raw.ClosestTemplateID); ok {
			res.Closest = &TemplateMatchClosest{
				TemplateID: c.TemplateID, Name: c.Name,
				Diffs: truncateDiffs(raw.ClosestDiffs),
			}
		}
		if res.Reason == "" {
			res.Reason = "当前模板库里没有匹配的模板"
		}
		return res
	}
}

func truncateDiffs(diffs []string) []string {
	out := make([]string, 0, len(diffs))
	for _, d := range diffs {
		if d = truncateRunes(strings.TrimSpace(d), 120); d != "" {
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		out = []string{"与事项目标或产出要求存在差异"}
	}
	return out
}
