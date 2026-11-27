package meetingrecording

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
)

func TestPlanSlicesShortAudioIsWhole(t *testing.T) {
	require.Empty(t, PlanSlices(30*60*1000), "30 分钟整段处理")
	require.Empty(t, PlanSlices(40*60*1000), "正好 40 分钟仍整段")
}

func TestPlanSlicesLongAudioCoversWholeTimeline(t *testing.T) {
	total := int64(72 * 60 * 1000) // 1 小时 12 分
	slices := PlanSlices(total)
	require.Len(t, slices, 4)
	require.EqualValues(t, 0, slices[0].StartMs)
	for i, s := range slices {
		require.Equal(t, i, s.Index)
		require.EqualValues(t, int64(i)*SliceLengthMs, s.StartMs)
	}
	last := slices[len(slices)-1]
	require.GreaterOrEqual(t, last.StartMs+last.LengthMs, total)
}

// 总时长刚好越过阈值时，最后一片按算术只剩 1ms，ffmpeg 可能拒绝。
// PlanSlices 应该把这一毫秒并入前一片，而不是返回一个 1ms 的尾片。
func TestPlanSlicesMergesTinyTail(t *testing.T) {
	total := int64(SliceThresholdMs + 1)
	slices := PlanSlices(total)

	require.NotEmpty(t, slices, "尾片被合并后仍需有片")
	require.GreaterOrEqual(t, len(slices), 2, "40 分钟以上不该只切一片")
	for i, s := range slices {
		require.GreaterOrEqual(t, s.LengthMs, int64(SliceOverlapMs),
			"第 %d 片长度 %d 太短", i, s.LengthMs)
	}
	require.EqualValues(t, 0, slices[0].StartMs)
	last := slices[len(slices)-1]
	require.EqualValues(t, total, last.StartMs+last.LengthMs, "最后一片必须正好收在 totalMs")
	for i := 1; i < len(slices); i++ {
		require.LessOrEqual(t, slices[i].StartMs, slices[i-1].StartMs+slices[i-1].LengthMs,
			"片与片之间不留空隙")
	}
}

// 名字描述它真正验证的东西：切片边界那条重叠的同文句，是靠单调修正把它们
// 变成零长丢掉的，不是靠去重 map（那张 map 已被证明不可达并删除，见 slice.go）。
func TestMergeSegmentsCollapsesOverlappingDuplicate(t *testing.T) {
	merged := MergeSegments([][]types.MeetingSegment{
		{
			{StartMs: 0, EndMs: 2000, Text: "开头的", Speaker: "spk0"},
			{StartMs: 1199000, EndMs: 1201000, Text: "切点这句", Speaker: "spk0"},
		},
		{
			// 第二片的第一句与第一片最后一句完全重叠（重叠区两边都转写到了）
			{StartMs: 1199000, EndMs: 1201000, Text: "切点这句", Speaker: "spk0"},
			{StartMs: 1202000, EndMs: 1205000, Text: "后来的", Speaker: "spk1"},
		},
	})

	require.Len(t, merged, 3)
	require.Equal(t, "开头的", merged[0].Text)
	require.Equal(t, "切点这句", merged[1].Text, "重叠的同文句只保留一次")
	require.Equal(t, "后来的", merged[2].Text)
	require.EqualValues(t, 1199000, merged[1].StartMs, "保留先到的那一句，时间戳不动")
	for i := 1; i < len(merged); i++ {
		require.GreaterOrEqual(t, merged[i].StartMs, merged[i-1].EndMs, "时间必须单调")
	}
}

// 与上面同一现象，但两句文本不同：重叠的那句照样被零长丢弃。这条测试锁住
// 「丢弃与否只看时间重叠，不看文本」，防止有人日后想把重叠段保留下来。
func TestMergeSegmentsDropsFullyContainedSegment(t *testing.T) {
	merged := MergeSegments([][]types.MeetingSegment{{
		{StartMs: 1000, EndMs: 5000, Text: "一整句比较长的"},
		{StartMs: 2000, EndMs: 3000, Text: "串话"},
	}})

	require.Len(t, merged, 1, "被前一句完全包住的段修正后零长，丢弃")
	require.Equal(t, "一整句比较长的", merged[0].Text)
}

func TestMergeSegmentsDropsZeroLengthAndSorts(t *testing.T) {
	merged := MergeSegments([][]types.MeetingSegment{{
		{StartMs: 5000, EndMs: 6000, Text: "后"},
		{StartMs: 1000, EndMs: 2000, Text: "先"},
		{StartMs: 7000, EndMs: 7000, Text: "零长"},
	}})

	require.Len(t, merged, 2)
	require.Equal(t, "先", merged[0].Text)
	require.Equal(t, "后", merged[1].Text)
}

func TestMergeSegmentsPushesStartForwardOnOverlap(t *testing.T) {
	merged := MergeSegments([][]types.MeetingSegment{{
		{StartMs: 1000, EndMs: 3000, Text: "a"},
		{StartMs: 2000, EndMs: 4000, Text: "b"}, // start 早于前一句 end
	}})

	require.Len(t, merged, 2)
	require.EqualValues(t, 3000, merged[1].StartMs, "start 被推到前一句 end")
}

func TestBuildTranscriptFormatsTimestampsAndSpeakers(t *testing.T) {
	out := BuildTranscript([]types.MeetingSegment{
		{StartMs: 0, EndMs: 1000, Text: "开始。", Speaker: "spk0"},
		{StartMs: 3725000, EndMs: 3728000, Text: "一小时后。", Speaker: "spk1"},
	}, map[string]string{"spk0": "张三", "spk1": "李四"})

	require.Equal(t, "00:00:00 张三: 开始。\n01:02:05 李四: 一小时后。", out)
}

func TestBuildTranscriptFallsBackToRawLabelWhenUnmapped(t *testing.T) {
	out := BuildTranscript([]types.MeetingSegment{
		{StartMs: 0, EndMs: 1000, Text: "好。", Speaker: "spk3"},
	}, nil)
	require.Equal(t, "00:00:00 spk3: 好。", out)
}

// 纯空白文本不能让正文里出现 "00:00:02 张三: " 这种只有前缀的空句。
// 同时锁住「行数与 segments 下标不一一对应」这一契约。
func TestBuildTranscriptSkipsBlankSegments(t *testing.T) {
	out := BuildTranscript([]types.MeetingSegment{
		{StartMs: 0, EndMs: 1000, Text: "第一句。", Speaker: "spk0"},
		{StartMs: 2000, EndMs: 3000, Text: "   ", Speaker: "spk0"},
		{StartMs: 4000, EndMs: 5000, Text: "", Speaker: "spk1"},
		{StartMs: 6000, EndMs: 7000, Text: "最后一句。", Speaker: "spk1"},
	}, map[string]string{"spk0": "张三", "spk1": "李四"})

	require.Equal(t, "00:00:00 张三: 第一句。\n00:00:06 李四: 最后一句。", out)
	require.NotContains(t, out, "张三: \n")
	require.NotContains(t, out, "李四: \n")
}

func TestFormatTimestamp(t *testing.T) {
	require.Equal(t, "00:00:00", FormatTimestamp(0))
	require.Equal(t, "00:00:00", FormatTimestamp(999), "向下取整到整秒")
	require.Equal(t, "01:02:05", FormatTimestamp(3725000))
	require.Equal(t, "01:02:06", FormatTimestamp(3726999), "毫秒不进位")
	require.Equal(t, "99:59:59", FormatTimestamp(99*3600*1000+59*60*1000+59*1000))
	require.Equal(t, "100:00:00", FormatTimestamp(100*3600*1000), "超 99 小时不回绕")
	require.Equal(t, "00:00:00", FormatTimestamp(-1500), "负值按 0 处理")
}
