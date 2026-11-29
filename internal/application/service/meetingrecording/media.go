// 会议录音的 ffmpeg/ffprobe 调用层。
//
// 这里只做三件事：探测时长、把任意来源转成 ASR 能吃的形状、按计划切片。
// 参数拼装被抽成 normalizeArgs / cutSliceArgs 两个纯函数，这样 CI 机器上
// 没装 ffmpeg 也能跑到它们，参数改动立刻被断言抓住。
package meetingrecording

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	ffmpegBin  = "ffmpeg"
	ffprobeBin = "ffprobe"

	// 错误里只带 stderr 末尾这么多字节：ffmpeg 的报错关键信息都在最后几行，
	// 而它偶尔会把整条流的警告刷屏，全量塞进 error 会把日志撑爆。
	errTailLimit = 2048
)

// runToolFn 是「跑一个外部命令」的接缝，生产路径永远指向 runTool。
//
// 抽成变量只为一条用例：验证 ProbeDuration 的两段式回退（先问容器时长、
// N/A 时扫包）需要精确控制两次 ffprobe 的返回，而装不装 ffprobe 不能成为
// 测试能不能跑的前提。
var runToolFn = runTool

// NewWorkDir 在 parent 下建一个本次任务独占的临时目录，返回其路径。
//
// 为什么必须独占：Normalize / CutSlice 在目录里用的是 norm.wav、slice_<i>.wav
// 这类固定文件名，两个录音共用一个目录会互相覆盖音频；而一段两小时的音频
// 规范化成 wav 有上百 MB，忘了删就是实打实的磁盘泄漏。把「唯一」这件事交给
// 这个函数，调用方只需：
//
//	dir, err := NewWorkDir(os.TempDir())
//	...
//	defer os.RemoveAll(dir)
//
// parent 为空时落到系统临时目录。
func NewWorkDir(parent string) (string, error) {
	dir, err := os.MkdirTemp(parent, "meeting-*")
	if err != nil {
		return "", fmt.Errorf("创建会议临时工作目录失败: %w", err)
	}
	return dir, nil
}

// ProbeDuration 返回音频时长（毫秒）。
//
// 先问容器层的 format=duration：会议录音是单一音轨，容器头够用时逐包扫描
// 在几百 MB 的文件上会慢一个数量级。
//
// 但浏览器 MediaRecorder 产出的 WebM 不写 Segment Info 的 Duration
// （录制开始时不知道总时长、结束时也不回填），format 与 stream 两级都是 N/A。
// 那份文件并没有坏，包时间戳是完整的 —— 所以拿到 N/A 时回退到逐包扫描，
// 取「最后一个包的 pts + duration」。不这么兜的话，麦克风录音全部会以
// 「文件损坏」失败，而这恰恰是主要采集路径。
func ProbeDuration(ctx context.Context, path string) (int64, error) {
	out, err := runToolFn(ctx, ffprobeBin, []string{
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=nw=1:nk=1",
		path,
	})
	if err != nil {
		return 0, err
	}
	duration, err := parseProbeDuration(string(out))
	if err == nil {
		return duration, nil
	}

	// 只有「时长字段缺失」才值得回退。ffprobe 整体失败（文件读不了、参数被拒）
	// 已经在上面返回了；这里如果连包都扫不出来，就把两段原因一起报出来，
	// 免得排障时以为是扫包那一步的问题。
	packets, scanErr := runToolFn(ctx, ffprobeBin, []string{
		"-v", "error",
		"-select_streams", "a:0",
		"-show_entries", "packet=pts_time,duration_time",
		"-of", "csv=p=0",
		path,
	})
	if scanErr != nil {
		return 0, fmt.Errorf("%w（回退扫描音频包失败: %v）", err, scanErr)
	}
	return parsePacketDuration(string(packets))
}

// parsePacketDuration 从 ffprobe 的逐包输出算出总时长（毫秒）。
//
// 输出形如 "13.080000,0.060000"，每行一个包。取最大值而不是最后一行：
// 容器里存在 B 帧重排时行的顺序不一定单调。
func parsePacketDuration(out string) (int64, error) {
	var maxEnd float64 = -1
	valid := 0
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Split(line, ",")
		if len(fields) < 2 {
			continue
		}
		pts, err := strconv.ParseFloat(strings.TrimSpace(fields[0]), 64)
		if err != nil {
			continue
		}
		dur, err := strconv.ParseFloat(strings.TrimSpace(fields[1]), 64)
		if err != nil {
			continue
		}
		valid++
		if end := pts + dur; end > maxEnd {
			maxEnd = end
		}
	}
	if valid == 0 || maxEnd <= 0 {
		return 0, fmt.Errorf("ffprobe 没有可用时间戳的音频包（输出 %q）", clip(out))
	}
	return int64(math.Round(maxEnd * 1000)), nil
}

// parseProbeDuration 解析 ffprobe 的 format=duration 输出（秒，可能带换行）。
//
// 抽成纯函数是为了能在没有 ffprobe 的机器上覆盖 "N/A"、空串这类失败分支。
func parseProbeDuration(out string) (int64, error) {
	raw := strings.TrimSpace(out)
	sec, parseErr := strconv.ParseFloat(raw, 64)
	if parseErr != nil {
		return 0, fmt.Errorf("解析 ffprobe 时长失败（输出 %q）: %w", clip(raw), parseErr)
	}
	// NaN/Inf/负数说明容器头坏掉了。直接返回 0 会让上层把整段录音当空文件
	// 静默跳过，所以宁可报错。
	if math.IsNaN(sec) || math.IsInf(sec, 0) || sec < 0 {
		return 0, fmt.Errorf("ffprobe 返回了非法时长 %q（文件可能损坏）", clip(raw))
	}
	return int64(math.Round(sec * 1000)), nil
}

// Normalize 转成 16k 单声道 s16le wav，返回文件路径。
//
// 为什么定死 16k 单声道 s16le：Paraformer 只接受这个形状，采样率不符会
// 直接报错或静默转写出乱码；而 m4a/mp3 的容器解码方式各家不同，先统一成
// 裸 PCM 后，切片才能用 -c copy 零转码。
//
// workDir 必须是 NewWorkDir 建出的、本次任务独占的临时目录，调用方负责
// `defer os.RemoveAll(workDir)`。因为目录已保证唯一，函数内部才敢用 "norm.wav"
// 这种固定文件名；把同一个 workDir 交给两个录音会直接互相覆盖音频。
// 这里不做 MkdirAll，是因为静默建目录会掩盖「临时目录没准备好」这类本应在
// 调度层暴露的问题。
func Normalize(ctx context.Context, src, workDir string) (string, error) {
	out := filepath.Join(workDir, "norm.wav")
	if _, err := runTool(ctx, ffmpegBin, normalizeArgs(src, out)); err != nil {
		return "", err
	}
	return out, nil
}

// CutSlice 从已规范化的 wav 切一片（不重编码）。
//
// 前提是 wav 已由 Normalize 产出：wav 里没有帧间预测，-c copy 才切得准。
//
// 与 Normalize 同一约定：wav 与 workDir 都必须属于同一个本次任务独占的
// NewWorkDir 目录（调用方 `defer os.RemoveAll(workDir)`），所以内部
// "slice_<i>.wav" 这样的固定文件名是安全的；跨任务共用一个目录会互相覆盖。
func CutSlice(ctx context.Context, wav, workDir string, s Slice) (string, error) {
	out := filepath.Join(workDir, fmt.Sprintf("slice_%d.wav", s.Index))
	if _, err := runTool(ctx, ffmpegBin, cutSliceArgs(wav, out, s)); err != nil {
		return "", err
	}
	return out, nil
}

// concatWavFn 是「拼接多段 wav」的接缝，生产路径永远指向 ConcatWav。
//
// 抽成变量与 normalizeFn / probeDurationFn 同一理由：CI 机器上不一定装了
// ffmpeg，段合并的用例需要一个不依赖外部二进制的替身。
var concatWavFn = ConcatWav

// ConcatWav 把多份已规范化的 wav 按顺序拼成一份，用于多段录音合并。
//
// 前提与 CutSlice 相同：输入必须是 Normalize 产出的同格式裸 PCM，才能用
// -c copy 零转码拼接。段与段来自不同的 MediaRecorder，各自有独立的容器头，
// 只有先解码成 wav 才可能拼出合法音频（直接拼 webm 字节会得到坏文件）。
func ConcatWav(ctx context.Context, wavs []string, workDir string) (string, error) {
	if len(wavs) == 0 {
		return "", errors.New("no wav to concat")
	}
	if len(wavs) == 1 {
		return wavs[0], nil
	}
	list := filepath.Join(workDir, "concat.txt")
	var buf strings.Builder
	for _, wav := range wavs {
		// concat demuxer 的 file 指令用单引号包裹；路径内的单引号按官方约定转义。
		buf.WriteString("file '")
		buf.WriteString(strings.ReplaceAll(wav, "'", `'\''`))
		buf.WriteString("'\n")
	}
	if err := os.WriteFile(list, []byte(buf.String()), 0o600); err != nil {
		return "", err
	}
	out := filepath.Join(workDir, "merged.wav")
	args := []string{
		"-y", "-nostdin", "-loglevel", "error",
		"-f", "concat", "-safe", "0", "-i", list,
		"-c", "copy", out,
	}
	if _, err := runTool(ctx, ffmpegBin, args); err != nil {
		return "", err
	}
	return out, nil
}

// normalizeArgs 拼 Normalize 的参数。
//
// -nostdin 断掉 ffmpeg 对终端的读取：服务端跑时 stdin 没有交互者，残留的
// 交互提示会让进程等在那里直到超时。
//
// -loglevel error 把告警刷屏关掉：一段两小时的录音能刷出几 MB 的「non-monotonic
// dts」之类警告，而 stderr 是先整段收进内存再截尾巴的，不设级别就等于让
// 无用输出占满内存。error 级别只留真正的失败信息，正好是错误消息需要的那部分。
//
// -vn 显式丢视频流：会议录音常从视频里扒音轨，不丢的话 mp4 输入会带上
// 一整路视频去转码，凭空慢几倍。
func normalizeArgs(src, out string) []string {
	return []string{
		"-y", // 临时目录可能残留上次失败的文件，直接覆盖而不是停下来问
		"-nostdin",
		"-loglevel", "error",
		"-i", src,
		"-vn",
		"-ac", "1",
		"-ar", "16000",
		"-c:a", "pcm_s16le",
		"-f", "wav",
		out,
	}
}

// cutSliceArgs 拼 CutSlice 的参数。
//
// -nostdin / -loglevel error 的理由同 normalizeArgs。
//
// -ss 放在 -i 之后：放在 -i 之前是「快速定位」，对带关键帧的视频要靠跳到
// 最近关键帧再解码，时间会偏；放在之后是精确 seek。wav 无关键帧概念，
// 精确 seek 也只是跳过字节，代价可以忽略，所以选精确。
func cutSliceArgs(wav, out string, s Slice) []string {
	return []string{
		"-y",
		"-nostdin",
		"-loglevel", "error",
		"-i", wav,
		"-ss", formatSeconds(s.StartMs),
		"-t", formatSeconds(s.LengthMs),
		"-c", "copy",
		out,
	}
}

// formatSeconds 把毫秒渲染成 ffmpeg 认的小数秒，保留三位。
//
// 毫秒本身就是三位小数，多给位数是噪音；不足三位则会被 %.3f 补齐，
// 避免 "1200.0" 这类在不同 ffmpeg 版本上解析行为不一致的写法。
func formatSeconds(ms int64) string {
	return fmt.Sprintf("%.3f", float64(ms)/1000)
}

// runTool 跑一个外部命令并返回 stdout。
//
// stderr 单独收：ProbeDuration 要拿 stdout 当时长解析，和 stderr 混在
// 一起就解析不出来了；出错时再把 stderr 尾巴拼进 error。
func runTool(ctx context.Context, bin string, args []string) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		// 未安装是最常见的部署事故，单独给一句人话，别让运维去猜 exit status 1。
		var execErr *exec.Error
		if errors.As(err, &execErr) && errors.Is(execErr.Err, exec.ErrNotFound) {
			return nil, fmt.Errorf("%s 未安装或不在 PATH 中，会议转写需要 ffmpeg: %w", bin, err)
		}
		tail := stderrTail(stderr.Bytes())
		if tail == "" {
			tail = stderrTail(stdout.Bytes())
		}
		// 上下文取消（任务被删/超时）不是 ffmpeg 的错，透出 ctx 的原因，
		// 否则排障时会误以为是音频文件有问题。仍然带 stderr 尾巴：被杀之前
		// 最后一行往往就是「读到哪个文件/哪一步」的唯一线索。用 %w 包 ctxErr
		// 保持 errors.Is(err, context.Canceled) 成立。
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("%s 被取消: %w（stderr 末尾: %s）", bin, ctxErr, tail)
		}
		return nil, fmt.Errorf("%s %s 失败: %w（stderr 末尾 %d 字节: %s）",
			bin, strings.Join(args, " "), err, errTailLimit, tail)
	}
	return stdout.Bytes(), nil
}

// cutAtRuneBoundary 返回不超过 limit 字节、且不劈开多字节字符的前缀长度。
// 它只用于「取开头」（clip）：切点落在续字节（10xxxxxx）上时往前退到该字符的
// 首字节，宁可少半个字符，也不要非法编码。
//
// 注意方向：这是**前向截断**用的规则，回退（--）到字符起点。
// 取末尾的 stderrTail 不能复用它，见 runeStartAt。
func cutAtRuneBoundary(s string, limit int) int {
	if len(s) <= limit {
		return len(s)
	}
	for limit > 0 && s[limit]&0xC0 == 0x80 {
		limit--
	}
	return limit
}

// runeStartAt 把起始下标 i 前向推进到字符边界上（跳过续字节），供「取末尾」使用。
//
// 为什么不能复用 cutAtRuneBoundary：那个 helper 是为前缀截断写的，只回退。
// 一旦拿它去算尾部的**起始下标**，语义正好相反——它会把 i 退回到 0，
// 让 2049 字节的输入一个字节都截不掉（越界断言随之失败）。方向必须分开。
func runeStartAt(s string, i int) int {
	if i < 0 {
		return 0
	}
	for i < len(s) && s[i]&0xC0 == 0x80 {
		i++
	}
	return i
}

// stderrTail 取末尾 errTailLimit 字节。
//
// 起点要用 runeStartAt 前向推到字符边界上：裸切一行多字节文本的开头
// 常常是半个字符，剩下的整段就是非法 UTF-8。这条 error 最终可能被序列化进
// JSON 响应，非法字节会让序列化失败或变成乱码。
func stderrTail(b []byte) string {
	s := string(b)
	if len(s) > errTailLimit {
		s = s[runeStartAt(s, len(s)-errTailLimit):]
	}
	return strings.TrimSpace(s)
}

// clip 把短文本截断到合理长度，防止把整段 ffprobe 输出塞进 error。
func clip(s string) string {
	const limit = 128
	if len(s) <= limit {
		return s
	}
	// 截断点同样要落在字符边界上：中文错误信息在 128 字节处几乎必然被劈开。
	return s[:cutAtRuneBoundary(s, limit)] + "..."
}
