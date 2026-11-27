package asrclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
