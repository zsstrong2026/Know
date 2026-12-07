package im

import (
	"context"
	"errors"
	"strings"

	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ErrWeChatTokenExpired reports that the platform rejected a proactive push
// because the bot credential is no longer valid (WeChat errcode -14, or a
// "session timeout" response). Callers surface this to an administrator
// instead of retrying: only re-issuing the credential helps.
var ErrWeChatTokenExpired = errors.New("im push: bot token expired")

// channelsLoader is the narrow slice of *im.Service that PushService needs:
// resolve a live adapter for one (tenant, platform) pair. Keeping it narrow lets
// scheduled pushers (reminders, SOP progress) depend on this package without
// dragging in channel IDs or the full service surface.
type channelsLoader interface {
	ChannelAdapter(ctx context.Context, tenantID uint64, platform string) (Adapter, bool)
}

// PushService sends proactive messages from the server to an IM user, outside
// any inbound conversation. It is shared by reminders and later SOP progress
// notifications.
//
// Every push is gated on an active account binding: an IM user who never bound
// a WeKnora account has no inbox to push into, so PushText is a silent no-op
// rather than an error. The same applies when no channel for that
// (tenant, platform) is running on this instance — a scheduled job on any
// replica must not fail just because another replica owns the long connection.
type PushService struct {
	bindings interfaces.IMBindingRepository
	channels channelsLoader
}

// NewPushService builds the push bridge. Both arguments are required for any
// message to be delivered.
func NewPushService(bindings interfaces.IMBindingRepository, channels channelsLoader) *PushService {
	return &PushService{bindings: bindings, channels: channels}
}

// PushText sends a proactive text to a bound IM user. Returns nil when the user
// has no active binding or no channel adapter is available (nothing to do, not a
// failure). A platform-level token expiry is folded into ErrWeChatTokenExpired
// so scheduling callers can stop retrying and alert an operator.
func (s *PushService) PushText(ctx context.Context, tenantID uint64, platform, imUserID, text string) error {
	if s == nil || s.bindings == nil || s.channels == nil {
		return nil
	}
	binding, err := s.bindings.FindActiveBinding(ctx, tenantID, platform, imUserID)
	if err != nil {
		return err
	}
	if binding == nil {
		// Unbound user: no inbox, nothing to deliver.
		return nil
	}
	adapter, ok := s.channels.ChannelAdapter(ctx, tenantID, platform)
	if !ok || adapter == nil {
		// No live channel on this instance; another replica may own it or the
		// channel may be stopped. Not an error for a scheduled push.
		return nil
	}
	incoming := &IncomingMessage{Platform: Platform(platform), UserID: imUserID}
	if err := adapter.SendReply(ctx, incoming, &ReplyMessage{Content: text, IsFinal: true}); err != nil {
		if isExpiredCredentialError(err) {
			return ErrWeChatTokenExpired
		}
		return err
	}
	return nil
}

// isExpiredCredentialError recognises platform responses that mean the bot
// credential died rather than the push being transiently undeliverable.
func isExpiredCredentialError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "session timeout") || strings.Contains(msg, "-14")
}
