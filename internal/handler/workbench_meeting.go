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

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/service/meetingrecording"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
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
// 大小先看 header.Size 再读内容：2GB 的请求不该被 io.ReadAll 拉进内存才拒。
func (h *WorkbenchMeetingHandler) Upload(c *gin.Context) {
	header, err := c.FormFile("file")
	if err != nil {
		c.Error(apperrors.NewValidationError("file is required").WithDetails(err.Error()))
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
			return io.ReadAll(file)
		},
	})
	if err != nil {
		h.fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": rec})
}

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
// multipart：file（必填）、start_ms。幂等：同一 seq 重传覆盖同一行。
func (h *WorkbenchMeetingHandler) PutChunk(c *gin.Context) {
	seq, err := strconv.Atoi(c.Param("seq"))
	if err != nil || seq < 0 {
		c.Error(apperrors.NewValidationError("seq must be a non-negative integer"))
		return
	}
	header, err := c.FormFile("file")
	if err != nil {
		c.Error(apperrors.NewValidationError("file is required").WithDetails(err.Error()))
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
