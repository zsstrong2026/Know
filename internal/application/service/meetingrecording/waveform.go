// 会议录音声浪：用 ffmpeg 把音频解码成 1kHz 单声道 PCM，按桶取峰值。
//
// 为什么不算在落库阶段：峰值只服务播放器画图，属于可重算的派生数据；
// 放进详情接口按需计算 + 进程内缓存，既不占表结构，也不影响上传链路。
package meetingrecording

import (
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// waveformBuckets 与前端柱子数量解耦：后端多给一些，前端按画布宽度重采样。
	waveformBuckets = 600
	// waveformSampleRate 只求峰值包络，1kHz 足够；2 小时音频解码出来约 14MB。
	waveformSampleRate = 1000
)

// waveformCache 以「音频路径 + 字节数 + 桶数」为键：同一段录音只解码一次。
var waveformCache sync.Map

// Waveform 返回 0..1 的峰值数组（长度为 waveformBuckets）。
//
// 鉴权与音频流同一口径：租户 / 属主只从 ctx 取；音频已被保留期清理时返回 404，
// 前端据此回落成伪波形，不把它当成错误弹窗。
func (s *Service) Waveform(ctx context.Context, id string) ([]float64, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	rec, err := s.repo.GetRecording(ctx, tenantID, ownerID, strings.TrimSpace(id))
	if err != nil {
		return nil, translateErr(err, "meeting recording not found")
	}
	if rec.AudioPath == "" || s.files == nil {
		return nil, notFound("meeting recording audio is not available")
	}

	key := fmt.Sprintf("%s:%d:%d", rec.AudioPath, rec.AudioBytes, waveformBuckets)
	if cached, ok := waveformCache.Load(key); ok {
		if peaks, ok := cached.([]float64); ok {
			return peaks, nil
		}
	}

	dir, err := NewWorkDir("")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()

	path, err := s.materializeAudio(ctx, rec, dir)
	if err != nil {
		return nil, err
	}
	peaks, err := computeWaveform(ctx, path, waveformBuckets)
	if err != nil {
		return nil, err
	}
	waveformCache.Store(key, peaks)
	return peaks, nil
}

// computeWaveform 解码音频并按桶聚合峰值。
//
// 每个桶取绝对值的最大值（而不是平均值）：声浪是给人看「哪里有声音」的，
// 平均值会把一段短促的发言抹平。归一化用全局最大值，保证最响的一根是满高。
func computeWaveform(ctx context.Context, path string, buckets int) ([]float64, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()

	raw, err := runToolFn(ctx, ffmpegBin, []string{
		"-v", "error",
		"-i", path,
		"-vn",
		"-ac", "1",
		"-ar", strconv.Itoa(waveformSampleRate),
		"-f", "s16le",
		"-",
	})
	if err != nil {
		return nil, fmt.Errorf("decode audio for waveform: %w", err)
	}

	total := len(raw) / 2
	if total == 0 {
		return []float64{}, nil
	}
	if buckets <= 0 {
		buckets = waveformBuckets
	}
	if buckets > total {
		buckets = total
	}

	peaks := make([]float64, buckets)
	size := float64(total) / float64(buckets)
	var max float64
	for i := 0; i < buckets; i++ {
		start := int(math.Floor(float64(i) * size))
		end := int(math.Floor(float64(i+1) * size))
		if end > total {
			end = total
		}
		if end <= start {
			end = start + 1
		}
		var bucketMax float64
		for j := start; j < end; j++ {
			// s16le：小端有符号，取绝对值前先转 int16，避免符号位被当成大数。
			v := math.Abs(float64(int16(binary.LittleEndian.Uint16(raw[j*2:]))))
			if v > bucketMax {
				bucketMax = v
			}
		}
		peaks[i] = bucketMax
		if bucketMax > max {
			max = bucketMax
		}
	}
	if max > 0 {
		for i := range peaks {
			peaks[i] = math.Round(peaks[i]/max*1000) / 1000
		}
	}
	return peaks, nil
}
