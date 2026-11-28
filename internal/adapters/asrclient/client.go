// Package asrclient 是墨匣 ASR sidecar 的 HTTP 客户端。
//
// 与 internal/models/asr 的分工：后者是「厂商 ASR 模型」的运行时（走
// catalog 与凭证体系，协议随 vendor 分支）；这里的 sidecar 是内网固定
// 服务，无凭证、无 vendor 分支。混在一起会让 catalog 逻辑变脏。
package asrclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 三类失败对调用方的处置完全不同，因此必须是可判别（errors.Is）的哨兵错误：
// 不可用 → 不消耗重试、直接失败；引擎失败 → 可以重试；请求被拒 → 重试无用。
var (
	ErrUnavailable = errors.New("asr sidecar unavailable")
	ErrEngine      = errors.New("asr sidecar engine failure")
	ErrRejected    = errors.New("asr sidecar rejected the request")
)

// maxErrorBody 限制错误体读取量：sidecar 的错误体很小，异常时也不该被大响应拖垮。
const maxErrorBody = 8 << 10

// RejectedError 是「重试无用」的请求错误（sidecar 的 4xx）。
//
// 保留 sidecar 的 code，调用方才能把 unsupported_format / empty_file 这类
// 情况映射成面向用户的提示，而不是笼统的「转写失败」。
//
// 它也覆盖本地的、调用方自己就能修的前提不满足（例如输入文件打不开，
// code=local_file_unreadable）：这类错误没有走到 sidecar，但对调用方的
// 处置与 4xx 相同 —— 立刻失败、不重试。
type RejectedError struct {
	Code    string
	Message string
}

// Error 实现 error。
func (e *RejectedError) Error() string {
	return fmt.Sprintf("asr rejected: %s: %s", e.Code, e.Message)
}

// Unwrap 让 errors.Is(err, ErrRejected) 成立。
func (e *RejectedError) Unwrap() error { return ErrRejected }

// Config 是客户端配置。
type Config struct {
	// Addr 是 sidecar 地址，**不带 scheme**（compose 里写 asr-sidecar:9000）。
	// New 会按需补 http://。
	Addr string
	// Timeout 是单次请求的上限（Transcribe 与 Health 共用）。
	// <= 0 表示不设超时，完全交给调用方的 ctx —— 转写长音频本身可能十几分钟，
	// 由调用方决定要不要限时比在这里塞一个猜测的默认值更安全。
	Timeout time.Duration
}

// Client 是 sidecar 的 HTTP 客户端，零值不可用，必须经 New 构造。
type Client struct {
	addr    string
	timeout time.Duration
	http    *http.Client
}

// New 构造客户端。Addr 缺 scheme 时补 http://，末尾多余的 / 会被去掉。
func New(cfg Config) *Client {
	addr := strings.TrimSpace(cfg.Addr)
	if !strings.Contains(addr, "://") {
		addr = "http://" + addr
	}
	return &Client{
		addr:    strings.TrimSuffix(addr, "/"),
		timeout: cfg.Timeout,
		// 超时走 per-request 的 context，不用 http.Client{Timeout}：
		// 后者无法把取消原因（调用方主动取消 vs 超时）传回给 Do 的调用点。
		http: &http.Client{},
	}
}

// Health 是 /health 的响应。
type Health struct {
	Status  string `json:"status"`
	Engine  string `json:"engine"`
	Version string `json:"version"`
	Device  string `json:"device"`
	Loaded  bool   `json:"loaded"`
}

// Health 查询 sidecar 健康状态。
//
// sidecar 在服务起来后要花几十秒加载模型，期间 loaded=false。对调用方来说
// 「端口通但模型没就绪」与「端口不通」是同一件事：现在不能转写。因此两者都
// 返回 ErrUnavailable（错误详情里仍能区分）。
func (c *Client) Health(ctx context.Context) (*Health, error) {
	ctx, cancel := c.requestContext(ctx)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.addr+"/health", nil)
	if err != nil {
		return nil, fmt.Errorf("asrclient: build health request: %w", err)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, c.transportError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	if err != nil {
		return nil, c.transportError(ctx, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp.StatusCode, body)
	}

	var h Health
	if err := json.Unmarshal(body, &h); err != nil {
		return nil, fmt.Errorf("%w: decode health: %w", ErrEngine, err)
	}
	if !h.Loaded {
		return &h, fmt.Errorf("%w: engine %q not loaded yet", ErrUnavailable, h.Engine)
	}
	return &h, nil
}

// TranscribeRequest 是一次转写请求。
//
// FilePath 是本地文件路径，客户端按流读取上传，不会整段读进内存
// （单条录音上限 500MB）。
type TranscribeRequest struct {
	FilePath string
	FileName string
	MimeType string
	Language string
	Hotwords string
	OffsetMs int64
}

// Segment 是时间轴上的一句话，字段与 sidecar 的 JSON 一致。
type Segment struct {
	StartMs int64  `json:"startMs"`
	EndMs   int64  `json:"endMs"`
	Text    string `json:"text"`
	Speaker string `json:"speaker"`
}

// TranscribeResult 是一次转写的结果。
type TranscribeResult struct {
	Text       string    `json:"text"`
	DurationMs int64     `json:"durationMs"`
	Segments   []Segment `json:"segments"`
	Speakers   []string  `json:"speakers"`
}

// transcribeResponse 只用于解码；单独一个类型是为了不让响应里多出来的
// engine 字段污染对外结构。
type transcribeResponse struct {
	Text       string    `json:"text"`
	DurationMs int64     `json:"durationMs"`
	Segments   []Segment `json:"segments"`
	Speakers   []string  `json:"speakers"`
}

// Transcribe 上传音频文件并解析转写结果。
//
// 请求体走 io.Pipe 流式写出：文件多大，内存占用都不随文件增长。
// OffsetMs 是这一片在整段录音里的起始毫秒，由 sidecar 加回到每个 segment 上。
func (c *Client) Transcribe(ctx context.Context, req TranscribeRequest) (*TranscribeResult, error) {
	if req.FilePath == "" {
		return nil, &RejectedError{Code: "empty_path", Message: "no audio file path"}
	}
	src, err := os.Open(req.FilePath)
	if err != nil {
		// 读不到本地文件时请求根本没发出去：仍归 ErrRejected（重试无用），
		// 但必须带上 *RejectedError，Task 12 才能取 code 拼用户提示；
		// 底层错误一并保留，日志里能看到具体原因（权限 / 不存在 / 被占用）。
		return nil, fmt.Errorf("%w: %w", &RejectedError{Code: "local_file_unreadable", Message: err.Error()}, err)
	}
	defer func() { _ = src.Close() }()

	pr, pw := io.Pipe()
	// 任何提前返回都要让写端 goroutine 退出，否则它会永久阻塞在 Pipe 上。
	// Close 是幂等的，重复调用无副作用。
	defer func() { _ = pr.Close() }()

	mw := multipart.NewWriter(pw)
	go func() {
		// CloseWithError(nil) 等价于 Close，保证写端在所有路径上都关闭。
		pw.CloseWithError(writeBody(mw, req, src))
	}()

	ctx, cancel := c.requestContext(ctx)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.addr+"/transcribe", pr)
	if err != nil {
		return nil, fmt.Errorf("asrclient: build transcribe request: %w", err)
	}
	httpReq.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, c.transportError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		// 错误体很小，读一部分足够拿到 code/message。
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return nil, statusError(resp.StatusCode, body)
	}

	var decoded transcribeResponse
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		return nil, fmt.Errorf("%w: decode transcribe: %w", ErrEngine, err)
	}

	return &TranscribeResult{
		Text:       decoded.Text,
		DurationMs: decoded.DurationMs,
		Segments:   normalizeSegments(decoded.Segments),
		Speakers:   decoded.Speakers,
	}, nil
}

// normalizeSegments 做单调性防御：sidecar 可能返回乱序或零长/负长的段。
//
// 丢弃 EndMs <= StartMs 的行（零长对时间轴无意义，负长一定是上游算错了），
// 再按 StartMs 稳定排序 —— 稳定是为了同一 StartMs 的多段保持 sidecar 给的先后。
// slice 复用底层数组，不需要保留原顺序，所以可以原地过滤。
func normalizeSegments(in []Segment) []Segment {
	kept := in[:0]
	for _, s := range in {
		if s.EndMs <= s.StartMs {
			continue
		}
		kept = append(kept, s)
	}
	sort.SliceStable(kept, func(i, j int) bool { return kept[i].StartMs < kept[j].StartMs })
	return kept
}

// requestContext 叠加单次请求的超时。返回的 cancel 必须被调用。
func (c *Client) requestContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if c.timeout <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, c.timeout)
}

// transportError 把传输层错误归类。
//
// 先看是不是超时：单次请求超时（含调用方自己的期限到了）一律 ErrUnavailable，
// 与「连不上」对调用方是同一件事 —— 这次不行，稍后可能行。
// 再看 ctx 是否被取消：那不是设施问题，而是调用方主动中止（例如任务被撤销），
// 原样上抛 context.Canceled，避免任务队列把它记成 sidecar 故障。
// 其余（连接被拒、DNS 失败、读写中断）都归 ErrUnavailable。
//
// 注意这里用 errors.Is 判断 err 而不是 ctx.Err()：超时与取消都会让 ctx.Err()
// 非 nil，只有 err 能区分两者。
func (c *Client) transportError(ctx context.Context, err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if ctxErr := ctx.Err(); ctxErr != nil && !errors.Is(ctxErr, context.DeadlineExceeded) {
		return fmt.Errorf("asrclient: request cancelled: %w", err)
	}
	return fmt.Errorf("%w: %w", ErrUnavailable, err)
}

// errorEnvelope 是 sidecar 的统一错误体。
type errorEnvelope struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// statusError 按状态码归类非 2xx 响应。
//
// 4xx = sidecar 明确拒绝（格式不支持、空文件、参数错），重试无用；
// 5xx = 引擎侧问题（未加载 / 推理失败），可以重试。sidecar 的 422 由
// FastAPI 直接生成，不走 error envelope，此时 code 退回 http_<status>。
func statusError(status int, body []byte) error {
	var env errorEnvelope
	_ = json.Unmarshal(body, &env)

	if status >= 400 && status < 500 {
		code := env.Error.Code
		if code == "" {
			code = "http_" + strconv.Itoa(status)
		}
		return &RejectedError{Code: code, Message: env.Error.Message}
	}

	detail := env.Error.Message
	if detail == "" {
		detail = strings.TrimSpace(string(body))
	}
	if code := env.Error.Code; code != "" {
		detail = code + ": " + detail
	}
	return fmt.Errorf("%w: http %d: %s", ErrEngine, status, detail)
}

// writeBody 把文件与表单字段写进 multipart body。
//
// 返回的 error 经 pw.CloseWithError 交给 HTTP 传输层，因此 Do 会以该错误失败，
// 不会出现「上游写失败但请求看起来成功了」。
func writeBody(mw *multipart.Writer, req TranscribeRequest, src *os.File) error {
	name := req.FileName
	if name == "" {
		name = filepath.Base(req.FilePath)
	}
	mimeType := req.MimeType
	if mimeType == "" {
		// sidecar 的白名单里有 application/octet-stream，留空会被判 unsupported mime。
		mimeType = "application/octet-stream"
	}

	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition",
		fmt.Sprintf(`form-data; name="file"; filename="%s"`, escapeQuotes(name)))
	header.Set("Content-Type", mimeType)

	part, err := mw.CreatePart(header)
	if err != nil {
		return fmt.Errorf("create multipart part: %w", err)
	}
	if _, err := io.Copy(part, src); err != nil {
		return fmt.Errorf("stream audio file: %w", err)
	}

	fields := []struct{ key, value string }{
		{"language", req.Language},
		{"hotwords", req.Hotwords},
		{"offset_ms", strconv.FormatInt(req.OffsetMs, 10)},
	}
	for _, f := range fields {
		if err := mw.WriteField(f.key, f.value); err != nil {
			return fmt.Errorf("write field %s: %w", f.key, err)
		}
	}
	return mw.Close()
}

// escapeQuotes 与 mime/multipart 内部的转义规则一致，避免文件名里的引号
// 把 Content-Disposition 拆坏。
var quoteEscaper = strings.NewReplacer("\\", "\\\\", `"`, "\\\"")

func escapeQuotes(s string) string { return quoteEscaper.Replace(s) }
