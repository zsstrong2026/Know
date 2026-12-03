package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/adapters/asrclient"
	"github.com/Tencent/WeKnora/internal/adapters/asrsupervisor"
	"github.com/Tencent/WeKnora/internal/application/service/meetingrecording"
	"github.com/Tencent/WeKnora/internal/config"
)

// asrStatusRouter 只装配 asr-status 一条路由：这个端点不读库、不需要调用者上下文。
func asrStatusRouter(client *asrclient.Client) *gin.Engine {
	gin.SetMode(gin.TestMode)
	svc := meetingrecording.NewService(nil, nil, nil, client,
		config.MeetingRecordingConfig{})
	h := NewWorkbenchMeetingHandler(svc)
	r := gin.New()
	r.GET("/api/v1/workbench/meeting-recordings/asr-status", h.ASRStatus)
	return r
}

func getASRStatus(t *testing.T, r *gin.Engine) meetingrecording.ASRStatus {
	t.Helper()
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(
		http.MethodGet, "/api/v1/workbench/meeting-recordings/asr-status", nil))
	require.Equal(t, http.StatusOK, w.Code)
	var resp struct {
		Data meetingrecording.ASRStatus `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	return resp.Data
}

// 未配置客户端：部署层关闭转写，不发任何请求，enabled/available 均为 false。
func TestWorkbenchMeetingASRStatusDisabled(t *testing.T) {
	got := getASRStatus(t, asrStatusRouter(nil))
	require.False(t, got.Enabled)
	require.False(t, got.Available)
}

// sidecar 健康且模型已加载才 available；loaded=false 仍视为不可用。
func TestWorkbenchMeetingASRStatusHealth(t *testing.T) {
	var loaded atomic.Bool
	loaded.Store(true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/health", r.URL.Path)
		_, _ = w.Write([]byte(
			`{"loaded":` + strconv.FormatBool(loaded.Load()) + `,"engine":"paraformer-zh"}`))
	}))
	defer server.Close()

	router := asrStatusRouter(asrclient.New(asrclient.Config{
		Addr:    server.URL,
		Timeout: time.Second,
	}))

	got := getASRStatus(t, router)
	require.True(t, got.Enabled)
	require.True(t, got.Available)

	loaded.Store(false)
	got = getASRStatus(t, router)
	require.True(t, got.Enabled)
	require.False(t, got.Available, "模型未加载完不能算可用")
}

// stubSidecarStarter 记录一键安装/停止调用次数。
type stubSidecarStarter struct {
	err       error
	stopErr   error
	starts    int
	stops     int
	installed bool
}

func (s *stubSidecarStarter) Installed(context.Context) (bool, error) {
	return s.installed, nil
}

func (s *stubSidecarStarter) InstallASRSidecar(
	ctx context.Context, report func(asrsupervisor.Progress),
) error {
	s.starts++
	if report != nil {
		report(asrsupervisor.Progress{Stage: asrsupervisor.StageReady})
	}
	return s.err
}

func (s *stubSidecarStarter) StopASRSidecar(context.Context) error {
	s.stops++
	return s.stopErr
}

// 一键安装：没注入启动器返回 501（前端退回复制命令）；注入后返回 202，
// 安装在后 goroutine 里执行，因此这里只断言触发次数。
func TestWorkbenchMeetingStartASRSidecar(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const path = "/api/v1/workbench/meeting-recordings/asr-sidecar/start"
	newRouter := func(svc *meetingrecording.Service) *gin.Engine {
		r := gin.New()
		r.POST(path, NewWorkbenchMeetingHandler(svc).StartASRSidecar)
		return r
	}
	post := func(r *gin.Engine) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
		return w
	}

	bare := meetingrecording.NewService(nil, nil, nil, nil, config.MeetingRecordingConfig{})
	require.Equal(t, http.StatusNotImplemented, post(newRouter(bare)).Code)

	stub := &stubSidecarStarter{}
	svc := meetingrecording.NewService(nil, nil, nil, nil, config.MeetingRecordingConfig{}).
		WithSidecar(stub)
	require.Equal(t, http.StatusAccepted, post(newRouter(svc)).Code)
	require.Eventually(t, func() bool { return stub.starts == 1 }, time.Second, 10*time.Millisecond)
}

// 安装完成后状态应为 done，且阶段落在 wait-engine（容器已起、模型仍在加载）。
func TestWorkbenchMeetingInstallStateReachesDone(t *testing.T) {
	svc := meetingrecording.NewService(nil, nil, nil, nil, config.MeetingRecordingConfig{}).
		WithSidecar(&stubSidecarStarter{})
	require.NoError(t, svc.StartASRSidecar(context.Background()))

	require.Eventually(t, func() bool {
		return svc.ASRStatus(context.Background()).Install.State == "done"
	}, time.Second, 10*time.Millisecond)
	require.Equal(t, "wait-engine", svc.ASRStatus(context.Background()).Install.Stage)
}

// 安装失败时状态为 failed 并带上原因，方便前端直接展示。
func TestWorkbenchMeetingInstallStateFailure(t *testing.T) {
	svc := meetingrecording.NewService(nil, nil, nil, nil, config.MeetingRecordingConfig{}).
		WithSidecar(&stubSidecarStarter{err: errors.New("拉取镜像超时")})
	require.NoError(t, svc.StartASRSidecar(context.Background()))

	require.Eventually(t, func() bool {
		return svc.ASRStatus(context.Background()).Install.State == "failed"
	}, time.Second, 10*time.Millisecond)
	require.Equal(t, "拉取镜像超时", svc.ASRStatus(context.Background()).Install.Error)
}

// 停止：无启动器返回 501；注入后 200 且只触发一次。
func TestWorkbenchMeetingStopASRSidecar(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const path = "/api/v1/workbench/meeting-recordings/asr-sidecar/stop"
	newRouter := func(svc *meetingrecording.Service) *gin.Engine {
		r := gin.New()
		r.POST(path, NewWorkbenchMeetingHandler(svc).StopASRSidecar)
		return r
	}
	post := func(r *gin.Engine) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
		return w
	}

	bare := meetingrecording.NewService(nil, nil, nil, nil, config.MeetingRecordingConfig{})
	require.Equal(t, http.StatusNotImplemented, post(newRouter(bare)).Code)

	stub := &stubSidecarStarter{}
	svc := meetingrecording.NewService(nil, nil, nil, nil, config.MeetingRecordingConfig{}).
		WithSidecar(stub)
	require.Equal(t, http.StatusOK, post(newRouter(svc)).Code)
	require.Equal(t, 1, stub.stops)
}

// 停止后安装状态回到 idle，避免前端继续展示「安装失败」的旧结果。
func TestWorkbenchMeetingStopResetsInstallState(t *testing.T) {
	svc := meetingrecording.NewService(nil, nil, nil, nil, config.MeetingRecordingConfig{}).
		WithSidecar(&stubSidecarStarter{})
	require.NoError(t, svc.StartASRSidecar(context.Background()))
	require.Eventually(t, func() bool {
		return svc.ASRStatus(context.Background()).Install.State == "done"
	}, time.Second, 10*time.Millisecond)

	require.NoError(t, svc.StopASRSidecar(context.Background()))
	require.Equal(t, "idle", svc.ASRStatus(context.Background()).Install.State)
}
