// Package asrsupervisor 提供「按需启动本机 ASR sidecar 容器」的能力。
//
// 只认一个固定容器名：接口没有任何任意容器参数，避免把 Docker 控制权暴露成
// 通用能力。运行在 compose 里的 app 容器通过 DOCKER_HOST（dockersock relay）
// 访问本机 daemon；没有挂载 socket 的部署会在调用时返回错误，前端退回「复制命令」。
package asrsupervisor

import (
	"context"
	"fmt"
	"os"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"
)

// DefaultContainer 是 docker-compose 里 ASR sidecar 的容器名。
const DefaultContainer = "WeKnora-asr"

// Supervisor 是固定容器的启动器；client 建好即返回，连接是懒建立的。
type Supervisor struct {
	api       *client.Client
	container string
}

// New 按 DOCKER_HOST（为空则用本机默认 socket）构造启动器。
func New(container string) (*Supervisor, error) {
	name := strings.TrimSpace(container)
	if name == "" {
		name = DefaultContainer
	}
	var opts []client.Opt
	if host := strings.TrimSpace(os.Getenv("DOCKER_HOST")); host != "" {
		opts = append(opts, client.WithHost(host))
	}
	api, err := client.New(opts...)
	if err != nil {
		return nil, fmt.Errorf("asr supervisor: %w", err)
	}
	return &Supervisor{api: api, container: name}, nil
}

// StartASRSidecar 启动 sidecar。已在运行视为成功（幂等），暂停中的先恢复。
//
// 只负责把容器拉起来：模型加载与端口就绪由调用方轮询 /health 判断。
// 容器从未创建过（compose 的 meetings profile 没跑过）时无法一键创建——
// 那需要完整的 compose 配置，这里只给出可执行的手动命令。
func (s *Supervisor) StartASRSidecar(ctx context.Context) error {
	inspected, err := s.api.ContainerInspect(ctx, s.container, client.ContainerInspectOptions{})
	if err != nil {
		if cerrdefs.IsNotFound(err) {
			return fmt.Errorf(
				"ASR 容器 %s 尚未创建，请先在仓库根目录执行 docker compose --profile meetings up -d asr-sidecar",
				s.container)
		}
		return fmt.Errorf("查询 ASR 容器失败：%w", err)
	}
	state := inspected.Container.State
	if state != nil && state.Running {
		return nil
	}
	if state != nil && strings.EqualFold(string(state.Status), "paused") {
		if _, err := s.api.ContainerUnpause(ctx, inspected.Container.ID, client.ContainerUnpauseOptions{}); err != nil {
			return fmt.Errorf("恢复 ASR 容器失败：%w", err)
		}
		return nil
	}
	if _, err := s.api.ContainerStart(ctx, inspected.Container.ID, client.ContainerStartOptions{}); err != nil {
		return fmt.Errorf("启动 ASR 容器失败：%w", err)
	}
	return nil
}
