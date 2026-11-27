package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// 注：会议室（多 Agent 讨论）已占用 MeetingConfig / (*Config).Meeting，
// Go 不允许同名字段与方法，所以会议记录用 MeetingRecordingConfig /
// (*Config).MeetingRecording —— 与「会议室」是两个互不相干的业务域。

func TestMeetingRecordingDefaults(t *testing.T) {
	cfg := &Config{}
	m := cfg.MeetingRecording()
	require.Equal(t, 500, m.AudioMaxMB)
	require.Equal(t, 30, m.RetentionDays)
	require.True(t, m.ASRSidecarEnabled)
	require.Equal(t, "asr-sidecar:9000", m.ASRSidecarAddr)
	require.Equal(t, 900*time.Second, m.ASRSidecarTimeout)
}

func TestMeetingRecordingEnvOverrides(t *testing.T) {
	t.Setenv("MEETING_AUDIO_MAX_MB", "1024")
	t.Setenv("MEETING_AUDIO_RETENTION_DAYS", "0")
	t.Setenv("ASR_SIDECAR_ENABLED", "false")
	t.Setenv("ASR_SIDECAR_ADDR", "asr:9000")
	t.Setenv("ASR_SIDECAR_TIMEOUT", "300")

	cfg := &Config{}
	cfg.applyMeetingRecordingDefaults()
	m := cfg.MeetingRecording()
	require.Equal(t, 1024, m.AudioMaxMB)
	require.Equal(t, 0, m.RetentionDays, "0 表示永久保留，必须能表达")
	require.False(t, m.ASRSidecarEnabled)
	require.Equal(t, "asr:9000", m.ASRSidecarAddr)
	require.Equal(t, 300*time.Second, m.ASRSidecarTimeout)
}

func TestMeetingWorkbenchFlag(t *testing.T) {
	cfg := &Config{Workbench: &WorkbenchConfig{Enabled: true}}
	require.False(t, cfg.Workbench.MeetingsEnabled, "会议默认关闭，由运维显式打开")
}
