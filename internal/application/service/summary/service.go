// Package summary 实现墨匣「总结」：方案 CRUD、范围预览与两阶段 SSE 生成。
//
// 数据源只有当前用户的画布文档（workbench_items, kind=canvas）：
// 不读知识库、会议或事项本体，避免同一段内容被重复统计。
package summary

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// EmitFunc 写出一帧 SSE；返回 false 表示客户端已断开，生成应尽快收尾。
type EmitFunc func(event string, data map[string]any) bool

// Service 总结服务。
type Service struct {
	repo   interfaces.WorkbenchRepository
	models interfaces.ModelService

	mu      sync.Mutex
	running map[string]struct{}
}

// NewService 构造服务。
func NewService(repo interfaces.WorkbenchRepository, models interfaces.ModelService) *Service {
	return &Service{repo: repo, models: models, running: make(map[string]struct{})}
}

// callerScope 从 ctx 取租户与用户；工作台数据严格按用户隔离。
func callerScope(ctx context.Context) (uint64, string, error) {
	caller := types.CallerFromContext(ctx)
	if caller.TenantID == 0 {
		return 0, "", apperrors.NewUnauthorizedError("workspace context is required")
	}
	if caller.UserID == "" || types.IsSyntheticUserID(caller.UserID) {
		return 0, "", apperrors.NewUnauthorizedError("workbench requires a real user")
	}
	return caller.TenantID, caller.UserID, nil
}

func notFound(message string) error {
	return apperrors.NewWorkbenchNotFoundError(message)
}

// ListPlans 返回方案列表，并标记引用的用户模板是否缺失。
func (s *Service) ListPlans(ctx context.Context) ([]*types.WorkbenchSummaryPlanView, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	plans, err := s.repo.ListSummaryPlans(ctx, tenantID, ownerID)
	if err != nil {
		return nil, err
	}
	out := make([]*types.WorkbenchSummaryPlanView, 0, len(plans))
	for _, plan := range plans {
		missing := s.templateMissing(ctx, tenantID, ownerID, plan)
		out = append(out, plan.ToView(missing))
	}
	return out, nil
}

// GetPlan 读取单个方案。
func (s *Service) GetPlan(ctx context.Context, id string) (*types.WorkbenchSummaryPlanView, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	plan, err := s.repo.GetSummaryPlan(ctx, tenantID, ownerID, id)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return nil, notFound("summary plan not found")
	}
	return plan.ToView(s.templateMissing(ctx, tenantID, ownerID, plan)), nil
}

// CreatePlan 创建方案；用户模板只记 id，内置模板保存前端提交的正文快照。
func (s *Service) CreatePlan(
	ctx context.Context, req *types.SummaryPlanRequest,
) (*types.WorkbenchSummaryPlanView, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	if err := req.Validate(); err != nil {
		return nil, mapPlanValidation(err)
	}
	count, err := s.repo.CountSummaryPlans(ctx, tenantID, ownerID)
	if err != nil {
		return nil, err
	}
	if count >= types.WorkbenchSummaryMaxPlans {
		return nil, apperrors.NewBadRequestError("summary plan quota exceeded")
	}

	plan := &types.WorkbenchSummaryPlan{
		ID:             uuid.NewString(),
		TenantID:       tenantID,
		OwnerID:        ownerID,
		Name:           req.Name,
		TemplateSource: req.TemplateSource,
		TemplateName:   req.TemplateName,
		TemplateText:   req.TemplateText,
		DateField:      req.DateField,
		DefaultRange:   req.DefaultRange,
		TagMode:        req.TagMode,
		Instruction:    req.Instruction,
		OutputLanguage: req.OutputLanguage,
		ModelID:        req.ModelID,
		CreatedAt:      time.Now().UTC(),
		UpdatedAt:      time.Now().UTC(),
	}
	plan.SetTagIDs(uniqueStrings(req.TagIDs))
	if err := s.applyUserTemplate(ctx, tenantID, ownerID, plan, req.TemplateID); err != nil {
		return nil, err
	}
	if err := s.repo.CreateSummaryPlan(ctx, plan); err != nil {
		return nil, err
	}
	logger.Infof(ctx, "[workbench] summary plan created id=%s template=%s", plan.ID, plan.TemplateSource)
	return plan.ToView(s.templateMissing(ctx, tenantID, ownerID, plan)), nil
}

// UpdatePlan 覆盖式更新方案配置（名称/模板/时间窗口/标签/模型等）。
func (s *Service) UpdatePlan(
	ctx context.Context, id string, req *types.SummaryPlanRequest,
) (*types.WorkbenchSummaryPlanView, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	if err := req.Validate(); err != nil {
		return nil, mapPlanValidation(err)
	}
	existing, err := s.repo.GetSummaryPlan(ctx, tenantID, ownerID, id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, notFound("summary plan not found")
	}

	fields := map[string]any{
		"name":            req.Name,
		"template_source": req.TemplateSource,
		"template_name":   req.TemplateName,
		"template_text":   req.TemplateText,
		"date_field":      req.DateField,
		"default_range":   req.DefaultRange,
		"tag_mode":        req.TagMode,
		"tag_ids":         encodeTagIDs(req.TagIDs),
		"instruction":     req.Instruction,
		"output_language": req.OutputLanguage,
		"model_id":        req.ModelID,
	}
	if req.TemplateSource == types.WorkbenchSummaryTemplateUser {
		tpl, tplErr := s.repo.GetTemplateWithContent(ctx, tenantID, ownerID, req.TemplateID)
		if tplErr != nil {
			return nil, tplErr
		}
		if tpl == nil {
			return nil, apperrors.NewBadRequestError("template not found")
		}
		fields["template_id"] = tpl.ID
		fields["template_name"] = tpl.Name
	} else {
		fields["template_id"] = nil
	}
	updated, err := s.repo.UpdateSummaryPlan(ctx, tenantID, ownerID, id, fields)
	if err != nil {
		return nil, err
	}
	if updated == nil {
		return nil, notFound("summary plan not found")
	}
	return updated.ToView(s.templateMissing(ctx, tenantID, ownerID, updated)), nil
}

// DeletePlan 硬删方案；已生成的历史记录保留。
func (s *Service) DeletePlan(ctx context.Context, id string) error {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return err
	}
	affected, err := s.repo.DeleteSummaryPlan(ctx, tenantID, ownerID, id)
	if err != nil {
		return err
	}
	if affected == 0 {
		return notFound("summary plan not found")
	}
	return nil
}

// Preview 返回范围确认清单：默认排除带「总结」标签的产物。
func (s *Service) Preview(
	ctx context.Context, req *types.SummaryPreviewRequest,
) (*types.WorkbenchSummaryPreviewResult, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	plan, err := s.repo.GetSummaryPlan(ctx, tenantID, ownerID, req.PlanID)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return nil, notFound("summary plan not found")
	}
	dateField := req.DateField
	if strings.TrimSpace(dateField) == "" {
		dateField = plan.DateField
	}
	start, end, startDate, endDate, err := resolveRange(req.From, req.To, req.Timezone)
	if err != nil {
		return nil, err
	}
	tagIDs := plan.TagIDs()
	tagMode := plan.TagMode
	// 范围页允许临时改标签与「总结」产物是否纳入；空数组表示沿用方案。
	if req.TagIDs != nil {
		tagIDs = uniqueStrings(req.TagIDs)
	}
	if strings.TrimSpace(req.TagMode) != "" {
		if req.TagMode == types.WorkbenchSummaryTagModeAll {
			tagMode = types.WorkbenchSummaryTagModeAll
		} else {
			tagMode = types.WorkbenchSummaryTagModeAny
		}
	}
	includeSummaryTag := req.IncludeSummaryTag
	includeTotal, err := s.repo.CountSummarySourceItems(
		ctx, tenantID, ownerID, dateField, start, end, tagIDs, tagMode, true,
	)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListSummarySourceItems(
		ctx, tenantID, ownerID, dateField, start, end, tagIDs, tagMode, includeSummaryTag,
		types.WorkbenchSummaryPreviewLimit,
	)
	if err != nil {
		return nil, err
	}

	result := &types.WorkbenchSummaryPreviewResult{
		DateField:  dateField,
		RangeStart: startDate,
		RangeEnd:   endDate,
		Timezone:   normalizedTimezone(req.Timezone),
		Items:      make([]*types.WorkbenchSummaryPreviewItem, 0, len(rows)),
	}
	usable := 0
	for _, row := range rows {
		text := strings.TrimSpace(row.Text)
		chars := utf8.RuneCountInString(text)
		if chars == 0 {
			result.Skipped++
		} else if usable < types.WorkbenchSummaryMaxDocs {
			usable++
			if chars > types.WorkbenchSummaryDocTextLimit {
				chars = types.WorkbenchSummaryDocTextLimit
			}
			result.TotalChars += chars
		}
		result.Items = append(result.Items, &types.WorkbenchSummaryPreviewItem{
			ID:        row.ID,
			Title:     row.Title,
			Chars:     utf8.RuneCountInString(text),
			UpdatedAt: row.UpdatedAt,
			CreatedAt: row.CreatedAt,
			TagNames:  nonNilStrings(row.TagNames),
		})
	}
	excluded := 0
	if !includeSummaryTag {
		if count, countErr := s.countExcludedByTag(
			ctx, tenantID, ownerID, dateField, start, end, tagIDs, tagMode,
		); countErr == nil {
			excluded = count
		}
	}
	total := int(includeTotal) - excluded
	if total < 0 {
		total = 0
	}
	result.Total = total
	result.ExcludedByTag = excluded
	result.Usable = usable
	result.Truncated = total > len(rows)
	return result, nil
}

// ListRuns 历史记录（不含正文）。
func (s *Service) ListRuns(ctx context.Context, limit int) ([]*types.WorkbenchSummaryRunSummary, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListSummaryRuns(ctx, tenantID, ownerID, limit)
	if err != nil {
		return nil, err
	}
	out := make([]*types.WorkbenchSummaryRunSummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.ToSummary())
	}
	return out, nil
}

// GetRun 历史详情（含正文）。
func (s *Service) GetRun(ctx context.Context, id string) (*types.WorkbenchSummaryRun, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	run, err := s.repo.GetSummaryRun(ctx, tenantID, ownerID, id)
	if err != nil {
		return nil, err
	}
	if run == nil {
		return nil, notFound("summary run not found")
	}
	return run, nil
}

// Run 同步执行一次总结：阶段一逐篇压缩，阶段二按模板汇总并以 delta 帧流式输出。
//
// 同一用户同时只允许一个任务；第二次直接返回 429，避免并发打满模型配额。
func (s *Service) Run(
	ctx context.Context, req *types.StartSummaryRunRequest, emit EmitFunc,
) (*types.WorkbenchSummaryRun, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	plan, err := s.repo.GetSummaryPlan(ctx, tenantID, ownerID, req.PlanID)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return nil, notFound("summary plan not found")
	}
	templateText, missing, err := s.planTemplate(ctx, tenantID, ownerID, plan)
	if err != nil {
		return nil, err
	}
	if missing {
		return nil, apperrors.NewBadRequestError("summary plan template is missing or empty")
	}
	model, err := s.chatModelFor(ctx, plan.ModelID)
	if err != nil {
		return nil, err
	}
	unlock, err := s.acquire(tenantID, ownerID)
	if err != nil {
		return nil, err
	}
	defer unlock()

	dateField := req.DateField
	if strings.TrimSpace(dateField) == "" {
		dateField = plan.DateField
	}
	start, end, startDate, endDate, err := resolveRange(req.From, req.To, req.Timezone)
	if err != nil {
		return nil, err
	}
	docs, err := s.loadRunDocs(ctx, tenantID, ownerID, plan, dateField, start, end, req.ItemIDs)
	if err != nil {
		return nil, err
	}
	if len(docs) == 0 {
		return nil, apperrors.NewBadRequestError("no documents with content in the selected range")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = plan.Name
		if startDate != "" && endDate != "" {
			title = fmt.Sprintf("%s · %s ~ %s", plan.Name, startDate, endDate)
		}
	}

	now := time.Now().UTC()
	run := &types.WorkbenchSummaryRun{
		ID:         uuid.NewString(),
		TenantID:   tenantID,
		OwnerID:    ownerID,
		PlanID:     &plan.ID,
		PlanName:   plan.Name,
		Title:      title,
		Status:     types.WorkbenchSummaryStatusRunning,
		Message:    "正在整理文档",
		DateField:  dateField,
		RangeStart: startDate,
		RangeEnd:   endDate,
		Timezone:   normalizedTimezone(req.Timezone),
		DocsTotal:  len(docs),
		ModelID:    model.GetModelID(),
		CreatedAt:  now,
	}
	if err := s.repo.CreateSummaryRun(ctx, run); err != nil {
		return nil, err
	}
	_ = s.repo.TrimSummaryRuns(ctx, tenantID, ownerID, types.WorkbenchSummaryHistoryLimit)

	emit("progress", map[string]any{
		"stage": "compress", "done": 0, "total": len(docs), "docs_total": len(docs),
		"message": "正在提炼文档要点",
	})
	summaries, used := s.compressDocs(ctx, docs, model, emit)
	if used == 0 {
		s.finishRun(ctx, tenantID, ownerID, run.ID, types.WorkbenchSummaryStatusFailed,
			0, "", "没有成功提炼出任何文档要点", "模型调用失败，请稍后重试")
		return run, apperrors.NewWorkbenchStreamBroken("failed to compress documents")
	}

	emit("progress", map[string]any{
		"stage": "summarize", "done": used, "total": len(docs), "docs_total": len(docs),
		"docs_used": used, "message": "正在按模板生成总结",
	})
	content, streamErr := s.generate(ctx, plan, templateText, summaries, model, emit)

	status := types.WorkbenchSummaryStatusDone
	message := "总结已生成"
	errText := ""
	if streamErr != nil {
		if ctx.Err() != nil {
			status = types.WorkbenchSummaryStatusCancelled
			message = "已取消，保留已生成的部分"
		} else {
			status = types.WorkbenchSummaryStatusPartial
			message = "生成中断，已保留部分内容"
			errText = streamErr.Error()
		}
	}
	s.finishRun(ctx, tenantID, ownerID, run.ID, status, used, content, message, errText)
	run.Content = content
	run.Status = status
	run.Message = message
	run.Error = errText
	run.DocsUsed = used
	finished := time.Now().UTC()
	run.FinishedAt = &finished
	if streamErr != nil {
		return run, streamErr
	}
	return run, nil
}

// planTemplate 解析方案最终模板文本；用户模板永远读取最新正文。
func (s *Service) planTemplate(
	ctx context.Context, tenantID uint64, ownerID string, plan *types.WorkbenchSummaryPlan,
) (string, bool, error) {
	if plan.TemplateSource != types.WorkbenchSummaryTemplateUser {
		text := strings.TrimSpace(plan.TemplateText)
		return text, text == "", nil
	}
	if plan.TemplateID == nil || *plan.TemplateID == "" {
		return "", true, nil
	}
	tpl, err := s.repo.GetTemplateWithContent(ctx, tenantID, ownerID, *plan.TemplateID)
	if err != nil {
		return "", false, err
	}
	if tpl == nil {
		return "", true, nil
	}
	text := strings.TrimSpace(tpl.TextContent)
	return text, text == "", nil
}

// templateMissing 只判断缺失，不返回正文。
func (s *Service) templateMissing(
	ctx context.Context, tenantID uint64, ownerID string, plan *types.WorkbenchSummaryPlan,
) bool {
	if plan.TemplateSource != types.WorkbenchSummaryTemplateUser {
		return strings.TrimSpace(plan.TemplateText) == ""
	}
	text, missing, err := s.planTemplate(ctx, tenantID, ownerID, plan)
	return err != nil || missing || strings.TrimSpace(text) == ""
}

// applyUserTemplate 在创建方案时校验用户模板归属并回填名称。
func (s *Service) applyUserTemplate(
	ctx context.Context, tenantID uint64, ownerID string,
	plan *types.WorkbenchSummaryPlan, templateID string,
) error {
	if plan.TemplateSource != types.WorkbenchSummaryTemplateUser {
		plan.TemplateID = nil
		return nil
	}
	tpl, err := s.repo.GetTemplateWithContent(ctx, tenantID, ownerID, templateID)
	if err != nil {
		return err
	}
	if tpl == nil {
		return apperrors.NewBadRequestError("template not found")
	}
	plan.TemplateID = &tpl.ID
	plan.TemplateName = tpl.Name
	return nil
}

// loadRunDocs 取最终参与生成的文档：指定 item_ids 时按用户手动选择，否则按方案过滤。
func (s *Service) loadRunDocs(
	ctx context.Context, tenantID uint64, ownerID string, plan *types.WorkbenchSummaryPlan,
	dateField string, start, end time.Time, itemIDs []string,
) ([]*types.WorkbenchSummarySource, error) {
	var rows []*types.WorkbenchSummarySource
	var err error
	if len(itemIDs) > 0 {
		if len(itemIDs) > types.WorkbenchSummaryMaxDocs {
			itemIDs = itemIDs[:types.WorkbenchSummaryMaxDocs]
		}
		rows, err = s.repo.GetSummarySourceItems(ctx, tenantID, ownerID, itemIDs)
	} else {
		rows, err = s.repo.ListSummarySourceItems(
			ctx, tenantID, ownerID, dateField, start, end,
			plan.TagIDs(), plan.TagMode, false, types.WorkbenchSummaryMaxDocs,
		)
	}
	if err != nil {
		return nil, err
	}
	out := make([]*types.WorkbenchSummarySource, 0, len(rows))
	for _, row := range rows {
		if strings.TrimSpace(row.Text) == "" {
			continue
		}
		if len(out) >= types.WorkbenchSummaryMaxDocs {
			break
		}
		out = append(out, row)
	}
	return out, nil
}

// compressDocs 阶段一：逐篇提炼要点，单篇失败只跳过该篇。
func (s *Service) compressDocs(
	ctx context.Context, docs []*types.WorkbenchSummarySource, model chat.Chat, emit EmitFunc,
) (string, int) {
	var b strings.Builder
	used := 0
	for index, doc := range docs {
		if ctx.Err() != nil {
			break
		}
		text := truncateRunes(strings.TrimSpace(doc.Text), types.WorkbenchSummaryDocTextLimit)
		resp, err := model.Chat(ctx, []chat.Message{
			{Role: "system", Content: "你是文档要点提炼助手。只输出与文档内容直接相关的要点，不要补充、推测或评价。"},
			{Role: "user", Content: "请把下面这篇文档压缩为 3-8 条要点，保留关键事实、结论与待办；只输出要点列表。\n\n标题：" +
				doc.Title + "\n正文：\n" + text},
		}, nil)
		if err == nil && resp != nil && strings.TrimSpace(resp.Content) != "" {
			fmt.Fprintf(&b, "## %s\n%s\n\n", doc.Title, strings.TrimSpace(resp.Content))
			used++
		} else if err != nil {
			logger.Warnf(ctx, "[workbench] summary compress doc %s failed: %v", doc.ID, err)
		}
		emit("progress", map[string]any{
			"stage": "compress", "done": index + 1, "total": len(docs),
			"docs_total": len(docs), "docs_used": used,
			"message": fmt.Sprintf("已提炼 %d/%d 篇文档", index+1, len(docs)),
		})
	}
	return b.String(), used
}

// generate 阶段二：把要点按模板汇总，边生成边输出 delta。
func (s *Service) generate(
	ctx context.Context, plan *types.WorkbenchSummaryPlan, templateText, summaries string,
	model chat.Chat, emit EmitFunc,
) (string, error) {
	system := "你是写作助手。严格按用户提供的模板结构输出 Markdown，不要编造模板之外的信息；" +
		"没有对应内容的章节保留标题并写“暂无”。"
	if strings.TrimSpace(plan.Instruction) != "" {
		system += "\n额外要求：" + plan.Instruction
	}
	if lang := strings.TrimSpace(plan.OutputLanguage); lang != "" {
		system += "\n输出语言：" + lang
	}
	user := "以下是模板：\n" + templateText + "\n\n以下是各文档要点：\n" + summaries +
		"\n请按模板汇总为一份完整总结。"

	upstream, err := model.ChatStream(ctx, []chat.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	}, nil)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for resp := range upstream {
		switch resp.ResponseType {
		case types.ResponseTypeAnswer:
			if resp.Content == "" {
				continue
			}
			b.WriteString(resp.Content)
			emit("delta", map[string]any{"text": resp.Content})
		case types.ResponseTypeError:
			msg := strings.TrimSpace(resp.Content)
			if msg == "" {
				msg = "model stream interrupted"
			}
			return b.String(), errors.New(msg)
		}
	}
	if ctx.Err() != nil {
		return b.String(), ctx.Err()
	}
	if strings.TrimSpace(b.String()) == "" {
		return "", apperrors.NewWorkbenchStreamBroken("model returned an empty summary")
	}
	return b.String(), nil
}

// finishRun 写终态；失败/取消时保留已生成内容。
func (s *Service) finishRun(
	ctx context.Context, tenantID uint64, ownerID, id, status string, docsUsed int,
	content, message, errText string,
) {
	// 用独立 context：客户端断流后原 ctx 已取消，仍要落终态。
	saveCtx := types.WithExecutionTenant(context.Background(), tenantID)
	fields := map[string]any{
		"status":      status,
		"message":     message,
		"content":     content,
		"error":       errText,
		"docs_used":   docsUsed,
		"finished_at": time.Now().UTC(),
	}
	if err := s.repo.UpdateSummaryRunFields(saveCtx, tenantID, ownerID, id, fields); err != nil {
		logger.Warnf(saveCtx, "[workbench] summary run %s finalize failed: %v", id, err)
	}
}

// acquire 单用户并发互斥；已有一个任务时返回 429。
func (s *Service) acquire(tenantID uint64, ownerID string) (func(), error) {
	key := fmt.Sprintf("%d:%s", tenantID, ownerID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.running[key]; ok {
		return nil, apperrors.NewTooManyRequestsError("a summary run is already in progress")
	}
	s.running[key] = struct{}{}
	return func() {
		s.mu.Lock()
		delete(s.running, key)
		s.mu.Unlock()
	}, nil
}

// chatModelFor 取用户选择的模型；为空时回退租户默认 KnowledgeQA 模型。
// 指定模型不可用时明确报错，不静默换模型（否则用户会拿到意料之外的输出）。
func (s *Service) chatModelFor(ctx context.Context, modelID string) (chat.Chat, error) {
	if s.models == nil {
		return nil, apperrors.NewWorkbenchNoModel()
	}
	if strings.TrimSpace(modelID) != "" {
		model, err := s.models.GetChatModel(ctx, strings.TrimSpace(modelID))
		if err != nil || model == nil {
			return nil, apperrors.NewWorkbenchNoModel().
				WithDetails(map[string]any{"reason": "model_unavailable", "model_id": modelID})
		}
		return model, nil
	}
	models, err := s.models.ListModels(ctx)
	if err != nil {
		return nil, apperrors.NewWorkbenchNoModel()
	}
	var fallback *types.Model
	for _, m := range models {
		if m.Type != types.ModelTypeKnowledgeQA {
			continue
		}
		if m.IsDefault {
			if model, getErr := s.models.GetChatModel(ctx, m.ID); getErr == nil && model != nil {
				return model, nil
			}
		}
		if fallback == nil {
			fallback = m
		}
	}
	if fallback == nil {
		return nil, apperrors.NewWorkbenchNoModel()
	}
	model, err := s.models.GetChatModel(ctx, fallback.ID)
	if err != nil || model == nil {
		return nil, apperrors.NewWorkbenchNoModel()
	}
	return model, nil
}

// countExcludedByTag 计算被「总结」标签排除的文档数。
func (s *Service) countExcludedByTag(
	ctx context.Context, tenantID uint64, ownerID, dateField string, start, end time.Time,
	tagIDs []string, tagMode string,
) (int, error) {
	withTag, err := s.repo.CountSummarySourceItems(
		ctx, tenantID, ownerID, dateField, start, end, tagIDs, tagMode, true)
	if err != nil {
		return 0, err
	}
	withoutTag, err := s.repo.CountSummarySourceItems(
		ctx, tenantID, ownerID, dateField, start, end, tagIDs, tagMode, false)
	if err != nil {
		return 0, err
	}
	diff := withTag - withoutTag
	if diff < 0 {
		return 0, nil
	}
	return int(diff), nil
}

// resolveRange 把前端本地自然日换算成 UTC 半开区间 [start, end)。
func resolveRange(from, to, timezone string) (time.Time, time.Time, string, string, error) {
	loc, err := time.LoadLocation(normalizedTimezone(timezone))
	if err != nil {
		return time.Time{}, time.Time{}, "", "", apperrors.NewBadRequestError("invalid timezone")
	}
	fromDate, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(from), loc)
	if err != nil {
		return time.Time{}, time.Time{}, "", "", apperrors.NewBadRequestError("invalid from date")
	}
	toDate, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(to), loc)
	if err != nil {
		return time.Time{}, time.Time{}, "", "", apperrors.NewBadRequestError("invalid to date")
	}
	if toDate.Before(fromDate) {
		return time.Time{}, time.Time{}, "", "", apperrors.NewBadRequestError("to date must not be before from date")
	}
	end := toDate.AddDate(0, 0, 1)
	return fromDate.UTC(), end.UTC(),
		fromDate.Format("2006-01-02"), toDate.Format("2006-01-02"), nil
}

func normalizedTimezone(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "Asia/Shanghai"
	}
	return value
}

// nonNilStrings 保证 JSON 输出 [] 而不是 null，避免前端遍历时报错。
func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func uniqueStrings(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

func encodeTagIDs(values []string) string {
	plan := &types.WorkbenchSummaryPlan{}
	plan.SetTagIDs(uniqueStrings(values))
	return plan.TagIDsJSON
}

func truncateRunes(text string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
}

func mapPlanValidation(err error) error {
	return apperrors.NewValidationError("invalid summary plan").WithDetails(err.Error())
}
