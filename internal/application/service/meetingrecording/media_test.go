package meetingrecording

import (
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

// 参数拼装是纯逻辑，不需要真的跑 ffmpeg。
func TestNormalizeArgs(t *testing.T) {
	args := normalizeArgs("in.m4a", "out.wav")
	require.Equal(t, []string{
		"-y", "-i", "in.m4a", "-vn", "-ac", "1", "-ar", "16000",
		"-c:a", "pcm_s16le", "-f", "wav", "out.wav",
	}, args)
}

func TestCutSliceArgs(t *testing.T) {
	args := cutSliceArgs("norm.wav", "slice_1.wav", Slice{Index: 1, StartMs: 1200000, LengthMs: 1201000})
	require.Equal(t, []string{
		"-y", "-i", "norm.wav", "-ss", "1200.000", "-t", "1201.000",
		"-c", "copy", "slice_1.wav",
	}, args)
}

// 本机没装 ffmpeg 时，ProbeDuration 必须返回错误而不是 panic；
// 装了 ffmpeg 时，不存在的输入路径同样会失败。两种环境都只断言 err != nil。
func TestFfmpegMissingIsReportedNotPanicked(t *testing.T) {
	if runtime.GOOS == "windows" && testing.Short() {
		t.Skip("Windows 短模式跳过")
	}
	if _, err := ProbeDuration(t.Context(), "/nonexistent/definitely-not-audio.m4a"); err == nil {
		t.Fatal("expected error for missing file")
	}
}
