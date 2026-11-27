package meetingrecording

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
)

func TestParseSummaryJSONPlain(t *testing.T) {
	raw := `{"title":"周会","durationMinutes":47,"attendees":["张三"],
		"keyPoints":[{"text":"定移动端","atMs":521000}],
		"decisions":[],"openQuestions":[],"blockers":[],
		"actionItems":[{"description":"出方案","owner":"张三","due":"2026-12-05",
			"evidence":"张三：我出方案","atMs":2490000}]}`

	s, err := ParseSummaryJSON(raw)
	require.NoError(t, err)
	require.Equal(t, "周会", s.Title)
	require.Len(t, s.KeyPoints, 1)
	require.EqualValues(t, 521000, s.KeyPoints[0].AtMs)
	require.Equal(t, "张三", s.ActionItems[0].Owner)
}

func TestParseSummaryJSONStripsCodeFence(t *testing.T) {
	raw := "```json\n{\"title\":\"x\",\"keyPoints\":[],\"decisions\":[]," +
		"\"openQuestions\":[],\"blockers\":[],\"actionItems\":[]}\n```"
	s, err := ParseSummaryJSON(raw)
	require.NoError(t, err)
	require.Equal(t, "x", s.Title)
}

func TestParseSummaryJSONTrimsLeadingProse(t *testing.T) {
	raw := "好的，这是结果：\n{\"title\":\"x\",\"keyPoints\":[],\"decisions\":[]," +
		"\"openQuestions\":[],\"blockers\":[],\"actionItems\":[]}\n以上。"
	s, err := ParseSummaryJSON(raw)
	require.NoError(t, err)
	require.Equal(t, "x", s.Title)
}

func TestParseSummaryJSONRejectsTruncated(t *testing.T) {
	_, err := ParseSummaryJSON(`{"title":"x","keyPoints":[{"text":"未闭合`)
	require.Error(t, err)
}

func TestParseSummaryJSONFillsEmptyArrays(t *testing.T) {
	s, err := ParseSummaryJSON(`{"title":"x"}`)
	require.NoError(t, err)
	require.Empty(t, s.KeyPoints)
	require.Empty(t, s.ActionItems)
	require.NotNil(t, s.KeyPoints, "nil 切片序列化成 null，前端要处理两种空态")
}

func TestParseSummaryJSONDropsUntraceableItems(t *testing.T) {
	raw := `{"title":"x","durationMinutes":30,
		"keyPoints":[
			{"text":"定移动端","atMs":521000},
			{"text":"没有时间锚点","atMs":0},
			{"text":"   ","atMs":12000}
		],
		"decisions":[{"text":"","atMs":30000}],
		"openQuestions":[{"text":"待定","atMs":-1}],
		"blockers":[],
		"actionItems":[
			{"description":"出方案","owner":"张三","evidence":"张三：我出方案","atMs":2490000},
			{"description":"没有时间锚点","evidence":"张三：我出方案","atMs":0},
			{"description":"没有原文摘录","evidence":"  ","atMs":600000},
			{"description":"","evidence":"李四：我补文档","atMs":1000},
			{"description":"   ","evidence":"李四：我补文档","atMs":2000},
			{"description":"补文档","owner":"李四","evidence":"李四：我补文档","atMs":3000}
		]}`

	s, err := ParseSummaryJSON(raw)
	require.NoError(t, err)

	// 3 个要点里只有第一条同时具备正时间锚点和非空文本。
	require.Len(t, s.KeyPoints, 1)
	require.Equal(t, "定移动端", s.KeyPoints[0].Text)
	require.Empty(t, s.Decisions, "空 text 的结论要丢弃")
	require.Empty(t, s.OpenQuestions, "负时间锚点不是有效时间点")
	require.Empty(t, s.Blockers)
	require.NotNil(t, s.KeyPoints)
	require.NotNil(t, s.Decisions)
	require.NotNil(t, s.ActionItems)

	// 6 条事项里只剩首尾两条：时间锚点非正、无原文摘录、描述为空的三类都要丢弃，
	// 而描述非空的最后一条必须留下（防止把 description 判空写成「一律丢弃」）。
	require.Len(t, s.ActionItems, 2)
	require.Equal(t, "出方案", s.ActionItems[0].Description)
	require.EqualValues(t, 2490000, s.ActionItems[0].AtMs)
	require.Equal(t, "补文档", s.ActionItems[1].Description)
	require.EqualValues(t, 3000, s.ActionItems[1].AtMs)
}

func TestResolveDurationMin(t *testing.T) {
	// 有实测时长时无条件采用实测值，忽略模型自报的分钟数。
	require.Equal(t, 47, resolveDurationMin(30, 47*60000))
	// 90 秒向上取整成 2 分钟，而不是 1 分钟。
	require.Equal(t, 2, resolveDurationMin(1, 90000))
	// 没有实测时长时才保留模型值。
	require.Equal(t, 30, resolveDurationMin(30, 0))
}

func TestIsTruncatedFinish(t *testing.T) {
	require.True(t, isTruncatedFinish("length"))
	require.True(t, isTruncatedFinish(" max_tokens "))
	require.True(t, isTruncatedFinish(types.FinishReasonIncomplete))
	require.False(t, isTruncatedFinish("stop"))
	require.False(t, isTruncatedFinish(""))
}
