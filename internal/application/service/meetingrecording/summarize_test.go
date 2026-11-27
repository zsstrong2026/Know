package meetingrecording

import (
	"testing"

	"github.com/stretchr/testify/require"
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
