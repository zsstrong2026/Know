package meetingrecording

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

// 参数拼装是纯逻辑，不需要真的跑 ffmpeg。
func TestNormalizeArgs(t *testing.T) {
	args := normalizeArgs("in.m4a", "out.wav")
	require.Equal(t, []string{
		"-y", "-nostdin", "-loglevel", "error",
		"-i", "in.m4a", "-vn", "-ac", "1", "-ar", "16000",
		"-c:a", "pcm_s16le", "-f", "wav", "out.wav",
	}, args)
}

func TestCutSliceArgs(t *testing.T) {
	args := cutSliceArgs("norm.wav", "slice_1.wav", Slice{Index: 1, StartMs: 1200000, LengthMs: 1201000})
	require.Equal(t, []string{
		"-y", "-nostdin", "-loglevel", "error",
		"-i", "norm.wav", "-ss", "1200.000", "-t", "1201.000",
		"-c", "copy", "slice_1.wav",
	}, args)
}

// NewWorkDir 是「临时产物归属」契约的唯一执行者：两次调用必须拿到不同目录，
// 否则两个录音会共用一个 norm.wav 互相覆盖；目录还必须能被 RemoveAll 清掉，
// 否则每小时上百 MB 的 wav 就永久留在盘上。
func TestNewWorkDir(t *testing.T) {
	parent := t.TempDir()

	dir1, err := NewWorkDir(parent)
	require.NoError(t, err)
	dir2, err := NewWorkDir(parent)
	require.NoError(t, err)

	require.NotEqual(t, dir1, dir2, "两次调用必须得到不同目录")
	require.True(t, strings.HasPrefix(dir1, parent), "应在 parent 下创建: %s", dir1)

	for _, dir := range []string{dir1, dir2} {
		info, statErr := os.Stat(dir)
		require.NoError(t, statErr)
		require.True(t, info.IsDir())
	}

	// 目录应可写，且清理后不再存在。
	require.NoError(t, os.WriteFile(filepath.Join(dir1, "norm.wav"), []byte("x"), 0o600))
	require.NoError(t, os.RemoveAll(dir1))
	_, statErr := os.Stat(dir1)
	require.True(t, os.IsNotExist(statErr), "RemoveAll 后目录应不存在")
}

// stderrTail 按字节截断，切点可能落在多字节字符中间，产出的非法 UTF-8 会流到
// JSON 响应里。断言两条：截断后仍是合法 UTF-8，且完整保留了末尾内容。
func TestStderrTailKeepsValidUTF8(t *testing.T) {
	var b strings.Builder
	b.WriteString("错") // 3 字节，让总长 ≡ 0 (mod 3) 时切点落在字符中间
	for b.Len() <= errTailLimit+4 {
		b.WriteString("误")
	}
	b.WriteString("尾部")
	raw := []byte(b.String())

	// 先证明这个夹具确实构造出了「劈开字符」的场景，否则测试没有意义。
	require.False(t,
		utf8.ValidString(string(raw[len(raw)-errTailLimit:])),
		"夹具应让裸字节截断产出非法 UTF-8")

	got := stderrTail(raw)
	require.True(t, utf8.ValidString(got), "stderrTail 产出了非法 UTF-8: %q", got)
	require.True(t, strings.HasSuffix(got, "尾部"), "末尾内容不应被吃掉")
	require.LessOrEqual(t, len(got), errTailLimit)
}

func TestStderrTailShortInputUnchanged(t *testing.T) {
	require.Equal(t, "short error", stderrTail([]byte("  short error\n")))
}

// clip 原来按字节硬切 128，中文错误信息几乎必然在切点处留下半个字符，
// 非法编码会一路流到 JSON 响应里。断言：仍是合法 UTF-8，且不超过上限。
func TestClipKeepsValidUTF8(t *testing.T) {
	// 每个汉字 3 字节，128 不是 3 的倍数 → 裸切一定劈开第 43 个汉字。
	raw := strings.Repeat("错", 60)
	require.False(t, utf8.ValidString(raw[:128]), "夹具应让裸字节截断产出非法 UTF-8")

	got := clip(raw)
	require.True(t, utf8.ValidString(got), "clip 产出了非法 UTF-8: %q", got)
	require.True(t, strings.HasSuffix(got, "..."), "截断后应带省略号")
	// 省略号前是完整字符，因此总长不会超过 128 + 3。
	require.LessOrEqual(t, len(got), 128+len("..."))
}

// 不超长时原样返回，不追加省略号。
func TestClipShortInputUnchanged(t *testing.T) {
	require.Equal(t, "短", clip("短"))
}

func TestParseProbeDuration(t *testing.T) {
	cases := []struct {
		name    string
		out     string
		want    int64
		wantErr bool
	}{
		{name: "带换行的秒数", out: "47.123456\n", want: 47123},
		{name: "N/A", out: "N/A", wantErr: true},
		{name: "空输出", out: "", wantErr: true},
		{name: "负值", out: "-1.0", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseProbeDuration(tc.out)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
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
