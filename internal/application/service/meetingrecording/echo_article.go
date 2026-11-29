// 回音壁：把一场回声的转写交给平台智能体（可带技能）整理成文章。
//
// 与「纪要」的区别：纪要是结构化的信息抽取，回音壁是成文写作——风格由所选
// 智能体的 system prompt 决定，技能用来在需要时补充格式/排版能力。
package meetingrecording

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
)

// echoAgentProvider 只暴露回音壁需要的那一个读方法，避免把整个智能体服务拖进来。
type echoAgentProvider interface {
	GetAgentByID(ctx context.Context, id string) (*types.CustomAgent, error)
}

// echoSessionRunner 是回音壁需要的会话能力：建一条真实的后台会话，并在其上执行 AgentQA。
//
// 不能用 /workbench/ai/*：那条链刻意不读技能与沙箱，回音壁的核心诉求正好是技能。
// 会话必须是库里真实存在的一行——AgentQA 解析沙箱时会按 session id 回读会话
// （sandboxalloc.Place），临时拼一个 uuid 会直接失败在「session not found」。
type echoSessionRunner interface {
	CreateSession(ctx context.Context, session *types.Session) (*types.Session, error)
	GetSessionByID(ctx context.Context, tenantID uint64, id string) (*types.Session, error)
	AgentQA(ctx context.Context, req *types.QARequest, bus *event.EventBus) error
}

// echoSessionTitle 是回音壁后台会话的标题（会话本身被标记隐藏，用户看不到）。
const echoSessionTitle = "回声成文"

// EchoArticleRequest 是生成请求。
type EchoArticleRequest struct {
	AgentID string
	// SkillNames 只在 SkillsSet 为 true 时生效：空切片表示本次显式不用技能。
	SkillNames []string
	SkillsSet  bool
}

// GenerateEchoArticle 发起一次回音壁生成（后台任务）。
func (s *Service) GenerateEchoArticle(
	ctx context.Context, recordingID string, req EchoArticleRequest,
) (*types.MeetingEchoArticle, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	if s.echoRepo == nil || s.echoAgents == nil || s.echoQA == nil {
		return nil, apperrors.NewServiceUnavailableError("echo wall is not configured")
	}
	rec, err := s.repo.GetRecording(ctx, tenantID, ownerID, strings.TrimSpace(recordingID))
	if err != nil {
		return nil, translateErr(err, "meeting recording not found")
	}
	if rec.Status != types.MeetingStatusReady && rec.Status != types.MeetingStatusPartial {
		return nil, apperrors.NewValidationError("recording is not transcribed yet").
			WithDetails(map[string]any{"status": rec.Status})
	}
	if len(rec.Segments) == 0 {
		return nil, apperrors.NewValidationError("recording has no transcript")
	}
	agentID := strings.TrimSpace(req.AgentID)
	if agentID == "" {
		return nil, apperrors.NewValidationError("agent_id is required")
	}
	agent, err := s.echoAgents.GetAgentByID(ctx, agentID)
	if err != nil || agent == nil {
		return nil, notFound("agent not found")
	}
	existing, err := s.echoRepo.GetByRecording(ctx, rec.ID)
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperrors.NewInternalServerError("failed to read echo article").
			WithDetails(err.Error())
	}
	if existing != nil &&
		(existing.Status == types.EchoArticleStatusQueued ||
			existing.Status == types.EchoArticleStatusRunning) {
		return nil, apperrors.NewConflictError("echo article is already generating").
			WithDetails(map[string]any{"status": existing.Status})
	}
	skills, err := encodeEchoSkills(req)
	if err != nil {
		return nil, apperrors.NewValidationError("invalid skill_names").WithDetails(err.Error())
	}
	now := time.Now().UTC()
	article := &types.MeetingEchoArticle{
		ID:          uuid.NewString(),
		RecordingID: rec.ID,
		TenantID:    tenantID,
		OwnerID:     ownerID,
		Status:      types.EchoArticleStatusQueued,
		AgentID:     agent.ID,
		AgentName:   agent.Name,
		SkillNames:  skills,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	// 覆盖写保留原 id 与创建时间，前端手里的 id 不会因为重新生成而失效。
	if existing != nil {
		article.ID = existing.ID
		article.CreatedAt = existing.CreatedAt
		// 后台会话同样复用：每次重试都新建会话会在库里留下无主的隐藏行。
		article.SessionID = existing.SessionID
	}
	if err := s.echoRepo.Upsert(ctx, article); err != nil {
		return nil, apperrors.NewInternalServerError("failed to save echo article").
			WithDetails(err.Error())
	}
	if err := s.enqueueEchoArticle(article); err != nil {
		// 入队失败必须落到 failed，否则前端会一直轮询 queued。
		s.failEchoArticle(ctx, article.ID, fmt.Errorf("enqueue: %w", err))
		return nil, apperrors.NewInternalServerError("failed to enqueue echo generation").
			WithDetails(err.Error())
	}
	return article, nil
}

// GetEchoArticle 返回当前文章；没有生成过时返回 (nil, nil)。
func (s *Service) GetEchoArticle(
	ctx context.Context, recordingID string,
) (*types.MeetingEchoArticle, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	if s.echoRepo == nil {
		return nil, nil
	}
	rec, err := s.repo.GetRecording(ctx, tenantID, ownerID, strings.TrimSpace(recordingID))
	if err != nil {
		return nil, translateErr(err, "meeting recording not found")
	}
	article, err := s.echoRepo.GetByRecording(ctx, rec.ID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, apperrors.NewInternalServerError("failed to read echo article").
			WithDetails(err.Error())
	}
	return article, nil
}

// MarkEchoArticleSaved 记录「已保存为墨匣文档」的回指信息。
func (s *Service) MarkEchoArticleSaved(
	ctx context.Context, recordingID, itemID, title string,
) (*types.MeetingEchoArticle, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	if s.echoRepo == nil {
		return nil, apperrors.NewServiceUnavailableError("echo wall is not configured")
	}
	if strings.TrimSpace(itemID) == "" {
		return nil, apperrors.NewValidationError("item_id is required")
	}
	rec, err := s.repo.GetRecording(ctx, tenantID, ownerID, strings.TrimSpace(recordingID))
	if err != nil {
		return nil, translateErr(err, "meeting recording not found")
	}
	article, err := s.echoRepo.GetByRecording(ctx, rec.ID)
	if err != nil {
		return nil, translateErr(err, "echo article not found")
	}
	if article.Status != types.EchoArticleStatusReady {
		return nil, apperrors.NewConflictError("echo article is not ready").
			WithDetails(map[string]any{"status": article.Status})
	}
	if err := s.echoRepo.MarkSaved(ctx, rec.ID, strings.TrimSpace(itemID), strings.TrimSpace(title)); err != nil {
		return nil, apperrors.NewInternalServerError("failed to mark echo article saved").
			WithDetails(err.Error())
	}
	article.SavedItemID = strings.TrimSpace(itemID)
	article.SavedTitle = strings.TrimSpace(title)
	return article, nil
}

// ProcessEchoArticle 是 asynq 任务的执行入口。
func (s *Service) ProcessEchoArticle(ctx context.Context, task *asynq.Task) error {
	var payload types.MeetingEchoArticlePayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		return fmt.Errorf("unmarshal echo article payload: %w", err)
	}
	// 任务从裸 ctx 启动：tenant/owner 与请求里的身份都已经不在。
	//
	// 必须与转写任务共用 withRecordingOwner：只写 caller 是不够的——智能体、
	// 模型、技能与知识库的查询全都读 TenantIDContextKey，缺了它第一步取智能体
	// 就是「invalid tenant ID」。这里不新增第 N 种补身份的写法。
	ctx = withRecordingOwner(ctx, payload.TenantID, payload.OwnerID)
	// 下游工具（沙箱脚本、页面与安全表单）读的是 UserID 而不是 Caller。
	ctx = context.WithValue(ctx, types.UserIDContextKey, payload.OwnerID)
	article, err := s.echoRepo.GetByRecording(ctx, payload.Recording)
	if err != nil {
		// 记录被删或任务重复投递：没有可做的事，返回 nil 让 asynq 丢弃。
		return nil
	}
	if article.Status != types.EchoArticleStatusQueued {
		return nil
	}
	ok, err := s.echoRepo.UpdateStatusIf(ctx, article.ID,
		[]string{types.EchoArticleStatusQueued},
		map[string]any{"status": types.EchoArticleStatusRunning})
	if err != nil || !ok {
		return nil
	}
	rec, err := s.repo.GetRecording(ctx, payload.TenantID, payload.OwnerID, payload.Recording)
	if err != nil {
		s.failEchoArticle(ctx, article.ID, fmt.Errorf("load recording: %w", err))
		return nil
	}
	markdown, err := s.runEchoAgent(ctx, rec, article)
	if err != nil {
		s.failEchoArticle(ctx, article.ID, err)
		return nil
	}
	if _, err := s.echoRepo.UpdateStatusIf(ctx, article.ID,
		[]string{types.EchoArticleStatusRunning},
		map[string]any{
			"status":        types.EchoArticleStatusReady,
			"markdown":      markdown,
			"error_message": "",
		}); err != nil {
		logger.Errorf(ctx, "meeting: mark echo article %s ready failed: %v", article.ID, err)
	}
	return nil
}

// runEchoAgent 组装提示词并执行一次 AgentQA，返回 Markdown 正文。
func (s *Service) runEchoAgent(
	ctx context.Context, rec *types.MeetingRecording, article *types.MeetingEchoArticle,
) (string, error) {
	agent, err := s.echoAgents.GetAgentByID(ctx, article.AgentID)
	if err != nil || agent == nil {
		return "", fmt.Errorf("agent %s not available: %w", article.AgentID, err)
	}
	// 技能选择靠「本次运行的智能体副本」落地，而不是 QARequest.SkillNames：
	// 后者只用于 @skill 的 must_use 提示，空切片不会禁用任何技能。
	// 副本设为 selected + 空列表即等于「只用提示词、不用技能」。
	agentForRun := agent
	if article.SkillNames != nil {
		copied := *agent
		copied.Config = agent.Config
		names := decodeEchoSkills(article.SkillNames)
		copied.Config.SkillsSelectionMode = "selected"
		copied.Config.SelectedSkills = names
		agentForRun = &copied
	}
	bus := event.NewEventBus()
	var answer strings.Builder
	var runErr error
	bus.On(event.EventAgentFinalAnswer, func(_ context.Context, evt event.Event) error {
		if data, ok := evt.Data.(event.AgentFinalAnswerData); ok {
			answer.WriteString(data.Content)
		}
		return nil
	})
	bus.On(event.EventError, func(_ context.Context, evt event.Event) error {
		if data, ok := evt.Data.(event.ErrorData); ok {
			runErr = fmt.Errorf("stage=%s err=%v", data.Stage, data.Error)
		}
		return nil
	})
	session, err := s.ensureEchoSession(ctx, rec, article)
	if err != nil {
		return "", err
	}
	req := &types.QARequest{
		Session:            session,
		Query:              buildEchoPrompt(rec),
		AssistantMessageID: uuid.NewString(),
		CustomAgent:        agentForRun,
	}
	if err := s.echoQA.AgentQA(ctx, req, bus); err != nil {
		return "", err
	}
	if runErr != nil {
		return "", runErr
	}
	text := strings.TrimSpace(answer.String())
	if text == "" {
		return "", errors.New("echo agent produced no answer")
	}
	return stripMarkdownFence(text), nil
}

// ensureEchoSession 返回回音壁后台会话：已有则复用，没有就建一条并记到文章上。
//
// 会话必须是库里的真实行：AgentQA 解析沙箱要按 session id 回读会话
// （sandboxalloc.Place → GetByID），临时造的 uuid 会以「session not found」失败。
// 描述带隐藏标记，聊天侧栏与产物库都不会展示它。
//
// 复用的会话要回读一次而不是直接拼一个对象：文章里的 id 可能指向一条已被
// 删除/回收的会话（用户清空会话、账号回收），那条 id 交给 AgentQA 依旧会
// 以「session not found」失败，只能在确认存在后复用。
func (s *Service) ensureEchoSession(
	ctx context.Context, rec *types.MeetingRecording, article *types.MeetingEchoArticle,
) (*types.Session, error) {
	if id := strings.TrimSpace(article.SessionID); id != "" {
		sess, err := s.echoQA.GetSessionByID(ctx, rec.TenantID, id)
		if err == nil && sess != nil {
			return sess, nil
		}
		// 会话被删掉了（用户清理会话、账号回收等）：退回新建，而不是让这次生成失败。
		logger.Warnf(ctx, "meeting: echo session %s of article %s is gone, recreate: %v",
			id, article.ID, err)
		article.SessionID = ""
	}
	created, err := s.echoQA.CreateSession(ctx, &types.Session{
		TenantID:    rec.TenantID,
		UserID:      rec.OwnerID,
		Title:       echoSessionTitle,
		Description: types.MeetingEchoSessionMarker + rec.ID,
	})
	if err != nil {
		return nil, fmt.Errorf("create echo session: %w", err)
	}
	if created == nil || created.ID == "" {
		return nil, errors.New("create echo session: session service returned no session")
	}
	article.SessionID = created.ID
	// 回写失败不阻断本次生成：下次重新生成最多再建一条后台会话。
	if err := s.echoRepo.SetSessionID(ctx, article.ID, created.ID); err != nil {
		logger.Warnf(ctx, "meeting: record echo session %s on article %s failed: %v",
			created.ID, article.ID, err)
	}
	return created, nil
}

// buildEchoPrompt 生成任务说明 + 不带时间戳的转写全文。
//
// 不带时间戳是刻意的：文章是给人读的，句句挂时间锚点会毁掉文体；要核对原文
// 可以回纪要/时间轴。
func buildEchoPrompt(rec *types.MeetingRecording) string {
	// Segments / SpeakerMap 在库里都是 JSON 列，这里按需解析；解析失败按空处理，
	// 上层已校验过 segments 非空，走到这里通常是老数据格式异常。
	var segments []types.MeetingSegment
	_ = json.Unmarshal(rec.Segments, &segments)
	mapping := map[string]string{}
	_ = json.Unmarshal(rec.SpeakerMap, &mapping)
	var transcript strings.Builder
	for _, seg := range segments {
		text := strings.TrimSpace(seg.Text)
		if text == "" {
			continue
		}
		speaker := echoSpeakerName(seg.Speaker, mapping)
		transcript.WriteString(speaker)
		transcript.WriteString("：")
		transcript.WriteString(text)
		transcript.WriteString("\n")
	}
	return fmt.Sprintf(`下面是一场录音的完整转写，按说话人分行。请把它整理成一篇连贯、可读的文章。

要求：
- 只依据转写内容，不要编造事实或补充转写里没有的信息
- 按主题组织段落，去掉口语赘词与重复表达
- 直接输出 Markdown 正文，不要输出解释、前言或结尾寒暄
- 不要保留时间戳

转写：
%s`, transcript.String())
}

// echoSpeakerName 与时间轴同口径：映射优先，其次原始标签，最后占位名。
func echoSpeakerName(raw string, mapping map[string]string) string {
	if mapped := strings.TrimSpace(mapping[raw]); mapped != "" {
		return mapped
	}
	if label := strings.TrimSpace(raw); label != "" {
		return label
	}
	return "说话人"
}

// encodeEchoSkills 把请求里的技能选择编码成存储形态。
// 返回 nil 表示跟随智能体（存 SQL NULL），返回 [] 表示本次显式禁用技能。
func encodeEchoSkills(req EchoArticleRequest) (types.JSON, error) {
	if !req.SkillsSet {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(req.SkillNames))
	cleaned := make([]string, 0, len(req.SkillNames))
	for _, name := range req.SkillNames {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		cleaned = append(cleaned, name)
	}
	body, err := json.Marshal(cleaned)
	if err != nil {
		return nil, err
	}
	return types.JSON(body), nil
}

// decodeEchoSkills 还原技能列表：nil 表示跟随智能体，空切片表示禁用全部。
func decodeEchoSkills(raw types.JSON) []string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var names []string
	if err := json.Unmarshal(raw, &names); err != nil {
		return nil
	}
	if names == nil {
		// 存的是 []，Unmarshal 会得到空切片；显式归一成非 nil 空切片。
		return []string{}
	}
	return names
}

// stripMarkdownFence 去掉模型偶尔包在外面的 ```markdown 围栏。
func stripMarkdownFence(text string) string {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "```") {
		return trimmed
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) < 2 || !strings.HasPrefix(strings.TrimSpace(lines[0]), "```") {
		return trimmed
	}
	if strings.TrimSpace(lines[len(lines)-1]) != "```" {
		return trimmed
	}
	return strings.TrimSpace(strings.Join(lines[1:len(lines)-1], "\n"))
}

// enqueueEchoArticle 入队回音壁生成任务。
func (s *Service) enqueueEchoArticle(article *types.MeetingEchoArticle) error {
	if s.queue == nil {
		return errors.New("task queue is not configured")
	}
	payload := types.MeetingEchoArticlePayload{
		TenantID:  article.TenantID,
		OwnerID:   article.OwnerID,
		Recording: article.RecordingID,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal echo article payload: %w", err)
	}
	// 带技能的生成可能要几分钟：超时给 10 分钟，队列层不重试（重试是用户动作）。
	_, err = s.queue.Enqueue(asynqTask(types.TypeMeetingEchoArticle, body),
		meetingTaskOptions(10*time.Minute)...)
	return err
}

// failEchoArticle 把文章置为失败并记录原因。
func (s *Service) failEchoArticle(ctx context.Context, articleID string, cause error) {
	message := cause.Error()
	if _, err := s.echoRepo.UpdateStatusIf(ctx, articleID,
		[]string{types.EchoArticleStatusQueued, types.EchoArticleStatusRunning},
		map[string]any{
			"status":        types.EchoArticleStatusFailed,
			"error_message": message,
		}); err != nil {
		logger.Errorf(ctx, "meeting: mark echo article %s failed: %v", articleID, err)
	}
}
