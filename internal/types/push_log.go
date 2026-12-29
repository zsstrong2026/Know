package types

import (
	"context"
	"time"
)

// 主动推送审计类型。放在 types 包以避免 im ← repository 的循环依赖：
// push 服务（im）产出，仓储（repository）落库，两边都只依赖 types。
//
// PushKind 的取值与 im.PushKind 同名（reminder/progress/approval）；此处用字符串
// 收口，避免 types 反向依赖 im。

// 推送结果枚举。
const (
	PushOutcomeSent         = "sent"
	PushOutcomeQuietHours   = "quiet_hours"
	PushOutcomeDailyLimit   = "daily_limit"
	PushOutcomeUnbound      = "unbound"
	PushOutcomeNoChannel    = "no_channel"
	PushOutcomeTokenExpired = "token_expired"
	// PushOutcomeSessionExpired 表示微信 iLink 会话上下文已过期（ret=-2 prepare failed）：
	// 机器人凭证本身没失效，需要用户在微信里给助手发一条消息刷新 context_token。
	PushOutcomeSessionExpired = "session_expired"
	PushOutcomeEmptyText      = "empty_text"
	PushOutcomeSendError    = "send_error"
	// PushOutcomeDuplicate 表示同一条推送在幂等窗口内已经发过，本次被跳过。
	PushOutcomeDuplicate = "duplicate"
)

// PushRef 标识消息来源，审计页据此回溯到具体业务对象。
type PushRef struct {
	SourceType string // todo_mirror / todo_candidate / sop_run / briefing / ""
	SourceID   string
}

// PushLogEntry 是一条审计记录。
type PushLogEntry struct {
	ID       string
	TenantID uint64
	OwnerID  string
	Platform string
	IMUserID string
	// ChannelID 实际发送所用的 IM 渠道 id（按绑定渠道精确路由时记录，便于排查走错机器人）。
	ChannelID string
	Kind      string
	Outcome   string
	Detail    string
	Text      string
	Ref       PushRef
	CreatedAt time.Time
}

// PushLogWriter 是审计写入的窄接口（参数用 string 化的 kind/outcome）。
// 实现必须自身吞掉错误：审计不该成为推送失败的原因。
type PushLogWriter interface {
	WritePushLog(ctx context.Context, e PushLogEntry)
}
