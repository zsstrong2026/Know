package types

import "time"

// IMContextToken 是 IM 平台下发给某个用户会话的上下文令牌（当前用于微信 iLink）。
//
// iLink 协议要求 sendmessage 带回最近一条入站消息的 context_token：纯回复用入站的
// token，主动推送则要先把 token 持久化下来再带回，否则返回 ret=-2 prepare failed。
// 以 (租户, 平台, 渠道, IM 用户) 为唯一键，每次入站消息覆盖为最新 token。
type IMContextToken struct {
	TenantID     uint64    `gorm:"primaryKey;not null"`
	Platform     string    `gorm:"type:varchar(20);primaryKey;not null"`
	ChannelID    string    `gorm:"type:varchar(36);primaryKey;not null;default:''"`
	IMUserID     string    `gorm:"type:varchar(128);primaryKey;not null"`
	ContextToken string    `gorm:"type:text;not null;default:''"`
	UpdatedAt    time.Time `gorm:"not null"`
}

func (IMContextToken) TableName() string { return "im_context_tokens" }
