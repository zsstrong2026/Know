// 会议录音的纯函数层：切片计划、时间轴合并与转写渲染。
//
// 本文件不碰 DB / HTTP / ffmpeg / asynq，后续任务在同一包里补这些。
package meetingrecording

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

const (
	SliceThresholdMs = 40 * 60 * 1000 // 超过才切片
	SliceLengthMs    = 20 * 60 * 1000 // 单片长度
	SliceOverlapMs   = 1000           // 重叠
	SliceConcurrency = 2
)

// 未识别说话人的占位名（前端与摘要都靠这个名字判断「负责人待补」）。
const unknownSpeaker = "未知说话人"

// Slice 是一片待转写的音频区间。
type Slice struct {
	Index    int
	StartMs  int64
	LengthMs int64
}

// PlanSlices 根据总时长给出切片计划。空切片表示整段处理。
//
// 每片末尾多带 SliceOverlapMs 的重叠尾巴，避免切点吞字；长度再被
// 剩余时长夹住，所以最后一片不会越界，且一定能覆盖到 totalMs。
//
// 尾片保护：总时长刚好越过 SliceLengthMs 的整数倍（例如
// SliceThresholdMs+1）时，按上面的算术会得到一个只有几毫秒的尾片，
// ffmpeg 对这种区间可能直接报错。因此尾片长度小于 SliceOverlapMs 时
// 不单独成片，而是把上一片的 LengthMs 拉长到覆盖到 totalMs，并少返回
// 一片——片数与 StartMs 仍是连续的。
func PlanSlices(totalMs int64) []Slice {
	if totalMs <= SliceThresholdMs {
		return nil
	}
	count := int((totalMs + SliceLengthMs - 1) / SliceLengthMs)
	slices := make([]Slice, 0, count)
	for i := 0; i < count; i++ {
		start := int64(i) * SliceLengthMs
		length := int64(SliceLengthMs + SliceOverlapMs)
		if remaining := totalMs - start; remaining < length {
			length = remaining
		}
		slices = append(slices, Slice{Index: i, StartMs: start, LengthMs: length})
	}
	// totalMs > SliceThresholdMs 时 count >= 3，所以 last-1 一定存在，
	// 合并后 Index 仍从 0 连续递增。
	if last := len(slices) - 1; slices[last].LengthMs < SliceOverlapMs {
		tail := slices[last]
		prev := &slices[last-1]
		prev.LengthMs = tail.StartMs + tail.LengthMs - prev.StartMs
		slices = slices[:last]
	}
	return slices
}

// MergeSegments 合并多片结果：按 start 排序、单调修正。
//
// 顺序是有意为之：
//  1. 展平后按 (StartMs, EndMs) 稳定排序——同一时刻的段保持引擎给出的先后。
//  2. 先丢弃零长/倒挂段与空白文本，后面每一步都只面对有效段。
//  3. 再做单调修正，把与前一段重叠的 start 推到前一段的 end。修正后变成
//     零长的段（整句都被前一段吃掉）同样丢弃。
//
// 取舍：被前一段完全包住的段（修正后零长）会被丢掉，这是刻意的。前端靠
// 单调不降的时间轴做音频跳转与逐句高亮，如果保留重叠段，时间轴就会倒退，
// 跳转和高亮的定位都会错乱；代价是多人串话（crosstalk）里被盖住的那半句
// 丢失，不进入转写。宁可少一句，也不要时间轴不自洽。
//
// 这里没有再挂一张去重 map：第 3 步已经证明了「键相同的一对无法同时存活」。
// 设先被接受的段为 (S, E)，E > S；后一个段在排序里 StartMs 相同、EndMs 相同，
// 故它的 StartMs = S < prevEnd（prevEnd >= E > S），会被夹到 prevEnd >= E，
// 于是 EndMs <= StartMs 被第 3 步丢弃。也就是说 (start,end,text) 完全相同的
// 重复只可能来自「时间轴上的重叠」，而那已经在第 3 步收敛了；时间不同、文本
// 相同的两句本来就该各自保留，用键也去不掉。因此去重 map 是不可达代码。
func MergeSegments(slices [][]types.MeetingSegment) []types.MeetingSegment {
	total := 0
	for _, s := range slices {
		total += len(s)
	}
	if total == 0 {
		return nil
	}

	flat := make([]types.MeetingSegment, 0, total)
	for _, s := range slices {
		flat = append(flat, s...)
	}

	sort.SliceStable(flat, func(i, j int) bool {
		if flat[i].StartMs != flat[j].StartMs {
			return flat[i].StartMs < flat[j].StartMs
		}
		return flat[i].EndMs < flat[j].EndMs
	})

	merged := make([]types.MeetingSegment, 0, len(flat))
	for _, seg := range flat {
		if seg.EndMs <= seg.StartMs || strings.TrimSpace(seg.Text) == "" {
			continue
		}
		if n := len(merged); n > 0 {
			if prevEnd := merged[n-1].EndMs; seg.StartMs < prevEnd {
				seg.StartMs = prevEnd
			}
			if seg.EndMs <= seg.StartMs {
				continue
			}
		}
		merged = append(merged, seg)
	}
	if len(merged) == 0 {
		return nil
	}
	return merged
}

// BuildTranscript 渲染成 "HH:MM:SS 说话人: 文本" 的全文。
//
// 一段一行、以 \n 连接、结尾不留换行：前端直接把整串贴进只读文本框，
// 尾部空行会变成一条可见的空行。
//
// 空白/纯空格的段整段跳过，所以永远不会渲染出 "00:00:00 张三: " 这种只有
// 前缀没有内容的空句。代价是：转写行与传入的 segments 下标不再一一对应，
// 下游若要按行回查 segments（例如逐句高亮）必须自己跳过空白段，不能拿行号
// 当 slice 下标。
func BuildTranscript(segments []types.MeetingSegment, speakerMap map[string]string) string {
	lines := make([]string, 0, len(segments))
	for _, seg := range segments {
		text := strings.TrimSpace(seg.Text)
		if text == "" {
			continue
		}
		lines = append(lines, FormatTimestamp(seg.StartMs)+" "+speakerName(seg.Speaker, speakerMap)+": "+text)
	}
	return strings.Join(lines, "\n")
}

// speakerName 取映射后的名字；未命中回退原始标签；都为空则用占位名。
func speakerName(speaker string, speakerMap map[string]string) string {
	if name := strings.TrimSpace(speakerMap[speaker]); name != "" {
		return name
	}
	if label := strings.TrimSpace(speaker); label != "" {
		return label
	}
	return unknownSpeaker
}

// FormatTimestamp 把毫秒渲染成 HH:MM:SS（向下取整到整秒）。
//
// 小时不足两位补零，但不在 99 小时处回绕：超过 99 小时直接输出三位
// 小时（例如 "100:00:00"）。回绕会让上一句和下一句的时间倒流，比数字
// 多一位更难排查。负数按 0 处理，避免把「未知时刻」印成 "-1:59:59"。
func FormatTimestamp(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	totalSeconds := ms / 1000
	return fmt.Sprintf("%02d:%02d:%02d",
		totalSeconds/3600,
		totalSeconds%3600/60,
		totalSeconds%60,
	)
}
