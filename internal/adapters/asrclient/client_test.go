package asrclient

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func writeTempWav(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "a.wav")
	if err := os.WriteFile(p, []byte("RIFF0000WAVE"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func addrOf(srv *httptest.Server) string {
	return strings.TrimPrefix(srv.URL, "http://")
}

func TestTranscribeSendsOffsetAndParsesSegments(t *testing.T) {
	var gotOffset string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/transcribe" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			t.Errorf("parse form: %v", err)
		}
		gotOffset = r.FormValue("offset_ms")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"text": "好。", "durationMs": 9000,
			"segments": []map[string]any{
				{"startMs": 1201240, "endMs": 1204680, "text": "好。", "speaker": "spk0"},
			},
			"speakers": []string{"spk0"},
		})
	}))
	defer srv.Close()

	c := New(Config{Addr: addrOf(srv), Timeout: 5 * time.Second})
	res, err := c.Transcribe(context.Background(), TranscribeRequest{
		FilePath: writeTempWav(t), FileName: "a.wav", MimeType: "audio/wav", OffsetMs: 1200000,
	})
	if err != nil {
		t.Fatalf("transcribe: %v", err)
	}
	if gotOffset != "1200000" {
		t.Fatalf("offset_ms = %q", gotOffset)
	}
	if len(res.Segments) != 1 || res.Segments[0].Speaker != "spk0" {
		t.Fatalf("segments = %+v", res.Segments)
	}
	// sidecar 的假响应里 startMs 已经是绝对时间（含 offset）。若客户端又叠加一次
	// offset_ms，这个断言会失败 —— 客户端必须原样透传。
	require.EqualValues(t, 1201240, res.Segments[0].StartMs)
}

func TestTranscribeSortsAndDropsBadSegments(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"text": "x", "durationMs": 9000,
			"segments": []map[string]any{
				{"startMs": 5000, "endMs": 6000, "text": "后", "speaker": "spk0"},
				{"startMs": 1000, "endMs": 2000, "text": "先", "speaker": "spk0"},
				{"startMs": 7000, "endMs": 7000, "text": "坏", "speaker": "spk0"},
			},
		})
	}))
	defer srv.Close()

	c := New(Config{Addr: addrOf(srv), Timeout: 5 * time.Second})
	res, err := c.Transcribe(context.Background(), TranscribeRequest{
		FilePath: writeTempWav(t), FileName: "a.wav", MimeType: "audio/wav",
	})
	if err != nil {
		t.Fatalf("transcribe: %v", err)
	}
	if len(res.Segments) != 2 {
		t.Fatalf("want 2 valid segments, got %d", len(res.Segments))
	}
	if res.Segments[0].Text != "先" {
		t.Fatalf("want sorted order, got %+v", res.Segments)
	}
}

func TestTranscribeMaps4xxToRejected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"code":"unsupported_format","message":"bad"}}`))
	}))
	defer srv.Close()

	c := New(Config{Addr: addrOf(srv), Timeout: 5 * time.Second})
	_, err := c.Transcribe(context.Background(), TranscribeRequest{FilePath: writeTempWav(t), FileName: "a.wav"})
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("want ErrRejected, got %v", err)
	}
	var rej *RejectedError
	if !errors.As(err, &rej) || rej.Code != "unsupported_format" {
		t.Fatalf("want code unsupported_format, got %+v", err)
	}
}

func TestHealthNotLoadedIsUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok","loaded":false}`))
	}))
	defer srv.Close()

	c := New(Config{Addr: addrOf(srv), Timeout: 2 * time.Second})
	if _, err := c.Health(context.Background()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
}

func TestTranscribeUnreachableIsUnavailable(t *testing.T) {
	c := New(Config{Addr: "127.0.0.1:1", Timeout: 300 * time.Millisecond})
	_, err := c.Transcribe(context.Background(), TranscribeRequest{
		FilePath: writeTempWav(t), FileName: "a.wav", MimeType: "audio/wav",
	})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
}

// 单次请求超时（这里是客户端自己的 Config.Timeout 到了）必须归 ErrUnavailable，
// 且**不能**被当成调用方取消 —— 否则任务队列会把一次超时记成「用户撤销」。
func TestTranscribeTimeoutIsUnavailableNotCallerCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 故意比客户端的 100ms 期限慢，让 per-request 超时先到。
		time.Sleep(600 * time.Millisecond)
		_, _ = w.Write([]byte(`{"text":"太晚了"}`))
	}))
	defer srv.Close()

	c := New(Config{Addr: addrOf(srv), Timeout: 100 * time.Millisecond})
	_, err := c.Transcribe(context.Background(), TranscribeRequest{
		FilePath: writeTempWav(t), FileName: "a.wav", MimeType: "audio/wav",
	})
	require.Error(t, err)
	require.True(t, errors.Is(err, ErrUnavailable), "timeout must be ErrUnavailable, got %v", err)
	require.False(t, errors.Is(err, context.Canceled), "timeout must not look like caller cancel, got %v", err)
}

// 调用方主动取消（任务被撤销）必须原样上抛 context.Canceled，且**不能**归
// ErrUnavailable —— 这不是 sidecar 故障，不该消耗重试预算。
func TestTranscribeCallerCancelIsCanceledNotUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 有限等待：handler 必须自己结束，否则 srv.Close() 会卡在活动连接上。
		select {
		case <-r.Context().Done():
		case <-time.After(500 * time.Millisecond):
		}
	}))
	defer srv.Close()

	c := New(Config{Addr: addrOf(srv), Timeout: 5 * time.Second})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	_, err := c.Transcribe(ctx, TranscribeRequest{
		FilePath: writeTempWav(t), FileName: "a.wav", MimeType: "audio/wav",
	})
	require.Error(t, err)
	require.True(t, errors.Is(err, context.Canceled), "cancel must surface context.Canceled, got %v", err)
	require.False(t, errors.Is(err, ErrUnavailable), "cancel must not be ErrUnavailable, got %v", err)
}

// 5xx 是引擎侧问题：可重试，因此与 4xx 的 ErrRejected 必须区分开。
func TestTranscribeMaps5xxToEngine(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"code":"engine_failed","message":"boom"}}`))
	}))
	defer srv.Close()

	c := New(Config{Addr: addrOf(srv), Timeout: 5 * time.Second})
	_, err := c.Transcribe(context.Background(), TranscribeRequest{
		FilePath: writeTempWav(t), FileName: "a.wav", MimeType: "audio/wav",
	})
	require.Error(t, err)
	require.True(t, errors.Is(err, ErrEngine), "5xx must be ErrEngine, got %v", err)
	require.False(t, errors.Is(err, ErrRejected), "5xx must not be ErrRejected, got %v", err)
	require.Contains(t, err.Error(), "engine_failed")
}

// 本地文件打不开时没有发出任何请求：仍归 ErrRejected（不重试），但必须带
// *RejectedError 与可判别 code，Task 12 才能拼出面向用户的提示。
func TestTranscribeLocalFileUnreadableIsRejectedWithCode(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		http.NotFound(w, r)
	}))
	defer srv.Close()

	c := New(Config{Addr: addrOf(srv), Timeout: 2 * time.Second})
	_, err := c.Transcribe(context.Background(), TranscribeRequest{
		FilePath: filepath.Join(t.TempDir(), "缺失.wav"), FileName: "a.wav", MimeType: "audio/wav",
	})
	require.Error(t, err)
	require.True(t, errors.Is(err, ErrRejected), "unreadable file must be ErrRejected, got %v", err)

	var rej *RejectedError
	require.True(t, errors.As(err, &rej), "must carry *RejectedError, got %T", err)
	require.Equal(t, "local_file_unreadable", rej.Code)
	require.NotEmpty(t, rej.Message)

	// 底层原因仍可判别，日志里能看出是权限还是文件不存在。
	require.True(t, errors.Is(err, fs.ErrNotExist), "underlying error must stay wrapped, got %v", err)
	require.Zero(t, calls, "no HTTP request should be made for an unreadable file")
}
