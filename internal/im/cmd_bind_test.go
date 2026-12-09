package im

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// seedCode puts a binding-code row in the given state directly into the fake
// repo's hash-keyed map, so the reply branch for that state is reachable.
// Consume looks rows up by hashCode(tenant, plaintext), which is unexported but
// callable from this same-package test.
func seedCode(repo *fakeBindingRepo, tenantID uint64, plaintext string, mutate func(*types.IMBindingCode)) {
	c := &types.IMBindingCode{
		ID:        "code-" + plaintext,
		CodeHash:  hashCode(tenantID, plaintext),
		TenantID:  tenantID,
		UserID:    "user-a",
		ExpiresAt: time.Now().Add(time.Hour),
		CreatedAt: time.Now(),
	}
	if mutate != nil {
		mutate(c)
	}
	repo.codes[c.CodeHash] = c
}

func TestHandleBindingTextBindsAndUnbinds(t *testing.T) {
	svc, _ := newBinding(t, true)
	s := &Service{binding: svc}
	channel := &IMChannel{ID: "ch-1", TenantID: 1}
	msg := &IncomingMessage{Platform: PlatformWeChat, UserID: "wx-1", Content: ""}

	code, _, err := svc.GenerateCode(context.Background(), 1, "user-a")
	require.NoError(t, err)

	msg.Content = "绑定 " + code
	handled, reply := s.handleBindingText(context.Background(), msg, channel)
	require.True(t, handled)
	require.Contains(t, reply, "绑定成功")

	msg.Content = "解绑"
	handled, reply = s.handleBindingText(context.Background(), msg, channel)
	require.True(t, handled)
	require.Contains(t, reply, "已解绑")
}

func TestHandleBindingTextAcceptsBareCode(t *testing.T) {
	svc, _ := newBinding(t, true)
	s := &Service{binding: svc}
	channel := &IMChannel{ID: "ch-1", TenantID: 1}

	code, _, err := svc.GenerateCode(context.Background(), 1, "user-a")
	require.NoError(t, err)

	// 只发送验证码本身（漏掉「绑定」前缀）也应完成绑定
	handled, reply := s.handleBindingText(context.Background(),
		&IncomingMessage{Platform: PlatformWeChat, UserID: "wx-1", Content: code}, channel)
	require.True(t, handled)
	require.Contains(t, reply, "绑定成功")
}

func TestHandleBindingTextIgnoresDigitsWhenBindingDisabled(t *testing.T) {
	// 绑定服务未启用时，纯数字消息不应被拦截，仍走正常问答
	s := &Service{}
	handled, _ := s.handleBindingText(context.Background(),
		&IncomingMessage{Platform: PlatformWeChat, UserID: "wx-1", Content: "123456"},
		&IMChannel{ID: "ch-1", TenantID: 1})
	require.False(t, handled)
}

func TestHandleBindingTextIgnoresNormalMessage(t *testing.T) {
	s := &Service{}
	handled, _ := s.handleBindingText(context.Background(),
		&IncomingMessage{Content: "今天天气如何"}, &IMChannel{TenantID: 1})
	require.False(t, handled)
}

func TestHandleBindingTextReplyBranches(t *testing.T) {
	past := time.Now().Add(-time.Minute)
	consumedAt := time.Now().Add(-time.Minute)

	tests := []struct {
		name    string
		mutate  func(*fakeBindingRepo)
		content string
		want    string
	}{
		{
			name: "expired",
			mutate: func(r *fakeBindingRepo) {
				seedCode(r, 1, "123456", func(c *types.IMBindingCode) { c.ExpiresAt = past })
			},
			content: "绑定 123456",
			want:    "绑定码已过期，请在网页重新生成。",
		},
		{
			name: "consumed",
			mutate: func(r *fakeBindingRepo) {
				seedCode(r, 1, "123456", func(c *types.IMBindingCode) { c.ConsumedAt = &consumedAt })
			},
			content: "绑定 123456",
			want:    "绑定码已被使用，请重新生成。",
		},
		{
			name:    "too_many_attempts",
			mutate:  func(r *fakeBindingRepo) { seedCode(r, 1, "123456", func(c *types.IMBindingCode) { c.Attempts = 5 }) },
			content: "绑定 123456",
			want:    "尝试次数过多，请在网页重新生成绑定码。",
		},
		{
			name:    "invalid_code",
			mutate:  func(r *fakeBindingRepo) { seedCode(r, 1, "654321", nil) },
			content: "绑定 123456",
			want:    "绑定码无效。",
		},
		{
			name:    "unbind_when_not_bound",
			mutate:  func(r *fakeBindingRepo) {},
			content: "解绑",
			want:    "当前微信尚未绑定。",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, repo := newBinding(t, true)
			tt.mutate(repo)
			s := &Service{binding: svc}
			msg := &IncomingMessage{Platform: PlatformWeChat, UserID: "wx-1", Content: tt.content}
			handled, reply := s.handleBindingText(context.Background(), msg, &IMChannel{ID: "ch-1", TenantID: 1})
			require.True(t, handled)
			require.Equal(t, tt.want, reply)
		})
	}
}

func TestHandleBindingTextNilService(t *testing.T) {
	s := &Service{binding: nil}
	for _, content := range []string{"绑定 123456", "解绑"} {
		handled, reply := s.handleBindingText(context.Background(),
			&IncomingMessage{Platform: PlatformWeChat, UserID: "wx-1", Content: content},
			&IMChannel{ID: "ch-1", TenantID: 1})
		require.True(t, handled, content)
		require.Equal(t, "绑定功能未启用。", reply, content)
	}
}
