package session

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/adapters/asrclient"
	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/asr"
	"github.com/Tencent/WeKnora/internal/models/tts"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
)

// 语音对话（Myra · 语音对话）的转写后端取值。
const (
	voiceBackendAuto   = "auto"
	voiceBackendVendor = "vendor"
	voiceBackendLocal  = "local"

	// voiceLocalModelName 是 sidecar 默认模型名（仅用于回显，不参与路由）。
	voiceLocalModelName = "paraformer-zh"
	// voiceSessionSnippetRunes 是语音对话记录列表里首句摘要的最大字符数。
	voiceSessionSnippetRunes = 60
	// voiceSynthMaxRunes 是单次朗读合成允许的最大字符数（前端按句调用，通常远小于此值）。
	voiceSynthMaxRunes = 500
)

// VoiceDialogTranscribeResponse 是一次语音对话转写的结果。
type VoiceDialogTranscribeResponse struct {
	Text     string  `json:"text"`
	Backend  string  `json:"backend"` // vendor | local
	Model    string  `json:"model,omitempty"`
	Duration float64 `json:"duration,omitempty"`
}

// VoiceDialogASRStatusResponse 是本地转写服务的就绪状态。
type VoiceDialogASRStatusResponse struct {
	LocalEnabled bool   `json:"local_enabled"`
	LocalReady   bool   `json:"local_ready"`
	LocalDetail  string `json:"local_detail,omitempty"`
}

// VoiceDialogSessionItem 是「语音对话记录」列表的一行。
type VoiceDialogSessionItem struct {
	ID              string    `json:"id"`
	Title           string    `json:"title"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
	DurationSeconds int64     `json:"duration_seconds"`
	Snippet         string    `json:"snippet"`
}

// TranscribeVoiceDialog godoc
// @Summary      语音对话转写
// @Description  语音对话页的转写接口：按 mode 选择 Myra 绑定的语音对讲 ASR 模型或本地 sidecar。
// @Description  auto：配置了语音对讲 ASR 时厂商优先，未配置或失败回退本地；local：仅本地；vendor：仅厂商。
// @Tags         会话
// @Accept       multipart/form-data
// @Produce      json
// @Param        file          formData  file    true   "音频片段（16kHz 单声道 WAV）"
// @Param        asr_model_id  formData  string  false  "语音对讲专用 ASR 模型ID（Myra 侧绑定，与智能体附件 ASR 无关）"
// @Param        mode          formData  string  false  "转写后端：auto（默认）/ vendor / local"
// @Param        locale        formData  string  false  "界面语言（如 zh-CN）"
// @Success      200  {object}  map[string]interface{}  "data: VoiceDialogTranscribeResponse"
// @Security     Bearer
// @Router       /assistant/voice/transcribe [post]
func (h *Handler) TranscribeVoiceDialog(c *gin.Context) {
	ctx := c.Request.Context()

	maxBytes := min(secutils.GetMaxFileSize(), maxVoiceInputBytes)
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes+1024*1024)
	fileHeader, err := c.FormFile("file")
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			_ = c.Error(apperrors.NewBadRequestError(fmt.Sprintf("audio cannot exceed %d MB", maxBytes/1024/1024)))
			return
		}
		_ = c.Error(apperrors.NewBadRequestError("audio file is required"))
		return
	}
	if fileHeader.Size > maxBytes {
		_ = c.Error(apperrors.NewBadRequestError(fmt.Sprintf("audio cannot exceed %d MB", maxBytes/1024/1024)))
		return
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(fileHeader.Filename)), ".")
	if !isAudioExtension(ext) && ext != "webm" {
		_ = c.Error(apperrors.NewBadRequestError("unsupported audio format"))
		return
	}

	mode := strings.ToLower(strings.TrimSpace(c.PostForm("mode")))
	if mode == "" {
		mode = voiceBackendAuto
	}
	if mode != voiceBackendAuto && mode != voiceBackendVendor && mode != voiceBackendLocal {
		_ = c.Error(apperrors.NewBadRequestError("invalid transcription mode"))
		return
	}
	locale := c.PostForm("locale")
	// 语音对讲专用 ASR 模型（Myra 侧绑定，与智能体「附件上传」里的 ASR 相互独立）。
	// 为空表示未配置厂商转写，auto 模式直接走本地 sidecar。
	vendorModelID := strings.TrimSpace(c.PostForm("asr_model_id"))

	file, err := fileHeader.Open()
	if err != nil {
		_ = c.Error(apperrors.NewBadRequestError("failed to open audio file"))
		return
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		_ = c.Error(apperrors.NewBadRequestError("failed to read audio file"))
		return
	}
	if int64(len(data)) > maxBytes {
		_ = c.Error(apperrors.NewBadRequestError(fmt.Sprintf("audio cannot exceed %d MB", maxBytes/1024/1024)))
		return
	}
	if len(data) == 0 {
		_ = c.Error(apperrors.NewBadRequestError("audio file is empty"))
		return
	}

	language := voiceLanguageHint(locale)

	tryVendor := func() (*VoiceDialogTranscribeResponse, *apperrors.AppError) {
		if vendorModelID == "" {
			return nil, apperrors.NewBadRequestError("no voice ASR model is configured for this workspace")
		}
		// 先校验模型类型与状态：语音对讲只接受当前工作区里已启用的 ASR 模型。
		model, modelErr := h.modelService.GetModelByID(ctx, vendorModelID)
		if modelErr != nil || model == nil {
			logger.Warnf(ctx, "voice dialog: ASR model %s no longer exists: %v",
				secutils.SanitizeForLog(vendorModelID), modelErr)
			return nil, apperrors.NewBadRequestError(
				"the voice ASR model no longer exists; choose another in the voice panel")
		}
		if model.Type != types.ModelTypeASR {
			return nil, apperrors.NewBadRequestError("the selected model is not an ASR model")
		}
		if model.Status != types.ModelStatusActive {
			return nil, apperrors.NewBadRequestError("the selected voice ASR model is not active")
		}
		asrModel, loadErr := h.modelService.GetASRModel(ctx, vendorModelID)
		if loadErr != nil {
			if errors.Is(loadErr, service.ErrModelNotFound) {
				return nil, apperrors.NewBadRequestError(
					"the voice ASR model no longer exists; choose another in the voice panel")
			}
			logger.Errorf(ctx, "voice dialog: failed to load ASR model %s: %v",
				secutils.SanitizeForLog(vendorModelID), loadErr)
			return nil, apperrors.NewInternalServerError("failed to load ASR model").WithDetails(loadErr.Error())
		}
		runCtx := ctx
		if language != "" {
			runCtx = asr.WithLanguage(runCtx, language)
		}
		result, transcribeErr := asrModel.Transcribe(runCtx, data, fileHeader.Filename)
		if transcribeErr != nil {
			return nil, voiceTranscriptionError(transcribeErr)
		}
		return &VoiceDialogTranscribeResponse{
			Text:     strings.TrimSpace(result.Text),
			Backend:  voiceBackendVendor,
			Model:    asrModel.GetModelID(),
			Duration: result.Duration,
		}, nil
	}

	tryLocal := func() (*VoiceDialogTranscribeResponse, *apperrors.AppError) {
		if h.localASR == nil || !h.localASR.Enabled() {
			return nil, apperrors.NewServiceUnavailableError("local transcription is not enabled")
		}
		// asrclient 只接受本地文件路径，把内存里的片段落到临时文件。
		tmp, createErr := os.CreateTemp("", "voice-dialog-*.wav")
		if createErr != nil {
			return nil, apperrors.NewInternalServerError("failed to buffer audio").WithDetails(createErr.Error())
		}
		tmpPath := tmp.Name()
		defer func() { _ = os.Remove(tmpPath) }()
		if _, writeErr := tmp.Write(data); writeErr != nil {
			_ = tmp.Close()
			return nil, apperrors.NewInternalServerError("failed to buffer audio").WithDetails(writeErr.Error())
		}
		if closeErr := tmp.Close(); closeErr != nil {
			return nil, apperrors.NewInternalServerError("failed to buffer audio").WithDetails(closeErr.Error())
		}
		result, transcribeErr := h.localASR.Transcribe(ctx, asrclient.TranscribeRequest{
			FilePath: tmpPath,
			FileName: fileHeader.Filename,
			MimeType: "audio/wav",
			Language: language,
		})
		if transcribeErr != nil {
			return nil, voiceLocalASRError(transcribeErr)
		}
		return &VoiceDialogTranscribeResponse{
			Text:     strings.TrimSpace(result.Text),
			Backend:  voiceBackendLocal,
			Model:    voiceLocalModelName,
			Duration: float64(result.DurationMs) / 1000,
		}, nil
	}

	var resp *VoiceDialogTranscribeResponse
	var appErr *apperrors.AppError
	switch mode {
	case voiceBackendVendor:
		resp, appErr = tryVendor()
	case voiceBackendLocal:
		resp, appErr = tryLocal()
	default: // auto：配置了语音对讲 ASR 时厂商优先，失败或未配置回退本地
		if vendorModelID != "" {
			resp, appErr = tryVendor()
			if appErr == nil {
				break
			}
			if localResp, localErr := tryLocal(); localErr == nil {
				logger.Warnf(ctx, "voice dialog: vendor transcription failed, fell back to local: %v", appErr.Message)
				resp, appErr = localResp, nil
			}
		} else {
			resp, appErr = tryLocal()
		}
	}
	if appErr != nil {
		_ = c.Error(appErr)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": resp})
}

// voiceLocalASRError 把 sidecar 客户端错误映射成对外的 AppError。
func voiceLocalASRError(err error) *apperrors.AppError {
	var rejected *asrclient.RejectedError
	if errors.As(err, &rejected) {
		return apperrors.NewBadRequestError("local transcription rejected this audio").WithDetails(rejected.Message)
	}
	if errors.Is(err, asrclient.ErrUnavailable) {
		return apperrors.NewServiceUnavailableError("local transcription is not ready")
	}
	return apperrors.NewServiceUnavailableError("local transcription failed").WithDetails(err.Error())
}

// VoiceDialogASRStatus godoc
// @Summary      语音对话转写服务状态
// @Description  探测本地 ASR sidecar 是否可用（3 秒超时），供语音对话页展示「本地未就绪」提示。
// @Tags         会话
// @Produce      json
// @Success      200  {object}  map[string]interface{}  "data: VoiceDialogASRStatusResponse"
// @Security     Bearer
// @Router       /assistant/voice/asr-status [get]
func (h *Handler) VoiceDialogASRStatus(c *gin.Context) {
	resp := VoiceDialogASRStatusResponse{}
	if h.localASR != nil && h.localASR.Enabled() {
		resp.LocalEnabled = true
		probeCtx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
		defer cancel()
		if _, err := h.localASR.Health(probeCtx); err == nil {
			resp.LocalReady = true
		} else {
			resp.LocalDetail = err.Error()
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": resp})
}

// voiceDialogSynthesizeRequest 是语音对话朗读合成的入参。
type voiceDialogSynthesizeRequest struct {
	Text       string `json:"text"`
	TTSModelID string `json:"tts_model_id"`
}

// SynthesizeVoiceDialog godoc
// @Summary      语音对话朗读合成
// @Description  把一段回答文本合成为音频（OpenAI 兼容 /audio/speech），供语音对话页逐句朗读。
// @Description  tts_model_id 必须是当前工作区里已启用的 TTS 模型。
// @Tags         会话
// @Accept       json
// @Produce      audio/mpeg
// @Param        request  body      voiceDialogSynthesizeRequest  true  "合成文本与 TTS 模型"
// @Success      200      {file}    binary  "音频字节"
// @Security     Bearer
// @Router       /assistant/voice/synthesize [post]
func (h *Handler) SynthesizeVoiceDialog(c *gin.Context) {
	ctx := c.Request.Context()

	var req voiceDialogSynthesizeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(apperrors.NewBadRequestError("invalid request body"))
		return
	}
	text := strings.TrimSpace(req.Text)
	if text == "" {
		_ = c.Error(apperrors.NewBadRequestError("text is required"))
		return
	}
	if utf8.RuneCountInString(text) > voiceSynthMaxRunes {
		_ = c.Error(apperrors.NewBadRequestError(
			fmt.Sprintf("text cannot exceed %d characters", voiceSynthMaxRunes)))
		return
	}
	modelID := strings.TrimSpace(req.TTSModelID)
	if modelID == "" {
		_ = c.Error(apperrors.NewBadRequestError("no voice TTS model is configured for this workspace"))
		return
	}

	// 先校验模型类型与状态：朗读只接受当前工作区里已启用的 TTS 模型。
	model, modelErr := h.modelService.GetModelByID(ctx, modelID)
	if modelErr != nil || model == nil {
		logger.Warnf(ctx, "voice dialog: TTS model %s no longer exists: %v",
			secutils.SanitizeForLog(modelID), modelErr)
		_ = c.Error(apperrors.NewBadRequestError(
			"the voice TTS model no longer exists; choose another in the voice panel"))
		return
	}
	if model.Type != types.ModelTypeTTS {
		_ = c.Error(apperrors.NewBadRequestError("the selected model is not a TTS model"))
		return
	}
	if model.Status != types.ModelStatusActive {
		_ = c.Error(apperrors.NewBadRequestError("the selected voice TTS model is not active"))
		return
	}
	ttsModel, loadErr := h.modelService.GetTTSModel(ctx, modelID)
	if loadErr != nil {
		if errors.Is(loadErr, service.ErrModelNotFound) {
			_ = c.Error(apperrors.NewBadRequestError(
				"the voice TTS model no longer exists; choose another in the voice panel"))
			return
		}
		logger.Errorf(ctx, "voice dialog: failed to load TTS model %s: %v",
			secutils.SanitizeForLog(modelID), loadErr)
		_ = c.Error(apperrors.NewInternalServerError("failed to load TTS model").WithDetails(loadErr.Error()))
		return
	}

	result, synthErr := ttsModel.Synthesize(ctx, text, tts.Options{})
	if synthErr != nil {
		logger.Errorf(ctx, "voice dialog: TTS synthesis failed (model=%s): %v",
			secutils.SanitizeForLog(modelID), synthErr)
		_ = c.Error(apperrors.NewInternalServerError("speech synthesis failed").WithDetails(synthErr.Error()))
		return
	}
	c.Data(http.StatusOK, result.ContentType, result.Audio)
}

// ListVoiceDialogSessions godoc
// @Summary      语音对话记录
// @Description  列出当前用户的 Myra 语音对话记录（kind=assistant_voice），带首句摘要与时长。
// @Tags         会话
// @Produce      json
// @Param        page       query     int  false  "页码"
// @Param        page_size  query     int  false  "每页数量"
// @Success      200  {object}  map[string]interface{}  "data: []VoiceDialogSessionItem"
// @Security     Bearer
// @Router       /assistant/voice/sessions [get]
func (h *Handler) ListVoiceDialogSessions(c *gin.Context) {
	ctx := c.Request.Context()
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 50 {
		pageSize = 20
	}

	result, err := h.sessionService.ListSessions(ctx, &types.SessionListQuery{
		Kind:     types.SessionKindAssistantVoice,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		logger.ErrorWithFields(ctx, err, nil)
		_ = c.Error(apperrors.NewInternalServerError("failed to list voice sessions"))
		return
	}
	rows, _ := result.Data.([]*types.SessionListItem)
	items := make([]*VoiceDialogSessionItem, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		item := &VoiceDialogSessionItem{
			ID:        row.ID,
			Title:     row.Title,
			CreatedAt: row.CreatedAt,
			UpdatedAt: row.UpdatedAt,
			Snippet:   h.voiceSessionSnippet(ctx, row.ID),
		}
		if d := row.UpdatedAt.Sub(row.CreatedAt); d > 0 {
			item.DurationSeconds = int64(d.Seconds())
		}
		items = append(items, item)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": items, "total": result.Total})
}

// voiceSessionSnippet 取该会话第一条用户消息作为列表摘要（读不到就返回空串）。
func (h *Handler) voiceSessionSnippet(ctx context.Context, sessionID string) string {
	if h.messageService == nil {
		return ""
	}
	msgs, err := h.messageService.GetRecentMessagesBySession(ctx, sessionID, 4)
	if err != nil {
		return ""
	}
	for _, m := range msgs {
		if m == nil || m.Role != "user" {
			continue
		}
		text := strings.Join(strings.Fields(m.Content), " ")
		if text == "" {
			continue
		}
		runes := []rune(text)
		if len(runes) > voiceSessionSnippetRunes {
			return string(runes[:voiceSessionSnippetRunes]) + "…"
		}
		return text
	}
	return ""
}
