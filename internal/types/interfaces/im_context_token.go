package interfaces

import "context"

// IMContextTokenStore 读写 IM 上下文令牌（微信 iLink 的 context_token）。
//
// 入站消息到达时保存，主动推送时按 (租户, 平台, 渠道, IM 用户) 读取；
// 历史记录未写渠道时读取侧会回落该用户最新一条 token。
type IMContextTokenStore interface {
	SaveContextToken(ctx context.Context, tenantID uint64, platform, channelID, imUserID, token string) error
	FindContextToken(ctx context.Context, tenantID uint64, platform, channelID, imUserID string) (string, error)
}
