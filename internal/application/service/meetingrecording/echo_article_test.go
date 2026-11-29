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

// echoQAStub 只回一段最终答案，并记录收到的会话租户。
type echoQAStub struct {
	ctxTenant uint64
	session   *types.Session
	fail      error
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

	require.Equal(t, types.EchoArticleStatusReady, echoRepo.article.Status)
	require.Contains(t, echoRepo.article.Markdown, "正文")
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
