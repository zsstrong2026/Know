package meetingrecording

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
)

// echoRepoStub 是内存版的回音壁文章仓储。
type echoRepoStub struct {
	mu      sync.Mutex
	article *types.MeetingEchoArticle
}

func (r *echoRepoStub) GetByRecording(
	_ context.Context, recordingID string,
) (*types.MeetingEchoArticle, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.article == nil || r.article.RecordingID != recordingID {
		return nil, errors.New("echo article not found")
	}
	snapshot := *r.article
	return &snapshot, nil
}

func (r *echoRepoStub) Upsert(_ context.Context, a *types.MeetingEchoArticle) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.article = a
	return nil
}

func (r *echoRepoStub) UpdateStatusIf(
	_ context.Context, articleID string, from []string, fields map[string]any,
) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.article == nil || r.article.ID != articleID {
		return false, nil
	}
	matched := false
	for _, s := range from {
		if r.article.Status == s {
			matched = true
			break
		}
	}
	if !matched {
		return false, nil
	}
	for key, value := range fields {
		switch key {
		case "status":
			r.article.Status, _ = value.(string)
		case "markdown":
			r.article.Markdown, _ = value.(string)
		case "error_message":
			r.article.ErrorMessage, _ = value.(string)
		}
	}
	return true, nil
}

func (r *echoRepoStub) MarkSaved(context.Context, string, string, string) error { return nil }

// SetSessionID 记录后台会话 id：真实实现会回写到文章行。
func (r *echoRepoStub) SetSessionID(_ context.Context, articleID, sessionID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.article != nil && r.article.ID == articleID {
		r.article.SessionID = sessionID
	}
	return nil
}

// agentSeen 记录智能体查询时上下文里的身份：这正是回归要盯住的点。
type agentSeen struct {
	tenantID  uint64
	hasTenant bool
	userID    string
	caller    types.Caller
}

type echoAgentsStub struct {
	seen *agentSeen
	// err 非空时模拟「租户不对」导致的查询失败。
	err error
}

func (a *echoAgentsStub) GetAgentByID(
	ctx context.Context, id string,
) (*types.CustomAgent, error) {
	if a.seen != nil {
		a.seen.tenantID, a.seen.hasTenant = types.TenantIDFromContext(ctx)
		a.seen.userID, _ = types.UserIDFromContext(ctx)
		a.seen.caller = types.CallerFromContext(ctx)
	}
	if a.err != nil {
		return nil, a.err
	}
	return &types.CustomAgent{ID: id, Name: "产品助理", TenantID: a.seen.tenantID}, nil
}

// echoQAStub 只回一段最终答案，并记录收到的会话与建的会话。
type echoQAStub struct {
	ctxTenant uint64
	session   *types.Session
	// created 记录 CreateSession 收到的会话（这就是「后台会话必须是真实行」的断言点）。
	created *types.Session
	// known 是 GetSessionByID 能查到的会话（模拟库里已有的行）。
	known map[string]*types.Session
	fail  error
	// createFail 非空时模拟建会话失败。
	createFail error
}

func (q *echoQAStub) CreateSession(
	_ context.Context, session *types.Session,
) (*types.Session, error) {
	if q.createFail != nil {
		return nil, q.createFail
	}
	q.created = session
	// 真实会话服务会补上 id；这里照做，才能验证调用方把服务返回的会话交给 AgentQA。
	session.ID = "echo-session-1"
	if q.known == nil {
		q.known = map[string]*types.Session{}
	}
	q.known[session.ID] = session
	return session, nil
}

// GetSessionByID 只认 known 里登记过的会话；其余按不存在处理（模拟会话被删）。
func (q *echoQAStub) GetSessionByID(
	_ context.Context, _ uint64, id string,
) (*types.Session, error) {
	if sess, ok := q.known[id]; ok {
		return sess, nil
	}
	return nil, errors.New("session not found")
}

func (q *echoQAStub) AgentQA(
	ctx context.Context, req *types.QARequest, bus *event.EventBus,
) error {
	q.ctxTenant, _ = types.TenantIDFromContext(ctx)
	q.session = req.Session
	if q.fail != nil {
		return q.fail
	}
	return bus.Emit(ctx, event.Event{
		Type: event.EventAgentFinalAnswer,
		Data: event.AgentFinalAnswerData{Content: "# 标题\n\n正文", Done: true},
	})
}

// newEchoFixture 装一个可执行回音壁任务的 Service。
func newEchoFixture(t *testing.T, status string) (
	*Service, *echoRepoStub, *memRepo, *agentSeen, *echoQAStub,
) {
	t.Helper()
	rec := &types.MeetingRecording{
		ID: "rec-1", TenantID: 7, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceMic, Status: types.MeetingStatusReady,
		Segments: types.JSON(`[{"startMs":0,"endMs":1000,"text":"定移动端","speaker":"spk0"}]`),
	}
	repo := &memRepo{row: rec}
	article := &types.MeetingEchoArticle{
		ID: "art-1", RecordingID: rec.ID, TenantID: rec.TenantID, OwnerID: rec.OwnerID,
		Status: status, AgentID: "agent-1",
	}
	echoRepo := &echoRepoStub{article: article}
	seen := &agentSeen{}
	qa := &echoQAStub{}
	svc := NewService(repo, newCountingFiles(), nil, nil, config.MeetingRecordingConfig{}).
		WithEchoArticle(echoRepo, &echoAgentsStub{seen: seen}, qa)
	return svc, echoRepo, repo, seen, qa
}

// 回归：回音壁任务必须把租户/属主补进上下文。
//
// 之前的实现只写了 Caller，TenantIDContextKey 仍是空的，第一步取智能体就
// 报「invalid tenant ID」——用户看到的是「生成失败」，而记录状态卡在 running。
func TestProcessEchoArticleCarriesTenantAndUserInContext(t *testing.T) {
	svc, echoRepo, _, seen, qa := newEchoFixture(t, types.EchoArticleStatusQueued)

	task := asynq.NewTask(types.TypeMeetingEchoArticle, []byte(
		`{"tenant_id":7,"owner_id":"user-a","recording_id":"rec-1"}`))
	require.NoError(t, svc.ProcessEchoArticle(context.Background(), task))

	require.True(t, seen.hasTenant, "上下文必须带 TenantIDContextKey")
	require.Equal(t, uint64(7), seen.tenantID)
	require.Equal(t, "user-a", seen.userID, "工具链读 UserIDContextKey，也要补上")
	require.Equal(t, uint64(7), seen.caller.TenantID)
	require.Equal(t, "user-a", seen.caller.UserID)

	require.Equal(t, uint64(7), qa.ctxTenant, "AgentQA 拿到的是同一个租户")
	require.Equal(t, uint64(7), qa.session.TenantID)

	// 回归：AgentQA 必须拿到库里真实存在的会话（沙箱分配会按 id 回读会话），
	// 而不是临时 uuid —— 否则以「session not found」失败。
	require.NotNil(t, qa.created, "必须先建后台会话")
	require.Equal(t, "echo-session-1", qa.session.ID)
	require.Equal(t, types.MeetingEchoSessionMarker+"rec-1", qa.created.Description,
		"会话描述带隐藏标记，聊天侧栏不展示")
	require.Equal(t, "user-a", qa.created.UserID)
	require.Equal(t, "echo-session-1", echoRepo.article.SessionID, "会话 id 落回文章行，下次复用")

	require.Equal(t, types.EchoArticleStatusReady, echoRepo.article.Status)
	require.Contains(t, echoRepo.article.Markdown, "正文")
}

// 已记录过会话的文章重新生成时复用同一条，不再新建（避免隐藏会话越积越多）。
func TestProcessEchoArticleReusesRecordedSession(t *testing.T) {
	svc, _, _, _, qa := newEchoFixture(t, types.EchoArticleStatusQueued)
	// 库里已有这条会话，文章上也记着它，模拟「第二次生成」。
	existing := &types.Session{
		ID: "echo-session-old", TenantID: 7, UserID: "user-a",
		Description: types.MeetingEchoSessionMarker + "rec-1",
	}
	qa.known = map[string]*types.Session{existing.ID: existing}
	require.NoError(t, svc.echoRepo.SetSessionID(context.Background(), "art-1", existing.ID))

	task := asynq.NewTask(types.TypeMeetingEchoArticle, []byte(
		`{"tenant_id":7,"owner_id":"user-a","recording_id":"rec-1"}`))
	require.NoError(t, svc.ProcessEchoArticle(context.Background(), task))

	require.Nil(t, qa.created, "已有会话时不应再建")
	require.Equal(t, "echo-session-old", qa.session.ID)
}

// 记录下来的会话已不存在（被删）时要重建，而不是带着幽灵 id 继续跑。
func TestProcessEchoArticleRecreatesMissingSession(t *testing.T) {
	svc, echoRepo, _, _, qa := newEchoFixture(t, types.EchoArticleStatusQueued)
	require.NoError(t, svc.echoRepo.SetSessionID(context.Background(), "art-1", "echo-session-gone"))

	task := asynq.NewTask(types.TypeMeetingEchoArticle, []byte(
		`{"tenant_id":7,"owner_id":"user-a","recording_id":"rec-1"}`))
	require.NoError(t, svc.ProcessEchoArticle(context.Background(), task))

	require.NotNil(t, qa.created, "会话不存在时必须重建")
	require.Equal(t, "echo-session-1", qa.session.ID)
	require.Equal(t, "echo-session-1", echoRepo.article.SessionID)
	require.Equal(t, types.EchoArticleStatusReady, echoRepo.article.Status)
}

// 建会话失败要落 failed，而不是带着空会话继续跑。
func TestProcessEchoArticleMarksFailedWhenSessionCreateFails(t *testing.T) {
	svc, echoRepo, _, _, qa := newEchoFixture(t, types.EchoArticleStatusQueued)
	qa.createFail = errors.New("database down")

	task := asynq.NewTask(types.TypeMeetingEchoArticle, []byte(
		`{"tenant_id":7,"owner_id":"user-a","recording_id":"rec-1"}`))
	require.NoError(t, svc.ProcessEchoArticle(context.Background(), task))

	require.Equal(t, types.EchoArticleStatusFailed, echoRepo.article.Status)
	require.Contains(t, echoRepo.article.ErrorMessage, "database down")
	require.Nil(t, qa.session, "没拿到会话就不该执行 AgentQA")
}

// 智能体不可用时落 failed + 错误原因，而不是停在 running。
func TestProcessEchoArticleMarksFailedWhenAgentUnavailable(t *testing.T) {
	svc, echoRepo, _, seen, _ := newEchoFixture(t, types.EchoArticleStatusQueued)
	svc.echoAgents = &echoAgentsStub{seen: seen, err: errors.New("invalid tenant ID")}

	task := asynq.NewTask(types.TypeMeetingEchoArticle, []byte(
		`{"tenant_id":7,"owner_id":"user-a","recording_id":"rec-1"}`))
	require.NoError(t, svc.ProcessEchoArticle(context.Background(), task))

	require.Equal(t, types.EchoArticleStatusFailed, echoRepo.article.Status)
	require.Contains(t, echoRepo.article.ErrorMessage, "invalid tenant ID")
}

// 已经 ready 的文章收到重复任务：不能重跑，也不能被改回失败。
func TestProcessEchoArticleIgnoresNonQueuedArticle(t *testing.T) {
	svc, echoRepo, _, seen, qa := newEchoFixture(t, types.EchoArticleStatusReady)

	task := asynq.NewTask(types.TypeMeetingEchoArticle, []byte(
		`{"tenant_id":7,"owner_id":"user-a","recording_id":"rec-1"}`))
	require.NoError(t, svc.ProcessEchoArticle(context.Background(), task))

	require.False(t, seen.hasTenant, "非 queued 不应该继续往下走到智能体")
	require.Nil(t, qa.session)
	require.Equal(t, types.EchoArticleStatusReady, echoRepo.article.Status)
}
