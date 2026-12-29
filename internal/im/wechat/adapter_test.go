package wechat

import (
	"bytes"
	"context"
	"crypto/aes"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/im"
	secutils "github.com/Tencent/WeKnora/internal/utils"
)

// A WeChat attachment may be up to maxIMAttachmentBytes, which is larger than
// the callback-body cap. The encrypted download has to be bounded separately;
// otherwise a valid attachment between the two limits is rejected.
func TestDownloadFileAcceptsEncryptedAttachmentAboveCallbackCap(t *testing.T) {
	secutils.SetSSRFWhitelistFromRaw("127.0.0.1")
	t.Cleanup(func() { secutils.SetSSRFWhitelistFromRaw("") })

	const plaintextSize = 5 << 20
	plaintext := bytes.Repeat([]byte("a"), plaintextSize)
	key := []byte("0123456789abcdef")
	ciphertext := encryptAES128ECB(t, plaintext, key)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if _, err := w.Write(ciphertext); err != nil {
			t.Errorf("write ciphertext: %v", err)
		}
	}))
	t.Cleanup(server.Close)

	adapter := &Adapter{}
	reader, fileName, err := adapter.DownloadFile(context.Background(), &im.IncomingMessage{
		FileKey:  server.URL,
		FileName: "large.pdf",
		FileSize: plaintextSize,
		Extra:    map[string]string{"aes_key": base64.StdEncoding.EncodeToString(key)},
	})
	if err != nil {
		t.Fatalf("DownloadFile() = %v, want nil for a %d byte attachment", err, plaintextSize)
	}
	defer func() { _ = reader.Close() }()

	if fileName != "large.pdf" {
		t.Errorf("fileName = %q, want %q", fileName, "large.pdf")
	}
	got, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("ReadAll() = %v", err)
	}
	if !bytes.Equal(got, plaintext) {
		t.Errorf("decrypted attachment differs from the %d byte plaintext", plaintextSize)
	}
}

// iLink reports logical failures inside HTTP 200 bodies. An expired bot token
// arrives as {"errcode":-14,"errmsg":"session timeout"}; treating that as success
// made proactive pushes drop silently on token expiry.
func TestClassifyILinkBody(t *testing.T) {
	tests := []struct {
		name               string
		body               string
		wantErr            bool
		wantExpired        bool
		wantSessionExpired bool
	}{
		{
			name:        "errcode -14 means token expired",
			body:        `{"errcode":-14,"errmsg":"session timeout"}`,
			wantErr:     true,
			wantExpired: true,
		},
		{
			name:    "errcode 0 is success",
			body:    `{"errcode":0,"errmsg":"ok"}`,
			wantErr: false,
		},
		{
			name:    "empty body is success",
			body:    ``,
			wantErr: false,
		},
		{
			name:    "non-JSON body is success",
			body:    `ok`,
			wantErr: false,
		},
		{
			name:        "other errcode surfaces as error",
			body:        `{"errcode":-1,"errmsg":"invalid argument"}`,
			wantErr:     true,
			wantExpired: false,
		},
		{
			// iLink 发送失败时可能只返回 ret:-1，errcode 为 0；不能当作发送成功。
			name:        "ret -1 with errcode 0 surfaces as error",
			body:        `{"ret":-1,"errcode":0}`,
			wantErr:     true,
			wantExpired: false,
		},
		{
			name:        "ret -1 only surfaces as error",
			body:        `{"ret":-1}`,
			wantErr:     true,
			wantExpired: false,
		},
		{
			name:        "ret -14 means token expired",
			body:        `{"ret":-14,"errmsg":"session timeout"}`,
			wantErr:     true,
			wantExpired: true,
		},
		{
			name:    "ret 0 errcode 0 is success",
			body:    `{"ret":0,"errcode":0,"errmsg":"ok"}`,
			wantErr: false,
		},
		{
			// ret=-2 prepare failed 表示会话上下文过期，需要用户发消息刷新 context_token。
			name:               "ret -2 prepare failed means session expired",
			body:               `{"ret":-2,"errcode":0,"errmsg":"prepare failed"}`,
			wantErr:            true,
			wantSessionExpired: true,
		},
		{
			name:               "errmsg prepare failed means session expired",
			body:               `{"ret":0,"errcode":0,"errmsg":"prepare failed"}`,
			wantErr:            true,
			wantSessionExpired: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := classifyILinkBody("/ilink/bot/sendmessage", []byte(tt.body))
			if (err != nil) != tt.wantErr {
				t.Fatalf("classifyILinkBody(%q) = %v, wantErr=%v", tt.body, err, tt.wantErr)
			}
			if !tt.wantErr {
				return
			}

			msg := err.Error()
			if tt.wantSessionExpired {
				if !errors.Is(err, im.ErrWeChatSessionExpired) {
					t.Errorf("error %q must wrap im.ErrWeChatSessionExpired", msg)
				}
				if !strings.Contains(msg, "会话已过期") {
					t.Errorf("error %q must explain that the WeChat session expired", msg)
				}
				return
			}
			if tt.wantExpired {
				// im.isExpiredCredentialError matches these substrings.
				if !strings.Contains(msg, "session timeout") {
					t.Errorf("error %q must contain %q for token-expiry classification", msg, "session timeout")
				}
				if !strings.Contains(msg, "-14") {
					t.Errorf("error %q must contain %q for token-expiry classification", msg, "-14")
				}
				if !errors.Is(err, ErrTokenExpired) {
					t.Errorf("error %q must wrap ErrTokenExpired", msg)
				}
				return
			}
			if !strings.Contains(msg, "-1") {
				t.Errorf("error %q should report the non-zero errcode", msg)
			}
		})
	}
}

func encryptAES128ECB(t *testing.T, plaintext, key []byte) []byte {
	t.Helper()

	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("aes.NewCipher() = %v", err)
	}
	paddedSize := (len(plaintext)/block.BlockSize() + 1) * block.BlockSize()
	padded := make([]byte, paddedSize)
	copy(padded, plaintext)
	for i := len(plaintext); i < paddedSize; i++ {
		padded[i] = byte(paddedSize - len(plaintext))
	}

	ciphertext := make([]byte, paddedSize)
	for i := 0; i < paddedSize; i += block.BlockSize() {
		block.Encrypt(ciphertext[i:i+block.BlockSize()], padded[i:i+block.BlockSize()])
	}
	return ciphertext
}
