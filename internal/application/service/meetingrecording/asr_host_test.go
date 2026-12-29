package meetingrecording

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/config"
)

// hostASRStub 记录宿主机 SenseVoiceASR 的启停调用次数。
type hostASRStub struct {
	starts   atomic.Int32
	stops    atomic.Int32
	startErr error
	stopErr  error
}

func (s *hostASRStub) StartHostASR(context.Context) error {
	s.starts.Add(1)
	return s.startErr
}

func (s *hostASRStub) StopHostASR(context.Context) error {
	s.stops.Add(1)
	return s.stopErr
}

// 启动 sidecar 成功后，应同时拉起宿主机 SenseVoiceASR。
func TestStartASRSidecarStartsHostASR(t *testing.T) {
	host := &hostASRStub{}
	svc := NewService(nil, nil, nil, nil, config.MeetingRecordingConfig{}).
		WithSidecar(&installerStub{}).WithHostASR(host)

	require.NoError(t, svc.StartASRSidecar(context.Background()))
	require.Eventually(t, func() bool { return host.starts.Load() == 1 },
		time.Second, 10*time.Millisecond)
}

// 宿主机服务拉起失败不能把 sidecar 的安装结果标成失败。
func TestStartASRSidecarKeepsDoneWhenHostASRFails(t *testing.T) {
	svc := NewService(nil, nil, nil, nil, config.MeetingRecordingConfig{}).
		WithSidecar(&installerStub{}).
		WithHostASR(&hostASRStub{startErr: errors.New("controller unreachable")})

	require.NoError(t, svc.StartASRSidecar(context.Background()))
	require.Eventually(t, func() bool {
		return svc.ASRStatus(context.Background()).Install.State == "done"
	}, time.Second, 10*time.Millisecond)
}

// 关闭服务时同步停掉宿主机服务；宿主机控制器不可达不阻断容器停止。
func TestStopASRSidecarStopsHostASR(t *testing.T) {
	sidecar := &installerStub{}
	host := &hostASRStub{stopErr: errors.New("controller unreachable")}
	svc := NewService(&chunkRepo{active: 0}, nil, nil, nil, config.MeetingRecordingConfig{}).
		WithSidecar(sidecar).WithHostASR(host)

	require.NoError(t, svc.StopASRSidecar(context.Background()))
	require.Equal(t, 1, sidecar.stops)
	require.Equal(t, int32(1), host.stops.Load())
}
