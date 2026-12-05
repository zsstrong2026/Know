package im

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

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

func TestHandleBindingTextIgnoresNormalMessage(t *testing.T) {
	s := &Service{}
	handled, _ := s.handleBindingText(context.Background(),
		&IncomingMessage{Content: "今天天气如何"}, &IMChannel{TenantID: 1})
	require.False(t, handled)
}
