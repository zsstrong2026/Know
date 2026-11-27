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
	return slices
}

// MergeSegments 合并多片结果：按 start 排序、单调修正、去重。
//
// 顺序是有意为之：
//  1. 展平后按 (StartMs, EndMs) 稳定排序——同一时刻的段保持引擎给出的先后。
//  2. 先丢弃零长/倒挂段与空白文本，后面每一步都只面对有效段。
//  3. 再做单调修正，把与前一段重叠的 start 推到前一段的 end。修正后变成
//     零长的段（整句都被前一段吃掉）同样丢弃，否则时间轴上会留下空洞。
//  4. 最后才去重，且键用修正后的 StartMs。理由：去重键要描述「真正写进
//     时间轴的那一句」，而不是引擎原始值；先修正后去重，两条原始时间不同、
//     但修正后落成同一起止与同文的句子才能收敛成一条。反过来（先去重后
//     修正）会留下一对修正后完全相同的段，前端按时间轴渲染就会重复。
//
// 注意边界重叠的重复句通常在第 3 步就因零长被丢掉，第 4 步是兜底：
// 只有本来就与前一段不重叠的同文重复才会走到这里。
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
	seen := make(map[string]struct{}, len(flat))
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
		key := fmt.Sprintf("%d|%d|%s", seg.StartMs, seg.EndMs, seg.Text)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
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
// 尾部空行会变成一条可见的空行。空白文本的段不渲染，避免出现
// "00:00:00 张三: " 这样的空句。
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
