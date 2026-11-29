package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/adapters/asrclient"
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

// stubSidecarStarter 记录一键启动调用次数。
type stubSidecarStarter struct {
	err    error
	starts int
}

func (s *stubSidecarStarter) StartASRSidecar(context.Context) error {
	s.starts++
	return s.err
}

// 一键启动：没注入启动器返回 501（前端退回复制命令）；注入后返回 200 且只触发一次。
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
	require.Equal(t, http.StatusOK, post(newRouter(svc)).Code)
	require.Equal(t, 1, stub.starts)
}
