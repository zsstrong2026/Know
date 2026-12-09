package im

import (
	"context"
	"fmt"
	"strings"
)

// bindPrefix / unbindPrefix are plain-text commands (no leading slash).
const (
	bindPrefix   = "绑定"
	unbindPrefix = "解绑"
)

// handleBindingText intercepts `绑定 <code>`（或直接发送验证码）与 `解绑`，在进入问答链路前处理。
// Returns (handled=true, reply) when the message is a binding command.
func (s *Service) handleBindingText(ctx context.Context, msg *IncomingMessage, channel *IMChannel) (bool, string) {
	text := strings.TrimSpace(msg.Content)
	// 兼容「只发送验证码」：用户从网页复制时经常漏掉「绑定」前缀
	isBareCode := s.binding != nil && s.binding.IsCodeFormat(text)
	if strings.HasPrefix(text, bindPrefix) || isBareCode {
		if s.binding == nil {
			return true, "绑定功能未启用。"
		}
		code := strings.TrimSpace(strings.TrimPrefix(text, bindPrefix))
		res, err := s.binding.Consume(ctx, channel.TenantID, string(msg.Platform), msg.UserID, channel.ID, code)
		if err != nil {
			return true, "绑定失败，请稍后再试。"
		}
		return true, bindingConsumeReply(res)
	}
	if strings.EqualFold(text, unbindPrefix) || strings.EqualFold(text, unbindPrefix+"当前微信") {
		if s.binding == nil {
			return true, "绑定功能未启用。"
		}
		ok, err := s.binding.UnbindByIM(ctx, channel.TenantID, string(msg.Platform), msg.UserID)
		if err != nil {
			return true, "解绑失败，请稍后再试。"
		}
		if ok {
			return true, "✅ 已解绑当前微信。"
		}
		return true, "当前微信尚未绑定。"
	}
	return false, ""
}

// bindingConsumeReply maps a code redemption result to the user-facing reply.
func bindingConsumeReply(res ConsumeResult) string {
	switch res.Reason {
	case ConsumeOK:
		return fmt.Sprintf("✅ 绑定成功，欢迎 %s。", res.Display)
	case ConsumeExpired:
		return "绑定码已过期，请在网页重新生成。"
	case ConsumeConsumed:
		return "绑定码已被使用，请重新生成。"
	case ConsumeTooMany:
		return "尝试次数过多，请在网页重新生成绑定码。"
	default:
		return "绑定码无效。"
	}
}
