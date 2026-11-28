// 会议录音的 HTTP 端点（P12）。
//
// 全部挂在 /workbench 组内（JWT-only，DenyAPIKeyPrincipal 已在组上），
// 租户与属主只从 ctx 取：路径与请求体里都没有 owner 参数。
package handler

import (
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

// Retry POST /api/v1/workbench/meeting-recordings/:id/retry?scope=summary|slice:N
func (h *WorkbenchMeetingHandler) Retry(c *gin.Context) {
	rec, err := h.service.Retry(c.Request.Context(), c.Param("id"), c.Query("scope"))
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"success": true, "data": rec})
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
