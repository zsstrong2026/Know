package hosttts

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestClientStatusAndControl(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/status":
			_, _ = w.Write([]byte(`{"ok":true,"engines":{"gpt_sovits":{"running":false,"starting":true,"installed":false}}}`))
		default:
			_, _ = w.Write([]byte(`{"ok":true,"state":"starting"}`))
		}
	}))
	defer server.Close()

	client := NewClient(server.URL, "")
	status, err := client.Status(context.Background())
	require.NoError(t, err)
	require.False(t, status.Running)
	require.True(t, status.Starting)
	require.NotNil(t, status.Installed)
	require.False(t, *status.Installed)

	require.NoError(t, client.Start(context.Background()))
	require.NoError(t, client.Stop(context.Background()))
	require.Equal(t, []string{
		"/status",
		"/engines/gpt_sovits/start",
		"/engines/gpt_sovits/stop",
	}, paths)
}

func TestClientReportsSupervisorFailure(t *testing.T) {
	// 控制器返回 ok=false（例如未找到 GPT-SoVITS 目录）时，把错误文案透传出去
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":false,"error":"未找到目录 D:\\GPT-SoVITS"}`))
	}))
	defer server.Close()

	client := NewClient(server.URL, "")
	err := client.Start(context.Background())
	require.Error(t, err)
	require.Contains(t, err.Error(), "未找到目录")
}
