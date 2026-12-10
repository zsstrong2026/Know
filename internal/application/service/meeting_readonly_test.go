package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
)

// TestRunAgentOnceReadOnly 会议发言必须走只读链路：请求带只读标记，且系统提示词追加只读协议。
func TestRunAgentOnceReadOnly(t *testing.T) {
	var captured *types.QARequest
	sess := &fakeMeetingSession{agentQA: func(_ context.Context, req *types.QARequest, bus *event.EventBus) error {
		captured = req
		return bus.Emit(context.Background(), event.Event{
			Type: event.EventAgentFinalAnswer,
			Data: event.AgentFinalAnswerData{Content: "我的观点"},
		})
	}}
	e := &meetingEngine{sessionService: sess}
	room := &types.MeetingRoom{ID: "room-ro", TenantID: 1, Title: "方案评审", WebSearchEnabled: true}

	answer, err := e.runAgentOnce(context.Background(), room, agentFixture("a1", "甲"), "议题", nil)
	require.NoError(t, err)
	assert.Equal(t, "我的观点", answer)

	require.NotNil(t, captured)
	assert.True(t, captured.SharedAgentReadOnly, "会议发言必须启用只读链路（剔除写入类工具、不授予可写范围）")
	assert.Contains(t, captured.RunNote, meetingReadOnlyRunNote, "系统提示词必须包含只读参会协议")
	assert.Contains(t, captured.RunNote, meetingFocusSystemPrompt, "只读协议不应替换会议发言协议")
}

// TestCloneAgentForMeetingReadOnlyScope 会议克隆体仍保持既有约束：关闭多轮、清除沙箱、联网跟随会议总闸。
func TestCloneAgentForMeetingReadOnlyScope(t *testing.T) {
	e := &meetingEngine{}
	agent := &types.CustomAgent{ID: "a1", Name: "甲"}
	agent.Config.MultiTurnEnabled = true
	agent.Config.SandboxConfigID = "sandbox-1"
	agent.Config.WebSearchEnabled = false

	room := &types.MeetingRoom{ID: "room-ro", WebSearchEnabled: true}
	clone := e.cloneAgentForMeeting(agent, room)

	assert.False(t, clone.Config.MultiTurnEnabled)
	assert.Empty(t, clone.Config.SandboxConfigID, "会议无持久会话，不应启用沙箱")
	assert.True(t, clone.Config.WebSearchEnabled, "联网开关跟随会议级总闸")
	assert.True(t, agent.Config.MultiTurnEnabled, "原智能体配置不应被修改")
}
