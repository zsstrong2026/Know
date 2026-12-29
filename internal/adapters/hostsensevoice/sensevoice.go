// Package hostsensevoice 通过宿主机引擎控制器（tools/engine_supervisor.py）
// 启停对话语音输入所用的本地 ASR 服务（计划任务 SenseVoiceASR，端口 18009）。
//
// 后端容器不能直接执行宿主机命令，与解析引擎一样统一转发到本机控制器；
// 控制器不可达时由调用方按「尽力而为」处理，不影响回声 sidecar 的启停。
package hostsensevoice

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	// EngineName 与 engine_supervisor.py 中 ENGINES 的键名保持一致。
	EngineName = "sensevoice"
	// defaultURL 与解析引擎宿主机控制器的默认地址一致。
	defaultURL = "http://host.docker.internal:8098"
)

// Starter 实现会议服务的宿主机 ASR 启停接口。
type Starter struct {
	baseURL string
	token   string
	client  *http.Client
}

// New 构造启停器；baseURL 为空时使用默认控制器地址。
func New(baseURL, token string) *Starter {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = defaultURL
	}
	return &Starter{
		baseURL: baseURL,
		token:   strings.TrimSpace(token),
		client:  &http.Client{Timeout: 3 * time.Second},
	}
}

// NewFromEnv 读取 ENGINE_SUPERVISOR_URL / ENGINE_SUPERVISOR_TOKEN，
// 与解析引擎控制器共用同一套配置。
func NewFromEnv() *Starter {
	return New(os.Getenv("ENGINE_SUPERVISOR_URL"), os.Getenv("ENGINE_SUPERVISOR_TOKEN"))
}

// StartHostASR 拉起宿主机 SenseVoiceASR（模型加载由服务自身异步完成）。
func (s *Starter) StartHostASR(ctx context.Context) error {
	return s.control(ctx, "start")
}

// StopHostASR 停止宿主机 SenseVoiceASR 进程，释放内存与 CPU。
func (s *Starter) StopHostASR(ctx context.Context) error {
	return s.control(ctx, "stop")
}

func (s *Starter) control(ctx context.Context, action string) error {
	url := fmt.Sprintf("%s/engines/%s/%s", s.baseURL, EngineName, action)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
	if err != nil {
		return err
	}
	if s.token != "" {
		req.Header.Set("X-Engine-Supervisor-Token", s.token)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("宿主机引擎控制器不可达: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("宿主机引擎控制器返回 %d", resp.StatusCode)
	}
	var payload struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return fmt.Errorf("解析宿主机引擎控制器响应失败: %w", err)
	}
	if !payload.OK {
		if payload.Error != "" {
			return fmt.Errorf("宿主机 ASR 服务 %s 失败: %s", action, payload.Error)
		}
		return fmt.Errorf("宿主机 ASR 服务 %s 失败", action)
	}
	return nil
}
