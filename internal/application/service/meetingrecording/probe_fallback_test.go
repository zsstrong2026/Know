package meetingrecording

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

// 浏览器 MediaRecorder 产出的 WebM 不写 Segment Info 的 Duration 字段
// （录制开始时不知道总时长，结束时也不回填），所以 format=duration 与
// stream=duration 都是 "N/A"。但包时间戳是完整的，可以用「最后一个包的
// pts + duration」算出真实时长。这组用例锁住这条回退路径。
func TestParsePacketDurationSumsLastPacket(t *testing.T) {
	// 取自真实麦克风录音的 ffprobe 输出（csv=p=0, packet=pts_time,duration_time）
	out := "13.020000,0.060000\n13.080000,0.060000\n13.140000,0.060000\n"
	got, err := parsePacketDuration(out)
	require.NoError(t, err)
	require.EqualValues(t, 13200, got, "应取最后一个包的 pts+duration")
}

func TestParsePacketDurationTakesMaximumNotLast(t *testing.T) {
	// 包顺序理论上单调，但容器里出现 B 帧重排时不能依赖「最后一行最大」。
	out := "5.000000,0.060000\n1.000000,0.060000\n"
	got, err := parsePacketDuration(out)
	require.NoError(t, err)
	require.EqualValues(t, 5060, got)
}

func TestParsePacketDurationRejectsEmptyAndInvalid(t *testing.T) {
	for _, tc := range []struct {
		name string
		out  string
	}{
		{name: "空输出", out: ""},
		{name: "只有空行", out: "\n\n"},
		{name: "N/A 行", out: "N/A,N/A\n"},
		{name: "缺 duration 列", out: "1.000000\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parsePacketDuration(tc.out)
			require.Error(t, err)
		})
	}
}

// ProbeDuration 的两段式：先问容器时长，拿到 N/A 再扫包。
// 这里用 runToolFn 这个接缝模拟 ffprobe 的两种输出，不需要装 ffprobe。
func TestProbeDurationFallsBackToPacketScanWhenContainerHasNoDuration(t *testing.T) {
	orig := runToolFn
	t.Cleanup(func() { runToolFn = orig })

	var calls [][]string
	runToolFn = func(_ context.Context, _ string, args []string) ([]byte, error) {
		calls = append(calls, args)
		joined := ""
		for _, a := range args {
			joined += a + " "
		}
		if contains(joined, "format=duration") {
			return []byte("N/A\n"), nil
		}
		return []byte("13.020000,0.060000\n13.140000,0.060000\n"), nil
	}

	got, err := ProbeDuration(context.Background(), "/tmp/mic.webm")
	require.NoError(t, err)
	require.EqualValues(t, 13200, got)
	require.Len(t, calls, 2, "第一次问容器时长，第二次扫包")
}

func TestProbeDurationKeepsFastPathWhenContainerHasDuration(t *testing.T) {
	orig := runToolFn
	t.Cleanup(func() { runToolFn = orig })

	calls := 0
	runToolFn = func(context.Context, string, []string) ([]byte, error) {
		calls++
		return []byte("47.123456\n"), nil
	}

	got, err := ProbeDuration(context.Background(), "/tmp/meeting.m4a")
	require.NoError(t, err)
	require.EqualValues(t, 47123, got)
	require.Equal(t, 1, calls, "容器头有时长就不该扫包（几百 MB 的文件扫包慢一个数量级）")
}

func TestProbeDurationReportsWhichStageFailed(t *testing.T) {
	orig := runToolFn
	t.Cleanup(func() { runToolFn = orig })

	runToolFn = func(_ context.Context, _ string, args []string) ([]byte, error) {
		joined := ""
		for _, a := range args {
			joined += a + " "
		}
		if contains(joined, "format=duration") {
			return []byte("N/A\n"), nil
		}
		return nil, errors.New("ffprobe 炸了")
	}

	_, err := ProbeDuration(context.Background(), "/tmp/mic.webm")
	require.Error(t, err)
	require.Contains(t, err.Error(), "ffprobe 炸了", "回退失败也要把底层原因带出来")
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
