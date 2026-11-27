package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// MeetingRecordingConfig 是会议记录的运行参数。
//
// 与 WorkbenchConfig 分离：那边是发布门禁（开/关哪块功能），这里是数值参数，
// 两者生命周期不同——门禁随版本发布变，参数由运维按部署环境调。
//
// 命名注意：会议室（多 Agent 讨论）已占用 Config.Meeting / MeetingConfig，
// Go 不允许同名字段与方法，故这里叫 MeetingRecordingConfig，读入口是
// (*Config).MeetingRecording。
//
// 本结构不参与 YAML 解码，只由环境变量注入（见 applyMeetingRecordingDefaults）。
type MeetingRecordingConfig struct {
	// AudioMaxMB 单次上传音频大小上限（MB），默认 500。
	AudioMaxMB int
	// RetentionDays 音频保留天数，默认 30；0 表示永久保留。
	RetentionDays int
	// ASRSidecarEnabled 是否启用 ASR sidecar；关闭时整个功能隐藏。
	ASRSidecarEnabled bool
	// ASRSidecarAddr sidecar 地址，默认 asr-sidecar:9000（容器内 DNS）。
	ASRSidecarAddr string
	// ASRSidecarTimeout 单次转写请求超时，默认 900s。
	ASRSidecarTimeout time.Duration
}

// MeetingRecording 返回会议记录参数，未配置时用默认值。值语义，永不返回 nil。
func (c *Config) MeetingRecording() MeetingRecordingConfig {
	if c == nil || c.meetingRecording == nil {
		return defaultMeetingRecordingConfig()
	}
	return *c.meetingRecording
}

func defaultMeetingRecordingConfig() MeetingRecordingConfig {
	return MeetingRecordingConfig{
		AudioMaxMB:        500,
		RetentionDays:     30,
		ASRSidecarEnabled: true,
		ASRSidecarAddr:    "asr-sidecar:9000",
		ASRSidecarTimeout: 900 * time.Second,
	}
}

// applyMeetingRecordingDefaults 读环境变量覆盖默认值，供 LoadConfig 调用。
//
// 取值规则：AudioMaxMB 只接受 > 0；RetentionDays 接受 >= 0（0 = 永久保留，
// 必须可表达，因此不能用 0 当「未设置」的哨兵）；timeout 只接受 > 0（秒）。
// 非法值一律忽略，保留默认值。
func (c *Config) applyMeetingRecordingDefaults() {
	m := defaultMeetingRecordingConfig()
	if v := strings.TrimSpace(os.Getenv("MEETING_AUDIO_MAX_MB")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			m.AudioMaxMB = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("MEETING_AUDIO_RETENTION_DAYS")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			m.RetentionDays = n
		}
	}
	if v := strings.TrimSpace(os.Getenv("ASR_SIDECAR_ENABLED")); v != "" {
		m.ASRSidecarEnabled = v == "1" || strings.EqualFold(v, "true") ||
			strings.EqualFold(v, "yes") || strings.EqualFold(v, "on")
	}
	if v := strings.TrimSpace(os.Getenv("ASR_SIDECAR_ADDR")); v != "" {
		m.ASRSidecarAddr = v
	}
	if v := strings.TrimSpace(os.Getenv("ASR_SIDECAR_TIMEOUT")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			m.ASRSidecarTimeout = time.Duration(n) * time.Second
		}
	}
	c.meetingRecording = &m
}
