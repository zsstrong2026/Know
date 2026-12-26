// Package asrsupervisor 提供「按需安装并启动本机 ASR sidecar 容器」的能力。
//
// 只认一个固定容器名：接口没有任何任意容器参数，避免把 Docker 控制权暴露成
// 通用能力。运行在 compose 里的 app 容器通过 DOCKER_HOST（dockersock relay）
// 访问本机 daemon；没有挂载 socket 的部署会在调用时返回错误，前端退回「复制命令」。
//
// 新设备 clone 后只跑 `docker compose up -d` 时，asr-sidecar 属于 meetings
// profile，既没有镜像也没有容器。因此这里除了「启动已存在的容器」，还会按
// compose 的口径补齐镜像、模型卷与容器，让「一键安装」真的能装出可用服务。
package asrsupervisor

import (
	"context"
	"fmt"
	"os"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// DefaultContainer 是 docker-compose 里 ASR sidecar 的容器名。
const DefaultContainer = "WeKnora-asr"

// DefaultImage 是 docker-compose 里 ASR sidecar 的镜像（WEKNORA_VERSION 为空时用 latest）。
const DefaultImage = "wechatopenai/weknora-asr:latest"

// 容器内 sidecar 的 DNS 别名：app 的 ASR_SIDECAR_ADDR 默认是 asr-sidecar:9000，
// 而容器名是 WeKnora-asr，只有加上别名才能被这个名字解析到。
const serviceAlias = "asr-sidecar"

// Stage 是安装流程的阶段标识，前端据此渲染进度清单。
type Stage string

const (
	// StageCheck 检查现有容器。
	StageCheck Stage = "check"
	// StagePullImage 拉取镜像（首次约 3.9GB）。
	StagePullImage Stage = "pull-image"
	// StageCreateContainer 创建模型卷与容器。
	StageCreateContainer Stage = "create-container"
	// StageStartContainer 启动容器。
	StageStartContainer Stage = "start-container"
	// StageWaitEngine 等待模型下载与引擎加载（由调用方探测，这里只做标记）。
	StageWaitEngine Stage = "wait-engine"
	// StageReady 容器已在运行（引擎是否就绪由调用方继续探测）。
	StageReady Stage = "ready"
)

// Progress 是一次阶段上报。
type Progress struct {
	Stage Stage
	// Detail 是可展示的细节（镜像名、容器名等），没有则为空。
	Detail string
}

// Supervisor 是固定容器的安装器；client 建好即返回，连接是懒建立的。
type Supervisor struct {
	api       *client.Client
	container string
}

// New 按 DOCKER_HOST（为空则用本机默认 socket）构造安装器。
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

// InstallASRSidecar 确保 sidecar 容器存在并已启动。
//
// 顺序：容器已在运行直接返回；容器存在则启动（暂停中的先恢复）；
// 容器不存在才拉镜像、建模型卷、建容器，最后启动。
// 模型加载与端口就绪由调用方轮询 /health 判断，这里不做等待。
func (s *Supervisor) InstallASRSidecar(ctx context.Context, report func(Progress)) error {
	notify(report, StageCheck, "")

	exists, err := s.ensureStarted(ctx)
	if err != nil {
		return err
	}
	if exists {
		notify(report, StageReady, "")
		return nil
	}

	image := imageName()
	notify(report, StagePullImage, image)
	if err := s.ensureImage(ctx, image); err != nil {
		return err
	}

	notify(report, StageCreateContainer, s.container)
	volume, err := s.ensureModelsVolume(ctx)
	if err != nil {
		return err
	}
	netName, err := s.resolveNetwork(ctx)
	if err != nil {
		return err
	}
	id, err := s.createContainer(ctx, image, volume, netName)
	if err != nil {
		return err
	}

	notify(report, StageStartContainer, "")
	if _, err := s.api.ContainerStart(ctx, id, client.ContainerStartOptions{}); err != nil {
		return fmt.Errorf("启动 ASR 容器失败：%w", err)
	}
	return nil
}

// StopASRSidecar 停止 sidecar 容器，但保留容器、镜像与模型卷。
//
// 关闭「重启策略」是这步的关键：若容器仍带自动重启策略，只调 ContainerStop
// 的话，Docker 服务一旦重启它就会自己回来，用户会以为开关失效。因此先确保
// 策略为 no 再停；下次手动启动时也保持 no，确保开机默认不启动。
//
// 容器从未创建过时视为已经是「关闭」状态，直接成功。
func (s *Supervisor) StopASRSidecar(ctx context.Context) error {
	inspected, err := s.api.ContainerInspect(ctx, s.container, client.ContainerInspectOptions{})
	if err != nil {
		if cerrdefs.IsNotFound(err) {
			return nil
		}
		return fmt.Errorf("查询 ASR 容器失败：%w", err)
	}

	if err := s.setRestartPolicy(ctx, inspected.Container.ID, container.RestartPolicyDisabled); err != nil {
		return err
	}
	// 先改策略再停：反过来的话，停止与改策略之间若 Docker 重启，
	// 容器仍会被 unless-stopped 拉起来。
	if err := s.stopContainer(ctx, inspected.Container.ID); err != nil {
		return err
	}
	return nil
}

// Installed 报告容器是否已创建（运行中或已停止都算已安装）。
//
// 前端用它区分「从没装过」（引导拉镜像）与「装过但被关闭」（只显示启动按钮）。
func (s *Supervisor) Installed(ctx context.Context) (bool, error) {
	if _, err := s.api.ContainerInspect(ctx, s.container, client.ContainerInspectOptions{}); err != nil {
		if cerrdefs.IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("查询 ASR 容器失败：%w", err)
	}
	return true, nil
}

// stopContainer 优雅停止；已经停止的容器直接视为成功。
func (s *Supervisor) stopContainer(ctx context.Context, id string) error {
	// 10 秒优雅退出：sidecar 是 uvicorn，正常收尾足够，超时才 SIGKILL。
	timeout := 10
	if _, err := s.api.ContainerStop(ctx, id, client.ContainerStopOptions{Timeout: &timeout}); err != nil {
		if cerrdefs.IsNotFound(err) {
			return nil
		}
		return fmt.Errorf("停止 ASR 容器失败：%w", err)
	}
	return nil
}

// setRestartPolicy 修改容器重启策略。
func (s *Supervisor) setRestartPolicy(
	ctx context.Context, id string, policy container.RestartPolicyMode,
) error {
	if _, err := s.api.ContainerUpdate(ctx, id, client.ContainerUpdateOptions{
		RestartPolicy: &container.RestartPolicy{Name: policy},
	}); err != nil {
		return fmt.Errorf("设置 ASR 容器重启策略失败：%w", err)
	}
	return nil
}

// ensureStarted 处理「容器已存在」的分支，返回是否已存在。
func (s *Supervisor) ensureStarted(ctx context.Context) (bool, error) {
	inspected, err := s.api.ContainerInspect(ctx, s.container, client.ContainerInspectOptions{})
	if err != nil {
		if cerrdefs.IsNotFound(err) {
			return false, nil
		}
		return false, fmt.Errorf("查询 ASR 容器失败：%w", err)
	}
	state := inspected.Container.State
	if state != nil && state.Running {
		return true, nil
	}
	if state != nil && strings.EqualFold(string(state.Status), "paused") {
		if _, err := s.api.ContainerUnpause(ctx, inspected.Container.ID, client.ContainerUnpauseOptions{}); err != nil {
			return false, fmt.Errorf("恢复 ASR 容器失败：%w", err)
		}
		return true, nil
	}
	// 必须用 no（禁用自动重启）：Docker Desktop 在守护进程重启（开机）时会把
	// on-failure 的容器一并拉起，违背「开机默认不启动约 4GB 模型服务」的约定。
	if err := s.setRestartPolicy(ctx, inspected.Container.ID, container.RestartPolicyDisabled); err != nil {
		return false, err
	}
	if _, err := s.api.ContainerStart(ctx, inspected.Container.ID, client.ContainerStartOptions{}); err != nil {
		return false, fmt.Errorf("启动 ASR 容器失败：%w", err)
	}
	return true, nil
}

// ensureImage 镜像缺失时拉取。已存在直接复用，避免每次安装都打 registry。
func (s *Supervisor) ensureImage(ctx context.Context, image string) error {
	if _, err := s.api.ImageInspect(ctx, image); err == nil {
		return nil
	}
	body, err := s.api.ImagePull(ctx, image, client.ImagePullOptions{})
	if err != nil {
		return fmt.Errorf("拉取 ASR 镜像 %s 失败：%w", image, err)
	}
	// Wait 会消费完整个流并关闭连接；只等它完成，不解析逐层进度。
	if err := body.Wait(ctx); err != nil {
		return fmt.Errorf("拉取 ASR 镜像 %s 失败：%w", image, err)
	}
	return nil
}

// ensureModelsVolume 返回模型权重卷名：优先复用已有的 asr-models 卷，
// 否则按 compose 的命名规则（<project>_asr-models）新建，保证后续
// `docker compose up` 仍能挂到同一份权重。
func (s *Supervisor) ensureModelsVolume(ctx context.Context) (string, error) {
	if name := strings.TrimSpace(os.Getenv("ASR_SIDECAR_MODELS_VOLUME")); name != "" {
		return s.ensureVolume(ctx, name)
	}

	listed, err := s.api.VolumeList(ctx, client.VolumeListOptions{})
	if err != nil {
		return "", fmt.Errorf("查询模型卷失败：%w", err)
	}
	preferred := s.projectName() + "_asr-models"
	for _, v := range listed.Items {
		if v.Name == preferred {
			return v.Name, nil
		}
	}
	// 本地二开可能把卷改名（如 wk-asr-models）：复用任何已存在的 asr-models 卷，
	// 避免重复下载几百 MB 权重。
	for _, v := range listed.Items {
		if strings.HasSuffix(v.Name, "asr-models") {
			return v.Name, nil
		}
	}
	return s.ensureVolume(ctx, preferred)
}

func (s *Supervisor) ensureVolume(ctx context.Context, name string) (string, error) {
	if _, err := s.api.VolumeInspect(ctx, name, client.VolumeInspectOptions{}); err == nil {
		return name, nil
	}
	created, err := s.api.VolumeCreate(ctx, client.VolumeCreateOptions{Name: name})
	if err != nil {
		return "", fmt.Errorf("创建模型卷 %s 失败：%w", name, err)
	}
	return created.Volume.Name, nil
}

// resolveNetwork 找出 app 自己所在的网络，sidecar 必须接入同一网络，
// 否则 app 无法用 asr-sidecar:9000 访问它。
func (s *Supervisor) resolveNetwork(ctx context.Context) (string, error) {
	if name := strings.TrimSpace(os.Getenv("ASR_SIDECAR_NETWORK")); name != "" {
		return name, nil
	}
	self, err := s.api.ContainerInspect(ctx, hostname(), client.ContainerInspectOptions{})
	if err == nil && self.Container.NetworkSettings != nil {
		for name := range self.Container.NetworkSettings.Networks {
			if strings.Contains(strings.ToLower(name), "weknora") {
				return name, nil
			}
		}
		for name := range self.Container.NetworkSettings.Networks {
			return name, nil
		}
	}
	// 拿不到自身容器信息时退到最后手段：按名字找 compose 网络。
	listed, listErr := s.api.NetworkList(ctx, client.NetworkListOptions{})
	if listErr == nil {
		for _, n := range listed.Items {
			if strings.Contains(strings.ToLower(n.Name), "weknora") {
				return n.Name, nil
			}
		}
	}
	return "", fmt.Errorf("无法确定应用所在网络，请设置环境变量 ASR_SIDECAR_NETWORK 后重试")
}

// createContainer 按 docker-compose.yml 里 asr-sidecar 的口径创建容器。
func (s *Supervisor) createContainer(
	ctx context.Context, image, volume, netName string,
) (string, error) {
	created, err := s.api.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: s.container,
		Config: &container.Config{
			Image: image,
			Env:   sidecarEnv(),
			// 显式给别名：app 的 ASR_SIDECAR_ADDR 用的是 asr-sidecar 而不是容器名。
			Labels: map[string]string{"org.weknora.asr": "managed"},
		},
		HostConfig: &container.HostConfig{
			Mounts: []mount.Mount{{
				Type:   mount.TypeVolume,
				Source: volume,
				Target: "/models",
			}},
			// 与 compose 的 restart: "no" 保持一致：不随 Docker 开机自启（on-failure
			// 在 Docker Desktop 开机时也会被拉起，不能用）。
			RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyDisabled},
			NetworkMode:   container.NetworkMode(netName),
		},
		NetworkingConfig: &network.NetworkingConfig{
			EndpointsConfig: map[string]*network.EndpointSettings{
				netName: {Aliases: []string{serviceAlias}},
			},
		},
	})
	if err != nil {
		if cerrdefs.IsConflict(err) {
			// 并发调用：另一个请求已建好同名容器，直接复用。
			if inspected, inspectErr := s.api.ContainerInspect(ctx, s.container, client.ContainerInspectOptions{}); inspectErr == nil {
				return inspected.Container.ID, nil
			}
		}
		return "", fmt.Errorf("创建 ASR 容器失败：%w", err)
	}
	return created.ID, nil
}

// projectName 读 app 容器上的 compose 标签，作为与 compose 一致的卷名前缀。
func (s *Supervisor) projectName() string {
	self, err := s.api.ContainerInspect(context.Background(), hostname(), client.ContainerInspectOptions{})
	if err != nil || self.Container.Config == nil {
		return "weknora"
	}
	if name := self.Container.Config.Labels["com.docker.compose.project"]; name != "" {
		return name
	}
	return "weknora"
}

// sidecarEnv 组装 sidecar 的环境变量，口径与 docker-compose.yml 的 asr-sidecar 一致。
//
// 只继承 ASR_* 这类真正描述推理参数的变量；MODELSCOPE_CACHE 必须固定为容器内
// 的 /models——宿主机上的同名变量是 app 自己的缓存路径，原样传进去会让权重
// 落到容器可写层，重建即丢，而 /models 卷永远是空的。
func sidecarEnv() []string {
	fixed := []string{"MODELSCOPE_CACHE=/models"}
	inheritable := []struct{ key, value string }{
		{"TZ", "Asia/Shanghai"},
		{"ASR_DEVICE", "auto"},
		{"ASR_SIDECAR_MODEL", "paraformer-zh"},
		{"ASR_MAX_CONCURRENCY", "1"},
		{"ASR_MAX_AUDIO_SECONDS", "2400"},
		{"ASR_ENABLE_SPEAKER", "true"},
		{"MODEL_SCOPE", ""},
		{"HF_ENDPOINT", ""},
	}
	env := make([]string, 0, len(fixed)+len(inheritable))
	env = append(env, fixed...)
	for _, item := range inheritable {
		value := item.value
		if configured := strings.TrimSpace(os.Getenv(item.key)); configured != "" {
			value = configured
		}
		env = append(env, item.key+"="+value)
	}
	return env
}

func imageName() string {
	if name := strings.TrimSpace(os.Getenv("ASR_SIDECAR_IMAGE")); name != "" {
		return name
	}
	return DefaultImage
}

// hostname 返回「自己」的容器标识，用于查自身网络与 compose 项目名。
//
// 容器里 HOSTNAME 就是容器短 ID（Docker 自动注入），比 os.Hostname() 更可靠：
// 后者在部分平台读的是宿主信息，查不到容器。
func hostname() string {
	if name := strings.TrimSpace(os.Getenv("HOSTNAME")); name != "" {
		return name
	}
	name, err := os.Hostname()
	if err != nil || strings.TrimSpace(name) == "" {
		return ""
	}
	return name
}

func notify(report func(Progress), stage Stage, detail string) {
	if report != nil {
		report(Progress{Stage: stage, Detail: detail})
	}
}
