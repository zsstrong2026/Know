package hostsensevoice

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

// Start/Stop 分别打控制器的 start/stop 路径，并透传鉴权令牌。
func TestStarterCallsSupervisor(t *testing.T) {
	var paths, tokens []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		paths = append(paths, r.URL.Path)
		tokens = append(tokens, r.Header.Get("X-Engine-Supervisor-Token"))
		_, _ = w.Write([]byte(`{"ok":true,"state":"starting"}`))
	}))
	defer server.Close()

	s := New(server.URL, "secret")
	require.NoError(t, s.StartHostASR(context.Background()))
	require.NoError(t, s.StopHostASR(context.Background()))
	require.Equal(t, []string{"/engines/sensevoice/start", "/engines/sensevoice/stop"}, paths)
	require.Equal(t, []string{"secret", "secret"}, tokens)
}

// 控制器返回 ok=false 或非 200 时要把失败透出，供调用方记录日志。
func TestStarterPropagatesFailure(t *testing.T) {
	t.Run("ok=false", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{"ok":false,"error":"boom"}`))
		}))
		defer server.Close()
		err := New(server.URL, "").StartHostASR(context.Background())
		require.ErrorContains(t, err, "boom")
	})
	t.Run("non-200", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		defer server.Close()
		err := New(server.URL, "").StopHostASR(context.Background())
		require.ErrorContains(t, err, "404")
	})
	t.Run("unreachable", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		url := server.URL
		server.Close()
		err := New(url, "").StartHostASR(context.Background())
		require.ErrorContains(t, err, "不可达")
	})
}
