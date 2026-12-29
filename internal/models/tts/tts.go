// Package tts 实现文本转语音（TTS）模型调用。
// 当前只支持 OpenAI 兼容的 /audio/speech 协议：厂商（OpenAI、阿里云 DashScope 兼容模式、
// SiliconFlow 等）与自定义网关都通过同一套 JSON 请求体返回音频二进制。
package tts

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

const (
	// defaultVoice 未配置音色时使用的默认音色（OpenAI 兼容接口的通用取值）。
	defaultVoice = "alloy"
	// defaultFormat 默认输出音频格式。
	defaultFormat = "mp3"
	// mimoProvider 是小米 MiMo 的厂商标识：其 TTS 走 chat/completions 协议而非 /audio/speech。
	mimoProvider = "mimo"
	// mimoDefaultVoice MiMo TTS 的默认音色。
	mimoDefaultVoice = "mimo_default"
	// maxAudioBytes 单次合成允许的最大音频体积，避免异常响应撑爆内存。
	maxAudioBytes = 20 << 20
	// requestTimeout 单次合成请求的超时时间。
	// 厂商偶发长尾挂起时（实测并发下可挂满 60s），过长的超时会阻塞整条朗读队列；
	// 但厂商在晚高峰也会整体变慢（实测单次 8~14s 才成功），超时太短会把正常请求
	// 误杀成失败并触发重试（两次都超时还会导致该句漏读），15s 是实测更稳的取值。
	requestTimeout = 15 * time.Second
)

// Options 是单次合成的可选参数；零值表示使用模型配置里的默认值。
type Options struct {
	// Voice 音色；空时取模型 extra_config.voice，再退回 defaultVoice。
	Voice string
	// Format 输出格式（mp3/wav/opus/flac 等）；空时取 extra_config.response_format。
	Format string
	// Speed 语速倍率；<=0 时不传，由厂商默认。
	Speed float64
}

// Result 是一次合成的产物。
type Result struct {
	Audio       []byte
	ContentType string
}

// TTS 是文本转语音模型的统一接口。
type TTS interface {
	// Synthesize 把文本合成为音频字节。
	Synthesize(ctx context.Context, text string, opts Options) (*Result, error)
	GetModelName() string
	GetModelID() string
}

// Config 是构造 TTS 实例所需的配置。
type Config struct {
	ModelID       string
	ModelName     string
	BaseURL       string
	APIKey        string
	Provider      string
	ExtraConfig   map[string]string
	CustomHeaders map[string]string
}

// ConfigFromModel 根据 types.Model 构造 Config（生产路径与测试连接路径共用）。
func ConfigFromModel(m *types.Model) *Config {
	if m == nil {
		return nil
	}
	return &Config{
		ModelID:       m.ID,
		ModelName:     m.Name,
		BaseURL:       m.Parameters.BaseURL,
		APIKey:        m.Parameters.APIKey,
		Provider:      m.Parameters.Provider,
		ExtraConfig:   m.Parameters.ExtraConfig,
		CustomHeaders: m.Parameters.CustomHeaders,
	}
}

// NewTTS 根据配置创建 OpenAI 兼容的 TTS 客户端。
func NewTTS(config *Config) (TTS, error) {
	if config == nil {
		return nil, fmt.Errorf("tts config is nil")
	}
	if strings.TrimSpace(config.ModelName) == "" {
		return nil, fmt.Errorf("model name is required")
	}
	if strings.TrimSpace(config.BaseURL) == "" {
		return nil, fmt.Errorf("base URL is required for TTS model")
	}
	return &openaiTTS{
		config: config,
		client: &http.Client{Timeout: requestTimeout},
	}, nil
}

type openaiTTS struct {
	config *Config
	client *http.Client
}

func (t *openaiTTS) GetModelName() string { return t.config.ModelName }
func (t *openaiTTS) GetModelID() string   { return t.config.ModelID }

// speechRequest 是 OpenAI /audio/speech 的请求体。
type speechRequest struct {
	Model          string   `json:"model"`
	Input          string   `json:"input"`
	Voice          string   `json:"voice"`
	ResponseFormat string   `json:"response_format,omitempty"`
	Speed          *float64 `json:"speed,omitempty"`
}

// reservedHeaders 不允许被自定义请求头覆盖（与模型目录约定一致）。
var reservedHeaders = map[string]bool{
	"authorization": true,
	"content-type":  true,
	"accept":        true,
	"api-key":       true,
}

func (t *openaiTTS) Synthesize(ctx context.Context, text string, opts Options) (*Result, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("tts input text is empty")
	}
	// 小米 MiMo 的 TTS 通过 /chat/completions 返回 base64 音频，单独走一套协议。
	if strings.EqualFold(strings.TrimSpace(t.config.Provider), mimoProvider) {
		return t.synthesizeMimo(ctx, text, opts)
	}

	voice := strings.TrimSpace(opts.Voice)
	if voice == "" {
		voice = strings.TrimSpace(t.config.ExtraConfig["voice"])
	}
	if voice == "" {
		voice = defaultVoice
	}
	format := strings.TrimSpace(opts.Format)
	if format == "" {
		format = strings.TrimSpace(t.config.ExtraConfig["response_format"])
	}
	if format == "" {
		format = defaultFormat
	}

	body := speechRequest{
		Model:          t.config.ModelName,
		Input:          text,
		Voice:          voice,
		ResponseFormat: format,
	}
	if opts.Speed > 0 {
		speed := opts.Speed
		body.Speed = &speed
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal tts request: %w", err)
	}

	endpoint := strings.TrimRight(strings.TrimSpace(t.config.BaseURL), "/") + "/audio/speech"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build tts request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "audio/*")
	if key := strings.TrimSpace(t.config.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	for k, v := range t.config.CustomHeaders {
		if strings.TrimSpace(k) == "" || reservedHeaders[strings.ToLower(strings.TrimSpace(k))] {
			continue
		}
		req.Header.Set(k, v)
	}

	resp, err := t.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("tts request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// 读取少量错误正文用于定位（厂商通常返回 JSON 错误信息）。
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		msg := strings.TrimSpace(string(detail))
		if msg == "" {
			msg = resp.Status
		}
		return nil, fmt.Errorf("tts request rejected (%d): %s", resp.StatusCode, msg)
	}

	audio, err := io.ReadAll(io.LimitReader(resp.Body, maxAudioBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read tts audio: %w", err)
	}
	if len(audio) == 0 {
		return nil, fmt.Errorf("tts returned empty audio")
	}
	if len(audio) > maxAudioBytes {
		return nil, fmt.Errorf("tts audio exceeds %d MB", maxAudioBytes>>20)
	}

	contentType := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if contentType == "" || !strings.HasPrefix(contentType, "audio/") {
		contentType = "audio/mpeg"
	}
	return &Result{Audio: audio, ContentType: contentType}, nil
}

// mimoTTSRequest 是 MiMo TTS 的请求体：assistant 消息承载待合成文本，audio 指定格式与音色。
type mimoTTSRequest struct {
	Model    string            `json:"model"`
	Messages []mimoTTSMessage  `json:"messages"`
	Audio    mimoTTSAudioParam `json:"audio"`
}

type mimoTTSMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type mimoTTSAudioParam struct {
	Format string `json:"format"`
	Voice  string `json:"voice,omitempty"`
}

// mimoTTSResponse 只解析需要的字段：choices[0].message.audio.data（base64 音频）。
type mimoTTSResponse struct {
	Choices []struct {
		Message struct {
			Audio *struct {
				Data string `json:"data"`
			} `json:"audio"`
		} `json:"message"`
	} `json:"choices"`
}

// synthesizeMimo 调用 MiMo 的 /chat/completions 语音合成接口并解码 base64 音频。
func (t *openaiTTS) synthesizeMimo(ctx context.Context, text string, opts Options) (*Result, error) {
	voice := strings.TrimSpace(opts.Voice)
	if voice == "" {
		voice = strings.TrimSpace(t.config.ExtraConfig["voice"])
	}
	if voice == "" {
		voice = mimoDefaultVoice
	}
	// voicedesign 模型不接受 voice 字段（由 user 消息里的文字描述音色），这里不发送。
	if strings.Contains(strings.ToLower(t.config.ModelName), "voicedesign") {
		voice = ""
	}
	format := strings.TrimSpace(opts.Format)
	if format == "" {
		format = strings.TrimSpace(t.config.ExtraConfig["response_format"])
	}
	if format == "" {
		format = defaultFormat
	}

	payload, err := json.Marshal(mimoTTSRequest{
		Model:    t.config.ModelName,
		Messages: []mimoTTSMessage{{Role: "assistant", Content: text}},
		Audio:    mimoTTSAudioParam{Format: format, Voice: voice},
	})
	if err != nil {
		return nil, fmt.Errorf("marshal mimo tts request: %w", err)
	}

	endpoint := strings.TrimRight(strings.TrimSpace(t.config.BaseURL), "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("build mimo tts request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if key := strings.TrimSpace(t.config.APIKey); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	for k, v := range t.config.CustomHeaders {
		if strings.TrimSpace(k) == "" || reservedHeaders[strings.ToLower(strings.TrimSpace(k))] {
			continue
		}
		req.Header.Set(k, v)
	}

	resp, err := t.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("mimo tts request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		msg := strings.TrimSpace(string(detail))
		if msg == "" {
			msg = resp.Status
		}
		return nil, fmt.Errorf("mimo tts request rejected (%d): %s", resp.StatusCode, msg)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAudioBytes*2))
	if err != nil {
		return nil, fmt.Errorf("read mimo tts response: %w", err)
	}
	var parsed mimoTTSResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("decode mimo tts response: %w", err)
	}
	if len(parsed.Choices) == 0 || parsed.Choices[0].Message.Audio == nil ||
		strings.TrimSpace(parsed.Choices[0].Message.Audio.Data) == "" {
		return nil, fmt.Errorf("mimo tts returned no audio")
	}
	audio, err := base64.StdEncoding.DecodeString(strings.TrimSpace(parsed.Choices[0].Message.Audio.Data))
	if err != nil {
		return nil, fmt.Errorf("decode mimo tts audio: %w", err)
	}
	if len(audio) == 0 {
		return nil, fmt.Errorf("mimo tts returned empty audio")
	}
	return &Result{Audio: audio, ContentType: mimoAudioContentType(format)}, nil
}

// mimoAudioContentType 把 MiMo 的音频格式映射成 MIME 类型。
func mimoAudioContentType(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "wav":
		return "audio/wav"
	case "pcm", "pcm16":
		return "audio/pcm"
	default:
		return "audio/mpeg"
	}
}
