package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
)

type fakeMeetingProfileReader struct {
	facts    []MeetingProfileFact
	err      error
	tenantID uint64
	ownerID  string
}

func (f *fakeMeetingProfileReader) ReadProfileFacts(_ context.Context, tenantID uint64, ownerID string) ([]MeetingProfileFact, error) {
	f.tenantID, f.ownerID = tenantID, ownerID
	if f.err != nil {
		return nil, f.err
	}
	return f.facts, nil
}

func meetingCallerCtx() context.Context {
	return types.WithCaller(context.Background(), types.Caller{TenantID: 1, UserID: "u1"})
}

// TestRenderMeetingProfileBlock 画像块：按人/事/物展示，已确认优先，带待确认标记与预算截断。
func TestRenderMeetingProfileBlock(t *testing.T) {
	facts := []MeetingProfileFact{
		{Domain: types.ProfileDomainPerson, Name: "沟通偏好", Value: `"先说结论"`},
		{Domain: types.ProfileDomainPerson, Name: "专业领域", Value: `["后端","架构"]`, Unconfirmed: true},
		{Domain: types.ProfileDomainWork, Name: "当前主线", Value: `["发布","复盘"]`},
		{Domain: types.ProfileDomainResource, Name: "在用工具", Value: `{"笔记":"Obsidian"}`},
	}
	block := renderMeetingProfileBlock(facts)
	require.NotEmpty(t, block)
	assert.Contains(t, block, "【用户画像】")
	assert.Contains(t, block, "【人】\n- 沟通偏好：先说结论")
	assert.Contains(t, block, "- 专业领域：后端、架构（待确认）")
	assert.Contains(t, block, "【事】\n- 当前主线：发布、复盘")
	assert.Contains(t, block, "【物】\n- 在用工具：笔记=Obsidian")
	// 已确认条目应排在待确认条目前
	assert.Less(t, strings.Index(block, "沟通偏好"), strings.Index(block, "专业领域"))
	// 无可用条目时返回空串
	assert.Empty(t, renderMeetingProfileBlock(nil))
	assert.Empty(t, renderMeetingProfileBlock([]MeetingProfileFact{{Domain: types.ProfileDomainPerson, Name: "x", Value: `"  "`}}))
}

// TestRenderMeetingProfileBlockBudget 超出预算时按总条数与单条长度截断。
func TestRenderMeetingProfileBlockBudget(t *testing.T) {
	longValue := `"` + strings.Repeat("长", meetingProfileValueMaxRunes+10) + `"`
	facts := make([]MeetingProfileFact, 0, meetingProfileFactMax+5)
	for i := 0; i < meetingProfileFactMax+5; i++ {
		facts = append(facts, MeetingProfileFact{
			Domain: types.ProfileDomainPerson, Name: "特征", Value: longValue,
		})
	}
	block := renderMeetingProfileBlock(facts)
	assert.Equal(t, meetingProfileFactMax, strings.Count(block, "\n- "))
	assert.Contains(t, block, strings.Repeat("长", meetingProfileValueMaxRunes)+"…")
}

// TestMeetingProfileContext 身份与降级：未登录/合成用户/读取失败均静默不注入。
func TestMeetingProfileContext(t *testing.T) {
	reader := &fakeMeetingProfileReader{facts: []MeetingProfileFact{
		{Domain: types.ProfileDomainPerson, Name: "角色", Value: `"产品负责人"`},
	}}
	e := &meetingEngine{profileReader: reader}

	got := e.meetingProfileContext(meetingCallerCtx())
	assert.Contains(t, got, "【用户画像】")
	assert.Contains(t, got, "角色：产品负责人")
	assert.Equal(t, uint64(1), reader.tenantID)
	assert.Equal(t, "u1", reader.ownerID)

	// 未登录
	assert.Empty(t, e.meetingProfileContext(context.Background()))
	// 合成用户（API Key / 自动化）
	synthetic := types.WithCaller(context.Background(), types.Caller{TenantID: 1, UserID: "system-1"})
	assert.Empty(t, e.meetingProfileContext(synthetic))
	// 读取失败降级为空，不阻断会议
	e.profileReader = &fakeMeetingProfileReader{err: errors.New("db down")}
	assert.Empty(t, e.meetingProfileContext(meetingCallerCtx()))
	// 未装配读取器
	(&meetingEngine{}).meetingProfileContext(meetingCallerCtx())
}

// TestBuildTurnQueryInjectsProfile 会议发言 query 注入用户画像（实时路径）。
func TestBuildTurnQueryInjectsProfile(t *testing.T) {
	e := &meetingEngine{
		messageRepo: &fakeMeetingMessageRepo{preset: messagesFixture()},
		profileReader: &fakeMeetingProfileReader{facts: []MeetingProfileFact{
			{Domain: types.ProfileDomainPerson, Name: "角色", Value: `"产品负责人"`},
		}},
	}
	room := roomFixture()
	built := e.buildTurnQuery(meetingCallerCtx(), room, triggerFixture("讨论下发布方案"), "a1", nil, nil, "张三", nil)
	assert.Contains(t, built.query, "【用户画像】")
	assert.Contains(t, built.query, "角色：产品负责人")
	// 画像片段位于会议主题之前，作为前置背景注入
	assert.Less(t, strings.Index(built.query, "【用户画像】"), strings.Index(built.query, "【会议主题】"))
}
