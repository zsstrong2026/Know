package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
)

func contextMsgFixture(id, content string) *types.MeetingMessage {
	return &types.MeetingMessage{ID: id, MeetingRoomID: "room-inc", SenderKind: types.MeetingSenderUser, Content: content}
}

// TestSliceUnseenMessages 覆盖水位的四种边界：首次、命中、已读满、水位失效。
func TestSliceUnseenMessages(t *testing.T) {
	all := []*types.MeetingMessage{contextMsgFixture("m1", "一"), contextMsgFixture("m2", "二"), contextMsgFixture("m3", "三")}

	// 首次阅读（无水位）：返回全量，水位推进到最后一条
	got, watermark, trimmed := sliceUnseenMessages(all, "")
	assert.Equal(t, all, got)
	assert.Equal(t, "m3", watermark)
	assert.False(t, trimmed)

	// 命中中间水位：只返回其后的消息
	got, watermark, trimmed = sliceUnseenMessages(all, "m1")
	assert.Equal(t, []*types.MeetingMessage{all[1], all[2]}, got)
	assert.Equal(t, "m3", watermark)
	assert.True(t, trimmed)

	// 水位即最后一条：无新增，水位不变
	got, watermark, trimmed = sliceUnseenMessages(all, "m3")
	assert.Empty(t, got)
	assert.Equal(t, "m3", watermark)
	assert.True(t, trimmed)

	// 水位已不在窗口内（被截断）：降级为全量阅读，避免漏读
	got, watermark, trimmed = sliceUnseenMessages(all, "m0")
	assert.Equal(t, all, got)
	assert.Equal(t, "m3", watermark)
	assert.False(t, trimmed)

	// 空窗口：保持原水位
	got, watermark, trimmed = sliceUnseenMessages(nil, "m2")
	assert.Empty(t, got)
	assert.Equal(t, "m2", watermark)
	assert.False(t, trimmed)
}

// TestReadWatermarksIsolatedByAgentAndAgenda 水位按 (房间, 智能体, 议题) 隔离：
// 不同智能体互不影响；议题切换后自然回到全量阅读。
func TestReadWatermarksIsolatedByAgentAndAgenda(t *testing.T) {
	var marks meetingReadWatermarks
	marks.set(seenWatermarkKey{"r1", "a1", ""}, "m5")

	assert.Equal(t, "m5", marks.get(seenWatermarkKey{"r1", "a1", ""}))
	assert.Equal(t, "", marks.get(seenWatermarkKey{"r1", "a2", ""}), "其他智能体不应共享水位")
	assert.Equal(t, "", marks.get(seenWatermarkKey{"r1", "a1", "item-2"}), "切换议题后应重新全量阅读")

	// 空 ID 不推进水位（无法定位水位时宁可多读）
	marks.set(seenWatermarkKey{"r1", "a1", ""}, "")
	assert.Equal(t, "m5", marks.get(seenWatermarkKey{"r1", "a1", ""}))
}

// newIncrementalContextFixture 组装非议程引擎：预置 3 条历史消息。
func newIncrementalContextFixture(t *testing.T) (*meetingEngine, *fakeMeetingMessageRepo) {
	t.Helper()
	repo := &fakeMeetingMessageRepo{preset: []*types.MeetingMessage{
		contextMsgFixture("m1", "背景信息甲"),
		contextMsgFixture("m2", "背景信息乙"),
		contextMsgFixture("m3", "已读结论丙"),
	}}
	e := &meetingEngine{
		messageRepo: repo, broadcaster: NewMeetingBroadcaster(), contextMax: 50,
	}
	return e, repo
}

func incrementalRoom() *types.MeetingRoom {
	return &types.MeetingRoom{ID: "room-inc", TenantID: 1, Title: "方案评审", Status: types.MeetingStatusActive}
}

// TestPrepareAgentTurnIncrementalContext 同一智能体第二轮只拿到增量；其他智能体仍读全量。
func TestPrepareAgentTurnIncrementalContext(t *testing.T) {
	e, repo := newIncrementalContextFixture(t)
	room := incrementalRoom()
	agent := agentFixture("a1", "甲")

	// 第一轮：无水位，读到全部历史，水位停在 m3
	plan := e.prepareAgentTurn(context.Background(), room, triggerFixture("议题"), agent, nil, "", nil)
	assert.Contains(t, plan.query, "背景信息甲")
	assert.Equal(t, "m3", plan.seenWatermark)
	e.readMarks.set(seenWatermarkKey{room.ID, agent.ID, ""}, plan.seenWatermark)

	// 新增一条消息后再次准备：只含新消息，并带"更早内容已读"提示
	repo.preset = append(repo.preset, contextMsgFixture("m4", "新进展丁"))
	plan = e.prepareAgentTurn(context.Background(), room, triggerFixture("议题"), agent, nil, "", nil)
	assert.NotContains(t, plan.query, "背景信息甲", "已读内容不应重复注入")
	assert.Contains(t, plan.query, "新进展丁")
	assert.Contains(t, plan.query, meetingUnseenHint)
	assert.Equal(t, "m4", plan.seenWatermark)

	// 另一个智能体没有水位：仍完整阅读全部历史
	other := e.prepareAgentTurn(context.Background(), room, triggerFixture("议题"), agentFixture("a2", "乙"), nil, "", nil)
	assert.Contains(t, other.query, "背景信息甲")
}

// TestPrepareAgentTurnKeepsReplyTo 即使待回应的发言早于已读水位，也必须出现在 query 中（不因裁剪丢失）。
func TestPrepareAgentTurnKeepsReplyTo(t *testing.T) {
	e, _ := newIncrementalContextFixture(t)
	room := incrementalRoom()
	agent := agentFixture("a1", "甲")
	e.readMarks.set(seenWatermarkKey{room.ID, agent.ID, ""}, "m3")

	replyTo := &types.MeetingMessage{ID: "m2", SenderKind: types.MeetingSenderUser, Content: "待确认的结论乙"}
	plan := e.prepareAgentTurn(context.Background(), room, replyTo, agent, nil, "", nil)
	assert.Contains(t, plan.query, "待确认的结论乙", "待回应发言必须始终注入")
}

// TestExecuteAgentTurnCommitsWatermark 发言成功后才提交水位；失败不提交，避免下轮丢上下文。
func TestExecuteAgentTurnCommitsWatermark(t *testing.T) {
	e, _ := newIncrementalContextFixture(t)
	room := incrementalRoom()
	agent := agentFixture("a1", "甲")
	plan := e.prepareAgentTurn(context.Background(), room, triggerFixture("议题"), agent, nil, "", nil)

	// 失败：水位不推进
	e.sessionService = &fakeMeetingSession{agentQA: func(_ context.Context, _ *types.QARequest, _ *event.EventBus) error {
		return assert.AnError
	}}
	_, err := e.executeAgentTurn(context.Background(), room, plan)
	require.Error(t, err)
	assert.Equal(t, "", e.readMarks.get(seenWatermarkKey{room.ID, agent.ID, ""}))

	// 成功：水位提交为计划中记录的 m3
	e.sessionService = &fakeMeetingSession{agentQA: func(_ context.Context, _ *types.QARequest, bus *event.EventBus) error {
		return bus.Emit(context.Background(), event.Event{
			Type: event.EventAgentFinalAnswer,
			Data: event.AgentFinalAnswerData{Content: "我的观点"},
		})
	}}
	_, err = e.executeAgentTurn(context.Background(), room, plan)
	require.NoError(t, err)
	assert.Equal(t, "m3", e.readMarks.get(seenWatermarkKey{room.ID, agent.ID, ""}))
}
