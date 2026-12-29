package meetingrecording

import (
	"context"
	"errors"
	"fmt"

	"github.com/Tencent/WeKnora/internal/adapters/asrsupervisor"
	"github.com/Tencent/WeKnora/internal/logger"
)

// ErrASRSidecarUnsupported 表示当前部署没有容器控制能力（未挂载 docker socket）。
var ErrASRSidecarUnsupported = errors.New(
	"当前部署不支持一键安装语音转写，请手动执行 docker compose --profile meetings up -d asr-sidecar")

// SidecarStarter 按需安装并启停 ASR sidecar 容器。由 adapters 层实现，
// 只允许操作一个固定容器，不接受任意容器参数。
type SidecarStarter interface {
	// InstallASRSidecar 补齐镜像/模型卷/容器并启动；report 可为 nil。
	InstallASRSidecar(ctx context.Context, report func(asrsupervisor.Progress)) error
	// StopASRSidecar 停止容器但保留镜像与模型卷，下次开启无需重新下载。
	StopASRSidecar(ctx context.Context) error
	// Installed 报告容器是否已创建，用于区分「未安装」与「已安装但已关闭」。
	Installed(ctx context.Context) (bool, error)
}

// ErrASRTranscribingBusy 表示还有转写任务在跑，此时停止会打断它们。
var ErrASRTranscribingBusy = errors.New("还有录音正在转写，请等待完成或先取消后再关闭语音转写服务")

// WithSidecar 注入按需启动器；不注入时一键安装返回 ErrASRSidecarUnsupported。
func (s *Service) WithSidecar(starter SidecarStarter) *Service {
	s.sidecar = starter
	return s
}

// HostASRStarter 启停宿主机上的对话语音输入 ASR 服务（SenseVoiceASR）。
// 它与 sidecar 容器相互独立，由宿主机引擎控制器托管；调用是尽力而为，
// 失败只记日志，不影响回声转写 sidecar 的启停结果。
type HostASRStarter interface {
	StartHostASR(ctx context.Context) error
	StopHostASR(ctx context.Context) error
}

// WithHostASR 注入宿主机 ASR 启停器；不注入时只启停 sidecar 容器。
func (s *Service) WithHostASR(starter HostASRStarter) *Service {
	s.hostASR = starter
	return s
}

// 安装状态机：idle → installing → done / failed，失败后可再次进入 installing。
const (
	installIdle       = "idle"
	installInstalling = "installing"
	installDone       = "done"
	installFailed     = "failed"
)

// ASRInstallState 是一键安装的进度快照，供前端渲染分阶段进度。
type ASRInstallState struct {
	// State 取值 idle / installing / done / failed。
	State string `json:"state"`
	// Stage 是当前阶段（check / pull-image / create-container / start-container / wait-engine / ready）。
	Stage string `json:"stage,omitempty"`
	// Detail 是阶段细节（镜像名、容器名等），可为空。
	Detail string `json:"detail,omitempty"`
	// Error 是失败原因，仅 failed 时有值。
	Error string `json:"error,omitempty"`
}

// ASRStatus 是语音转写 sidecar 的可用状态快照（只读探测，前端据此提示安装/启动）。
type ASRStatus struct {
	// Enabled 表示这次部署是否启用了 ASR（ASR_SIDECAR_ENABLED 且地址非空）。
	Enabled bool `json:"enabled"`
	// Available 表示此刻能否真正转写：健康检查通过且模型已加载。
	Available bool `json:"available"`
	// Installed 表示容器是否已创建：false=从未安装，true=装过（可能在运行也可能已关闭）。
	Installed bool `json:"installed"`
	// Install 是一键安装的进度；未点过安装时为 idle。
	Install ASRInstallState `json:"install"`
}

// ASRStatus 探测 sidecar 健康状态，并附带安装进度。
//
// client 为 nil 说明部署层关闭了转写，此时不发任何请求，直接返回 Enabled=false。
// 健康检查的口径与转写一致（Health 对「端口不通」和「模型未加载」都返回错误），
// 因此 Available=false 就表示现在不能转写。
//
// 超时由调用方控制：HTTP handler 会传 3 秒的 ctx，避免沿用转写那 900 秒超时。
func (s *Service) ASRStatus(ctx context.Context) ASRStatus {
	status := ASRStatus{Enabled: s != nil && s.client != nil, Install: s.installSnapshot()}
	if !status.Enabled {
		return status
	}
	// 容器是否已创建：决定前端显示「一键安装」还是「启动服务」。
	// 探测失败时按未安装处理，用户仍可看到安装引导与手动命令。
	if s.sidecar != nil {
		if installed, err := s.sidecar.Installed(ctx); err == nil {
			status.Installed = installed
		}
	}
	if _, err := s.client.Health(ctx); err == nil {
		status.Available = true
	}
	return status
}

// StartASRSidecar 在后台执行安装，立即返回；进度通过 ASRStatus 轮询获取。
//
// 安装要拉几 GB 镜像并等待容器启动，远超前端单次请求能等的时长（原先
// handler 只有 15 秒），因此改成「触发即返回 + 轮询状态」。
func (s *Service) StartASRSidecar(ctx context.Context) error {
	if s == nil || s.sidecar == nil {
		return ErrASRSidecarUnsupported
	}
	if !s.beginInstall() {
		// 已在安装中：幂等成功，前端继续轮询即可。
		return nil
	}
	// 安装脱离本次请求的生命周期：用户关掉弹窗也不该中断拉取。
	go s.runInstall(context.WithoutCancel(ctx))
	return nil
}

// beginInstall 抢占安装权；已有安装在进行时返回 false。
func (s *Service) beginInstall() bool {
	s.installMu.Lock()
	defer s.installMu.Unlock()
	if s.install.State == installInstalling {
		return false
	}
	s.install = ASRInstallState{State: installInstalling, Stage: string(asrsupervisor.StageCheck)}
	return true
}

func (s *Service) runInstall(ctx context.Context) {
	err := s.sidecar.InstallASRSidecar(ctx, func(p asrsupervisor.Progress) {
		s.installMu.Lock()
		defer s.installMu.Unlock()
		s.install.Stage = string(p.Stage)
		s.install.Detail = p.Detail
	})

	if err != nil {
		s.installMu.Lock()
		s.install = ASRInstallState{State: installFailed, Stage: s.install.Stage, Error: err.Error()}
		s.installMu.Unlock()
		return
	}
	// 回声页的「启动语音转写」同时拉起宿主机 SenseVoiceASR，让新对话的语音输入一并可用；
	// 宿主机控制器不可达只记录日志，不能把已成功的容器安装标成失败。
	if s.hostASR != nil {
		if hostErr := s.hostASR.StartHostASR(ctx); hostErr != nil {
			logger.Warnf(ctx, "meeting: start host ASR failed: %v", hostErr)
		}
	}
	// 容器已起来但模型仍在加载：交给前端继续探测 available，这里标成成功。
	s.installMu.Lock()
	s.install = ASRInstallState{
		State: installDone,
		Stage: string(asrsupervisor.StageWaitEngine),
	}
	s.installMu.Unlock()
}

func (s *Service) installSnapshot() ASRInstallState {
	if s == nil {
		return ASRInstallState{State: installIdle}
	}
	s.installMu.Lock()
	defer s.installMu.Unlock()
	return s.install
}

// StopASRSidecar 关闭语音转写服务。
//
// 有转写任务在跑时直接拒绝：ContainerStop 会在 10 秒后强杀，正在进行的转写
// 会被打断并落成 failed —— 那是用户没同意的一次数据损失，宁可让他等一会。
//
// 关闭不动镜像和模型卷，只是停容器，所以重新开启不需要重新下载。
func (s *Service) StopASRSidecar(ctx context.Context) error {
	if s == nil || s.sidecar == nil {
		return ErrASRSidecarUnsupported
	}
	if s.repo != nil {
		active, err := s.repo.CountActiveTranscriptions(ctx)
		if err != nil {
			return fmt.Errorf("检查转写任务失败：%w", err)
		}
		if active > 0 {
			return fmt.Errorf("%w（%d 条进行中）", ErrASRTranscribingBusy, active)
		}
	}
	if err := s.sidecar.StopASRSidecar(ctx); err != nil {
		return err
	}
	// 与启动对称：关闭服务时一并停掉宿主机 SenseVoiceASR，释放它占用的内存与 CPU。
	if s.hostASR != nil {
		if hostErr := s.hostASR.StopHostASR(ctx); hostErr != nil {
			logger.Warnf(ctx, "meeting: stop host ASR failed: %v", hostErr)
		}
	}
	// 停止后安装状态回到 idle：前端不该再显示上一次安装的进度或失败原因。
	s.installMu.Lock()
	s.install = ASRInstallState{State: installIdle}
	s.installMu.Unlock()
	return nil
}
