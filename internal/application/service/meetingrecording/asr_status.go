package meetingrecording

import (
	"context"
	"errors"
)

// ErrASRSidecarUnsupported 表示当前部署没有容器控制能力（未挂载 docker socket）。
var ErrASRSidecarUnsupported = errors.New(
	"当前部署不支持一键启动语音转写，请手动执行 docker compose --profile meetings up -d asr-sidecar")

// SidecarStarter 按需启动 ASR sidecar 容器。由 adapters 层实现，
// 只允许启动一个固定容器，不接受任意容器参数。
type SidecarStarter interface {
	StartASRSidecar(ctx context.Context) error
}

// WithSidecar 注入按需启动器；不注入时一键启动返回 ErrASRSidecarUnsupported。
func (s *Service) WithSidecar(starter SidecarStarter) *Service {
	s.sidecar = starter
	return s
}

// StartASRSidecar 触发一次按需启动；容器已在运行视为成功。
func (s *Service) StartASRSidecar(ctx context.Context) error {
	if s == nil || s.sidecar == nil {
		return ErrASRSidecarUnsupported
	}
	return s.sidecar.StartASRSidecar(ctx)
}

// ASRStatus 是语音转写 sidecar 的可用状态快照（只读探测，前端据此提示启动）。
type ASRStatus struct {
	// Enabled 表示这次部署是否启用了 ASR（ASR_SIDECAR_ENABLED 且地址非空）。
	Enabled bool `json:"enabled"`
	// Available 表示此刻能否真正转写：健康检查通过且模型已加载。
	Available bool `json:"available"`
}

// ASRStatus 探测 sidecar 健康状态。
//
// client 为 nil 说明部署层关闭了转写，此时不发任何请求，直接返回 Enabled=false。
// 健康检查的口径与转写一致（Health 对「端口不通」和「模型未加载」都返回错误），
// 因此 Available=false 就表示现在不能转写。
//
// 超时由调用方控制：HTTP handler 会传 3 秒的 ctx，避免沿用转写那 900 秒超时。
func (s *Service) ASRStatus(ctx context.Context) ASRStatus {
	status := ASRStatus{Enabled: s != nil && s.client != nil}
	if !status.Enabled {
		return status
	}
	if _, err := s.client.Health(ctx); err == nil {
		status.Available = true
	}
	return status
}
