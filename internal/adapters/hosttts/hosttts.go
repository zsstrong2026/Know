// Package hosttts 通过宿主机引擎控制器（tools/engine_supervisor.py）
// 探测并手动启停本地 TTS 服务（GPT-SoVITS api_v2 9880 + OpenAI 兼容转换网关 9881）。
//
// 后端容器不能直接执行宿主机命令，与解析引擎 / SenseVoice 一样统一转发到本机控制器；
// 控制器不可达时由调用方按「未启动」提示处理，不影响云端 TTS 正常使用。
package hosttts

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
	EngineName = "gpt_sovits"
	// defaultURL 与解析引擎宿主机控制器的默认地址一致。
	defaultURL = "http://host.docker.internal:8098"
)

// Status 是本地 TTS 引擎的运行状态快照。
type Status struct {
	Running   bool  `json:"running"`
	Starting  bool  `json:"starting"`
	Installed *bool `json:"installed,omitempty"`
}

// Client 是宿主机引擎控制器的轻量客户端。
type Client struct {
	baseURL string
	token   string
	client  *http.Client
}

// NewClient 构造客户端；baseURL 为空时使用默认控制器地址。
func NewClient(baseURL, token string) *Client {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = defaultURL
	}
	return &Client{
		baseURL: baseURL,
		token:   strings.TrimSpace(token),
		client:  &http.Client{Timeout: 3 * time.Second},
	}
}

// NewClientFromEnv 读取 ENGINE_SUPERVISOR_URL / ENGINE_SUPERVISOR_TOKEN，
// 与解析引擎控制器共用同一套配置。
func NewClientFromEnv() *Client {
	return NewClient(os.Getenv("ENGINE_SUPERVISOR_URL"), os.Getenv("ENGINE_SUPERVISOR_TOKEN"))
}

// Status 查询 gpt_sovits 引擎状态；控制器不可达或返回异常时返回错误。
func (c *Client) Status(ctx context.Context) (Status, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/status", nil)
	if err != nil {
		return Status{}, err
	}
	c.applyToken(req)
	resp, err := c.client.Do(req)
	if err != nil {
		return Status{}, fmt.Errorf("宿主机引擎控制器不可达: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return Status{}, fmt.Errorf("宿主机引擎控制器返回 %d", resp.StatusCode)
	}
	var payload struct {
		OK      bool              `json:"ok"`
		Engines map[string]Status `json:"engines"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return Status{}, fmt.Errorf("解析宿主机引擎控制器响应失败: %w", err)
	}
	if !payload.OK {
		return Status{}, fmt.Errorf("宿主机引擎控制器返回失败")
	}
	return payload.Engines[EngineName], nil
}

// Start 请求启动本地 TTS 服务（异步，控制器立即返回 starting）。
func (c *Client) Start(ctx context.Context) error {
	return c.control(ctx, "start")
}

// Stop 请求停止本地 TTS 服务（结束 9880/9881 端口进程）。
func (c *Client) Stop(ctx context.Context) error {
	return c.control(ctx, "stop")
}

func (c *Client) control(ctx context.Context, action string) error {
	url := fmt.Sprintf("%s/engines/%s/%s", c.baseURL, EngineName, action)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
	if err != nil {
		return err
	}
	c.applyToken(req)
	resp, err := c.client.Do(req)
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
			return fmt.Errorf("%s", payload.Error)
		}
		return fmt.Errorf("宿主机控制器 %s 本地 TTS 服务失败", action)
	}
	return nil
}

func (c *Client) applyToken(req *http.Request) {
	if c.token != "" {
		req.Header.Set("X-Engine-Supervisor-Token", c.token)
	}
}
