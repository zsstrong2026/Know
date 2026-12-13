// 会议录音的 HTTP 端点（P12）。
//
// 全部挂在 /workbench 组内（JWT-only，DenyAPIKeyPrincipal 已在组上），
// 租户与属主只从 ctx 取：路径与请求体里都没有 owner 参数。
package handler

import (
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/service/meetingrecording"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
)

// WorkbenchMeetingHandler 会议录音的 HTTP 入口。
type WorkbenchMeetingHandler struct {
	service *meetingrecording.Service
}

// NewWorkbenchMeetingHandler 构造 handler。
func NewWorkbenchMeetingHandler(service *meetingrecording.Service) *WorkbenchMeetingHandler {
	return &WorkbenchMeetingHandler{service: service}
}

// Upload POST /api/v1/workbench/meeting-recordings
//
// multipart：file（必填）、item_id（必填）、title、language、hotwords。
//
// 体积上限分两道：先用 http.MaxBytesReader 包住 body（超限时读取直接失败，
// 不会把任意大的请求一点点读进内存），再看 header.Size 提前拒（省掉一次
// 无谓的读与一次落盘）。header.Size 是客户端声明的，可伪造，不能只信它。
func (h *WorkbenchMeetingHandler) Upload(c *gin.Context) {
	limit := h.service.MaxAudioBytes()
	// 留 1MB 余量：multipart 边界与其他表单字段也要占字节，用正好等于上限的
	// 数字会把「音频刚好 500MB」的合法请求误杀。
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit+uploadFormSlack)
	header, err := c.FormFile("file")
	if err != nil {
		// MaxBytesReader 在读到上限时让 multipart 解析直接失败，错误链里带
		// *http.MaxBytesError。这时是 413 而不是 400：不是「少了 file 字段」，
		// 而是请求体太大 —— 前端据此提示「换个小点的文件」，不必重选。
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			h.fail(c, apperrors.NewWorkbenchTooLarge(limit, tooLarge.Limit))
			return
		}
		c.Error(apperrors.NewValidationError("file is required").WithDetails(err.Error()))
		return
	}
	if header.Size > limit {
		// 声明的大小已经越界：不必真的把内容读出来。
		h.fail(c, apperrors.NewWorkbenchTooLarge(limit, header.Size))
		return
	}
	itemID := strings.TrimSpace(c.PostForm("item_id"))
	if itemID == "" {
		c.Error(apperrors.NewValidationError("item_id is required"))
		return
	}
	rec, err := h.service.Upload(c.Request.Context(), meetingrecording.UploadInput{
		ItemID:   itemID,
		Title:    c.PostForm("title"),
		Language: c.PostForm("language"),
		Hotwords: c.PostForm("hotwords"),
		FileName: header.Filename,
		Size:     header.Size,
		Open: func() ([]byte, error) {
			file, openErr := header.Open()
			if openErr != nil {
				return nil, openErr
			}
			defer func() { _ = file.Close() }()
			// 再包一层 LimitReader：MaxBytesReader 只会让超限读失败，这里保证
			// 内存占用有一个硬上界（与服务层的二次长度校验互为兜底）。
			return io.ReadAll(io.LimitReader(file, limit+1))
		},
	})
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": rec})
}

// uploadFormSlack 是 multipart 包装的余量（边界、其他表单字段）。
const uploadFormSlack = 1 << 20

// StartMic POST /api/v1/workbench/meeting-recordings/mic
//
// body: {"item_id": "...", "title": "..."}；返回记录与期望分片参数。
func (h *WorkbenchMeetingHandler) StartMic(c *gin.Context) {
	var req struct {
		ItemID string `json:"item_id"`
		Title  string `json:"title"`
	}
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		c.Error(apperrors.NewValidationError("Invalid request data").WithDetails(err.Error()))
		return
	}
	result, err := h.service.StartMic(c.Request.Context(), req.ItemID, req.Title)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": result})
}

// PutChunk PUT /api/v1/workbench/meeting-recordings/:id/chunks/:seq
//
// multipart：file（必填）、start_ms。幂等：同一 seq 重传按原样返回既有那片，
// 既不改写也不新增对象（底层存储不保证按 key 覆盖，详见服务层 PutChunk）。
//
// 体积上限分两道：先把 body 包进 *http.MaxBytesReader（超限时读取直接失败，
// 不会把任意大的请求读进内存），再看 header.Size 提前拒（省掉一次无谓的读）。
// 两处都用服务层的同一个常量，避免 handler 与 service 各写一个数字后漂移。
func (h *WorkbenchMeetingHandler) PutChunk(c *gin.Context) {
	seq, err := strconv.Atoi(c.Param("seq"))
	if err != nil || seq < 0 {
		c.Error(apperrors.NewValidationError("seq must be a non-negative integer"))
		return
	}
	// 声明的 Content-Length 已经越界就直接拒：不必等到读 body 才发现，
	// 也避免一个声称 2GB 的请求把连接占住直到读超时。
	limit := int64(meetingrecording.MaxChunkBytes())
	if c.Request.ContentLength > limit {
		c.Error(chunkTooLarge(limit, c.Request.ContentLength))
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
	header, err := c.FormFile("file")
	if err != nil {
		c.Error(apperrors.NewValidationError("file is required").WithDetails(err.Error()))
		return
	}
	if header.Size > limit {
		// 头部声明的体积已经越界：不必真的把内容读出来。
		c.Error(chunkTooLarge(limit, header.Size))
		return
	}
	startMs, _ := strconv.ParseInt(c.DefaultPostForm("start_ms", "0"), 10, 64)
	data, err := readFileHeader(header)
	if err != nil {
		c.Error(apperrors.NewValidationError("failed to read chunk").WithDetails(err.Error()))
		return
	}
	chunk, err := h.service.PutChunk(c.Request.Context(), c.Param("id"), seq, startMs, data)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": chunk})
}

// readFileHeader 读完一个 multipart 分片。
func readFileHeader(header *multipart.FileHeader) ([]byte, error) {
	file, err := header.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	return io.ReadAll(file)
}

// chunkTooLarge 是分片超限的统一错误：用 400 而不是 413。
//
// 超限的分片是客户端按错了参数（切得太长 / 传了整段录音），不是「服务器拒绝
// 存储」这类 413 语义；而且前端据此要重新切片再传，按 4xx 可重试来对待更准确。
func chunkTooLarge(limit, actual int64) error {
	return apperrors.NewValidationError("chunk is too large").
		WithDetails(map[string]any{"limit_bytes": limit, "actual_bytes": actual})
}

// Finalize POST /api/v1/workbench/meeting-recordings/:id/finalize
func (h *WorkbenchMeetingHandler) Finalize(c *gin.Context) {
	rec, err := h.service.Finalize(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rec})
}

// Cancel POST /api/v1/workbench/meeting-recordings/:id/cancel
func (h *WorkbenchMeetingHandler) Cancel(c *gin.Context) {
	rec, err := h.service.Cancel(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rec})
}

// List GET /api/v1/workbench/meeting-recordings?limit=50
func (h *WorkbenchMeetingHandler) List(c *gin.Context) {
	rows, err := h.service.List(c.Request.Context(), parseIntQuery(c, "limit"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"recordings": rows}})
}

// ASRStatus GET /api/v1/workbench/meeting-recordings/asr-status
//
// 只读探测语音转写 sidecar 是否可用，供前端在「回声」里提示启动。
// 健康检查单独限时 3 秒：sidecar 端口通但模型没加载完时要尽快返回，
// 不能沿用单次转写那 900 秒超时，否则前端状态条会一直转圈。
func (h *WorkbenchMeetingHandler) ASRStatus(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	c.JSON(http.StatusOK, gin.H{"success": true, "data": h.service.ASRStatus(ctx)})
}

// StartASRSidecar POST /api/v1/workbench/meeting-recordings/asr-sidecar/start
//
// 触发一键安装（拉镜像 / 建容器 / 启动），立即返回 202，进度由 asr-status 轮询。
// 安装可能持续数分钟（拉几 GB 镜像），不能占用一次 HTTP 请求等它完成。
// 部署没有容器控制能力时返回 501，前端退回手动命令。
func (h *WorkbenchMeetingHandler) StartASRSidecar(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	if err := h.service.StartASRSidecar(ctx); err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, meetingrecording.ErrASRSidecarUnsupported) {
			status = http.StatusNotImplemented
		}
		c.JSON(status, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"success": true})
}

// StopASRSidecar POST /api/v1/workbench/meeting-recordings/asr-sidecar/stop
//
// 关闭语音转写服务（停容器、保留镜像与模型卷），用于不再使用时释放内存与 CPU。
// 仍有转写任务时返回 409，前端提示先等待完成或取消。
func (h *WorkbenchMeetingHandler) StopASRSidecar(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	if err := h.service.StopASRSidecar(ctx); err != nil {
		status := http.StatusBadGateway
		switch {
		case errors.Is(err, meetingrecording.ErrASRSidecarUnsupported):
			status = http.StatusNotImplemented
		case errors.Is(err, meetingrecording.ErrASRTranscribingBusy):
			status = http.StatusConflict
		}
		c.JSON(status, gin.H{"success": false, "error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// Get GET /api/v1/workbench/meeting-recordings/:id
func (h *WorkbenchMeetingHandler) Get(c *gin.Context) {
	rec, err := h.service.Get(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rec})
}

// GetAudio GET /api/v1/workbench/meeting-recordings/:id/audio
//
// 音频是「按属主私有」的资源，不能交给 CDN 缓存：所以 Cache-Control 用
// private + must-revalidate，换一台设备/换一个账号都拿不到别人的那份。
//
// 不能用 c.File：字节流已经在服务层按归属校验打开了，再把路径交给文件系统
// 等于绕过那次校验。
func (h *WorkbenchMeetingHandler) GetAudio(c *gin.Context) {
	reader, contentType, size, err := h.service.AudioStream(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	writeAudioResponse(c, reader, contentType, size)
}

// GetWaveform GET /api/v1/workbench/meeting-recordings/:id/waveform
//
// 返回 0..1 的声浪峰值数组（固定 600 桶），供播放器画波形。
// 峰值由 ffmpeg 解码后按桶取最大值算得，进程内缓存；音频不可用时返回 404，
// 前端据此回落成伪波形，不弹错误。
func (h *WorkbenchMeetingHandler) GetWaveform(c *gin.Context) {
	peaks, err := h.service.Waveform(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"peaks": peaks}})
}

// writeAudioResponse 把已打开、已鉴权的音频流写回响应（含 Range 支持）。
//
// 整段音频与单段试听共用这一份：Range/206、nosniff、缓存策略都是一样的口径，
// 复制两遍迟早会漏掉其中一条。
func writeAudioResponse(c *gin.Context, reader io.ReadCloser, contentType string, size int64) {
	defer func() {
		if closeErr := reader.Close(); closeErr != nil {
			logger.Warnf(c.Request.Context(), "meeting: close audio stream failed: %v", closeErr)
		}
	}()

	// nosniff 必须带：否则浏览器可能把 octet-stream 嗅探成 html 并执行。
	c.Header("X-Content-Type-Options", "nosniff")
	// inline 而不是 attachment：这是播放器取字节，不是下载动作。
	c.Header("Content-Disposition", "inline")
	c.Header("Cache-Control", "private, max-age=0, must-revalidate")
	c.Header("Accept-Ranges", "bytes")

	// 播放器点转写时间戳要跳转到对应秒数，靠的是 Range/206：所以能 seek 的
	// reader 交给 ServeContent 处理，它会解析 Range、回 Content-Range，并处理
	// If-Range 与越界区间（416）。本地存储的 GetFile 返回 *os.File，正属于这一类。
	// 对象存储是单向流，无法 seek，只能保持原来的整段转发（200）。
	if seeker, ok := reader.(io.ReadSeeker); ok {
		// ServeContent 只在没有 Content-Type 时才去嗅探前 512 字节，
		// 上面没设、这里显式给：sniff 出来的可能不是真正的音频类型。
		c.Header("Content-Type", contentType)
		// 服务层没有暴露 modtime，传零值：ServeContent 因此不写 Last-Modified，
		// 但仍然完整处理 Range / 206 / Content-Range / If-Range。
		http.ServeContent(c.Writer, c.Request, "", time.Time{}, seeker)
		return
	}

	// 不支持 seek 的流：整段 200。size <= 0 时传 -1，让 gin 不写 Content-Length：
	// 声明成 0 会让播放器认为文件是空的，比不给这个头更糟。
	length := size
	if length <= 0 {
		length = -1
	}
	c.DataFromReader(http.StatusOK, length, contentType, reader, nil)
}

// ClosePart POST /api/v1/workbench/meeting-recordings/:id/parts/close
//
// 收尾当前未归档的分片，落成一段。幂等：没有待归档分片时直接返回现有段。
func (h *WorkbenchMeetingHandler) ClosePart(c *gin.Context) {
	rec, err := h.service.ClosePart(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rec})
}

// DeletePart DELETE /api/v1/workbench/meeting-recordings/:id/parts/:part
func (h *WorkbenchMeetingHandler) DeletePart(c *gin.Context) {
	partNo, err := strconv.Atoi(c.Param("part"))
	if err != nil || partNo <= 0 {
		c.Error(apperrors.NewValidationError("part must be a positive integer"))
		return
	}
	rec, err := h.service.DeletePart(c.Request.Context(), c.Param("id"), partNo)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rec})
}

// GetPartAudio GET /api/v1/workbench/meeting-recordings/:id/parts/:part/audio
func (h *WorkbenchMeetingHandler) GetPartAudio(c *gin.Context) {
	partNo, err := strconv.Atoi(c.Param("part"))
	if err != nil || partNo <= 0 {
		c.Error(apperrors.NewValidationError("part must be a positive integer"))
		return
	}
	reader, contentType, size, err := h.service.PartAudio(c.Request.Context(), c.Param("id"), partNo)
	if err != nil {
		h.fail(c, err)
		return
	}
	writeAudioResponse(c, reader, contentType, size)
}

// echoArticleBody 是回音壁生成请求。
//
// SkillNames 用指针是为了区分三种语义：不传/null = 跟随智能体配置；
// [] = 本次显式禁用技能；["a"] = 只启用这些技能。
type echoArticleBody struct {
	AgentID    string    `json:"agent_id"`
	SkillNames *[]string `json:"skill_names"`
}

// GenerateEchoArticle POST /api/v1/workbench/meeting-recordings/:id/echo
func (h *WorkbenchMeetingHandler) GenerateEchoArticle(c *gin.Context) {
	var body echoArticleBody
	if err := c.ShouldBindJSON(&body); err != nil {
		c.Error(apperrors.NewValidationError("invalid echo article request").WithDetails(err.Error()))
		return
	}
	req := meetingrecording.EchoArticleRequest{
		AgentID:   body.AgentID,
		SkillsSet: body.SkillNames != nil,
	}
	if body.SkillNames != nil {
		req.SkillNames = *body.SkillNames
	}
	article, err := h.service.GenerateEchoArticle(c.Request.Context(), c.Param("id"), req)
	if err != nil {
		h.fail(c, err)
		return
	}
	// 202：任务已入队，前端随后轮询 GET。
	c.JSON(http.StatusAccepted, gin.H{"success": true, "data": article})
}

// GetEchoArticle GET /api/v1/workbench/meeting-recordings/:id/echo
//
// 没有生成过时 data 为 null（而不是 404）：前端据此显示初始态。
func (h *WorkbenchMeetingHandler) GetEchoArticle(c *gin.Context) {
	article, err := h.service.GetEchoArticle(c.Request.Context(), c.Param("id"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": article})
}

// MarkEchoArticleSaved PUT /api/v1/workbench/meeting-recordings/:id/echo/saved
func (h *WorkbenchMeetingHandler) MarkEchoArticleSaved(c *gin.Context) {
	var body struct {
		ItemID string `json:"item_id"`
		Title  string `json:"title"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.Error(apperrors.NewValidationError("invalid echo article saved request").
			WithDetails(err.Error()))
		return
	}
	article, err := h.service.MarkEchoArticleSaved(
		c.Request.Context(), c.Param("id"), body.ItemID, body.Title)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": article})
}

// Retry POST /api/v1/workbench/meeting-recordings/:id/retry?scope=summary|slice:N
func (h *WorkbenchMeetingHandler) Retry(c *gin.Context) {
	rec, err := h.service.Retry(c.Request.Context(), c.Param("id"), c.Query("scope"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"success": true, "data": rec})
}

// Rename PATCH /api/v1/workbench/meeting-recordings/:id
//
// body: {"title": "..."}。只改展示标题，不改状态机，因此转写中的记录也能改；
// 空标题合法（前端渲染成「未命名回声」）。
func (h *WorkbenchMeetingHandler) Rename(c *gin.Context) {
	var body struct {
		Title string `json:"title"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.Error(apperrors.NewValidationError("invalid rename request").WithDetails(err.Error()))
		return
	}
	rec, err := h.service.Rename(c.Request.Context(), c.Param("id"), body.Title)
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rec})
}

// RenameSpeakers PUT /api/v1/workbench/meeting-recordings/:id/speakers?recompute=1
//
// body: {"map":{"spk0":"张三"}}。map 的类型错误必须回 400：静默当成空 map
// 会让前端显示「已保存」而实际一个人都没改。
func (h *WorkbenchMeetingHandler) RenameSpeakers(c *gin.Context) {
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxSpeakerBodyBytes))
	if err != nil {
		c.Error(apperrors.NewValidationError("Invalid request data").WithDetails(err.Error()))
		return
	}
	speakerMap, err := meetingrecording.DecodeSpeakerMap(body)
	if err != nil {
		h.fail(c, err)
		return
	}
	rec, err := h.service.RenameSpeakers(
		c.Request.Context(), c.Param("id"), speakerMap, parseBoolQuery(c, "recompute"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": rec})
}

// maxSpeakerBodyBytes 限制改名请求体：几十个名字，64KB 已经非常宽松。
const maxSpeakerBodyBytes = 64 << 10

// Delete DELETE /api/v1/workbench/meeting-recordings/:id
//
// 软删 + 删音频；保留转写与纪要（音频过期后仍能看文字）。
func (h *WorkbenchMeetingHandler) Delete(c *gin.Context) {
	if err := h.service.Delete(c.Request.Context(), c.Param("id")); err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// fail 统一错误出口：服务层已把业务错误翻译成 AppError。
func (h *WorkbenchMeetingHandler) fail(c *gin.Context, err error) {
	if _, ok := apperrors.IsAppError(err); ok {
		c.Error(err)
		return
	}
	c.Error(apperrors.NewInternalServerError("Failed to process meeting recording request").
		WithDetails(err.Error()))
}
