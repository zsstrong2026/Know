package meetingrecording

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/adapters/asrsupervisor"
	"github.com/Tencent/WeKnora/internal/config"
)

// installerStub 记录启停调用，用于验证「停止前检查在途任务」的分支。
type installerStub struct {
	stopErr   error
	stops     int
	starts    int
	installed bool
}

func (s *installerStub) Installed(context.Context) (bool, error) {
	return s.installed, nil
}

func (s *installerStub) InstallASRSidecar(
	context.Context, func(asrsupervisor.Progress),
) error {
	s.starts++
	return nil
}

func (s *installerStub) StopASRSidecar(context.Context) error {
	s.stops++
	return s.stopErr
}

// 有在途转写任务时必须拒绝停止，且不能真的去停容器。
// 停容器会在 10 秒后强杀，正在转写的那条会被落成 failed。
func TestStopASRSidecarRejectsWhenTranscribing(t *testing.T) {
	stub := &installerStub{}
	svc := NewService(&chunkRepo{active: 2}, nil, nil, nil, config.MeetingRecordingConfig{}).
		WithSidecar(stub)

	err := svc.StopASRSidecar(context.Background())
	require.ErrorIs(t, err, ErrASRTranscribingBusy)
	require.Contains(t, err.Error(), "2")
	require.Zero(t, stub.stops, "忙碌时不应调用容器停止")
}

// 没有在途任务时正常停止，并把安装状态复位为 idle。
func TestStopASRSidecarSucceedsWhenIdle(t *testing.T) {
	stub := &installerStub{}
	svc := NewService(&chunkRepo{active: 0}, nil, nil, nil, config.MeetingRecordingConfig{}).
		WithSidecar(stub)

	require.NoError(t, svc.StopASRSidecar(context.Background()))
	require.Equal(t, 1, stub.stops)
	require.Equal(t, "idle", svc.ASRStatus(context.Background()).Install.State)
}

// 容器停止失败时把原因透出，不清空安装状态（用户可能需要重试）。
func TestStopASRSidecarPropagatesStopError(t *testing.T) {
	stub := &installerStub{stopErr: errors.New("daemon 不可用")}
	svc := NewService(&chunkRepo{active: 0}, nil, nil, nil, config.MeetingRecordingConfig{}).
		WithSidecar(stub)

	err := svc.StopASRSidecar(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "daemon 不可用")
}

