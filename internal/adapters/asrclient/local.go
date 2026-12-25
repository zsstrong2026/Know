package asrclient

import "context"

// Local 包装可选的 sidecar 客户端：sidecar 未启用（ASR_SIDECAR_ENABLED=false 或
// 地址为空）时内部为 nil，但对象本身始终非 nil，便于作为依赖注入到 handler。
// 未启用时所有方法都返回 ErrUnavailable，调用方据此降级。
type Local struct {
	c *Client
}

// NewLocal 用可选的 Client 构造包装；c 可以为 nil。
func NewLocal(c *Client) *Local {
	return &Local{c: c}
}

// Enabled 返回 sidecar 是否已配置。
func (l *Local) Enabled() bool {
	return l != nil && l.c != nil
}

// Health 查询 sidecar 健康状态；未启用时返回 ErrUnavailable。
func (l *Local) Health(ctx context.Context) (*Health, error) {
	if !l.Enabled() {
		return nil, ErrUnavailable
	}
	return l.c.Health(ctx)
}

// Transcribe 上传音频并转写；未启用时返回 ErrUnavailable。
func (l *Local) Transcribe(ctx context.Context, req TranscribeRequest) (*TranscribeResult, error) {
	if !l.Enabled() {
		return nil, ErrUnavailable
	}
	return l.c.Transcribe(ctx, req)
}
