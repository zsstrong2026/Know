package types

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// 会议记录的采集来源。
const (
	MeetingSourceUpload = "upload"
	MeetingSourceMic    = "mic"
)

// 会议记录状态机（spec §3.4）。
//
// partial 是终态而不是错误码：转写已产出可用内容，但有片段缺失。
// 这样前端只读一个字段就能决定展示方式，不用同时看 status 与 error_code。
const (
	// MeetingStatusDraft 是草稿：一次回声记录可挂多段麦克风录音，尚未结束转写。
	//
	// 与 uploading 分开是必要的：uploading 会被 6 小时看门狗判成「录音中断」，
	// 而草稿允许用户隔天继续录。草稿只接收分片与段落收尾，不进入转写流水线。
	MeetingStatusDraft         = "draft"
	MeetingStatusUploading     = "uploading"
	MeetingStatusQueued        = "queued"
	MeetingStatusPreprocessing = "preprocessing"
	MeetingStatusTranscribing  = "transcribing"
	MeetingStatusSummarizing   = "summarizing"
	MeetingStatusReady         = "ready"
	MeetingStatusPartial       = "partial"
	MeetingStatusFailed        = "failed"
	MeetingStatusCancelled     = "cancelled"
)

// 错误码（spec §9）。片段缺失不占错误码，记在 SliceState.Failed。
const (
	MeetingErrEngineUnavailable = "engine_unavailable"
	MeetingErrUnsupportedFormat = "unsupported_format"
	// MeetingErrLocalFileUnreadable 是 sidecar 侧（或转写前）读不到音频文件的错误码。
	//
	// 与 engine_unavailable 分开：前者是部署/引擎问题、稍后可能自愈；这个码说明
	// 音频对象已经不在存储上（被保留期清掉、被别的操作删了），重试与等都不会好，
	// 用户需要重新上传。前端据此给「重新上传」而不是「稍后重试」。
	MeetingErrLocalFileUnreadable = "local_file_unreadable"
	// MeetingErrAudioTooLarge 同时覆盖两种「音频太长/太大」：上传体积超过
	// MEETING_AUDIO_MAX_MB（HTTP 层就拒了），以及 sidecar 的 ASR_MAX_AUDIO_SECONDS
	// 安全阀（audio_too_long）。前端对这两种情况给的是同一条提示（换小/换短的文件），
	// 所以落库只用一个码，不制造前端认不出的第二种。
	MeetingErrAudioTooLarge = "audio_too_large"
	MeetingErrSummaryFailed = "summary_failed"
	// MeetingErrUploadInterrupted 表示麦克风录音传过分片、却再没等到拼装请求
	// （客户端关闭/断网/崩溃）。兜底任务重试用尽后落这个码，把记录从 uploading
	// 里救出来：前端据此告诉用户「录音中断、可以重录」，而不是无限等待。
	MeetingErrUploadInterrupted = "upload_interrupted"
)

var (
	ErrMeetingUnknownStatus = errors.New("unknown meeting recording status")
	ErrMeetingUnknownSource = errors.New("unknown meeting recording source")
	ErrMeetingMissingItem   = errors.New("meeting recording requires item_id")
	ErrMeetingMissingID     = errors.New("meeting recording requires id")
)

// MeetingSegment 是时间轴上的一句话。
type MeetingSegment struct {
	StartMs int64  `json:"startMs"`
	EndMs   int64  `json:"endMs"`
	Text    string `json:"text"`
	Speaker string `json:"speaker"`
}

// MeetingPoint 是纪要里带时间点的一条。
//
// 每条都带 AtMs 是本方案与 AFFiNE 的核心差异：结论必须能回听核对。
type MeetingPoint struct {
	Text string `json:"text"`
	AtMs int64  `json:"atMs"`
}

// MeetingActionItem 是事项候选。
//
// Evidence 必须是原文摘录，用来挡住模型自由发挥；Owner 来自说话人映射，
// 未识别时为空串，前端显示「负责人待补」。
type MeetingActionItem struct {
	Description string `json:"description"`
	Owner       string `json:"owner"`
	Due         string `json:"due,omitempty"`
	Evidence    string `json:"evidence"`
	AtMs        int64  `json:"atMs"`
}

// MeetingSummary 是结构化纪要（spec §3.5）。
type MeetingSummary struct {
	Title         string              `json:"title"`
	DurationMin   int                 `json:"durationMinutes"`
	Attendees     []string            `json:"attendees"`
	KeyPoints     []MeetingPoint      `json:"keyPoints"`
	Decisions     []MeetingPoint      `json:"decisions"`
	OpenQuestions []MeetingPoint      `json:"openQuestions"`
	Blockers      []MeetingPoint      `json:"blockers"`
	ActionItems   []MeetingActionItem `json:"actionItems"`
}

// SliceState 记录切片转写进度与失败片号。
type SliceState struct {
	Total  int   `json:"total"`
	Done   int   `json:"done"`
	Failed []int `json:"failed"`
}

// MeetingRecording 是一条会议录音的元数据与产物。
//
// 音频与转写体积大、更新频繁，因此独立成表，不复用 workbench_items 的 YDoc。
type MeetingRecording struct {
	ID       string `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID uint64 `json:"tenant_id"`
	OwnerID  string `json:"owner_id" gorm:"type:varchar(36);index"`
	ItemID   string `json:"item_id" gorm:"type:varchar(36);index"`
	Source   string `json:"source" gorm:"type:varchar(16);not null"`
	Status   string `json:"status" gorm:"type:varchar(24);not null"`
	Title    string `json:"title" gorm:"type:text;not null"`

	AudioPath      string     `json:"-" gorm:"column:audio_path;type:text"`
	AudioMime      string     `json:"audio_mime" gorm:"type:varchar(64)"`
	AudioBytes     int64      `json:"audio_bytes"`
	DurationMs     int64      `json:"duration_ms"`
	AudioExpiresAt *time.Time `json:"audio_expires_at"`

	Language    string `json:"language" gorm:"type:varchar(16);not null;default:'zh'"`
	ASRModelID  string `json:"asr_model_id" gorm:"type:varchar(64)"`
	ChatModelID string `json:"chat_model_id" gorm:"type:varchar(64)"`
	Hotwords    string `json:"hotwords" gorm:"type:text"`

	Segments    JSON `json:"segments,omitempty" gorm:"column:segments;type:jsonb"`
	SpeakerMap  JSON `json:"speaker_map,omitempty" gorm:"column:speaker_map;type:jsonb"`
	SummaryJSON JSON `json:"summary,omitempty" gorm:"column:summary_json;type:jsonb"`
	SliceState  JSON `json:"slice_state,omitempty" gorm:"column:slice_state;type:jsonb"`

	ErrorCode    string `json:"error_code" gorm:"type:varchar(32)"`
	ErrorMessage string `json:"error_message" gorm:"type:text"`

	// Parts 是草稿下的录音段列表（独立表，按需装载）。
	// gorm:"-" 让它不参与 AutoMigrate 与查询，由服务层显式填充。
	Parts []*MeetingRecordingPart `json:"parts,omitempty" gorm:"-"`

	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `json:"-" gorm:"index"`
}

// Validate 只校验能独立判定的不变量；归属由服务层校验。
func (r *MeetingRecording) Validate() error {
	if r == nil || r.ID == "" {
		return ErrMeetingMissingID
	}
	if r.ItemID == "" {
		return ErrMeetingMissingItem
	}
	switch r.Source {
	case MeetingSourceUpload, MeetingSourceMic:
	default:
		return fmt.Errorf("%w: %q", ErrMeetingUnknownSource, r.Source)
	}
	switch r.Status {
	case MeetingStatusDraft, MeetingStatusUploading, MeetingStatusQueued, MeetingStatusPreprocessing,
		MeetingStatusTranscribing, MeetingStatusSummarizing, MeetingStatusReady,
		MeetingStatusPartial, MeetingStatusFailed, MeetingStatusCancelled:
	default:
		return fmt.Errorf("%w: %q", ErrMeetingUnknownStatus, r.Status)
	}
	return nil
}

// IsTerminal 报告状态是否已不再变化。
func (r *MeetingRecording) IsTerminal() bool {
	if r == nil {
		return false
	}
	switch r.Status {
	case MeetingStatusReady, MeetingStatusPartial, MeetingStatusFailed, MeetingStatusCancelled:
		return true
	}
	return false
}

// HasTranscript 报告是否已有可用转写（用于「只重跑摘要」）。
//
// 只有解析出至少一条片段才算有转写：`null`、`[]`、空白以及无法解析的内容
// 都视为没有，避免为空数组白跑一次摘要重试。
func (r *MeetingRecording) HasTranscript() bool {
	if r == nil {
		return false
	}
	var segments []MeetingSegment
	if err := json.Unmarshal(r.Segments, &segments); err != nil {
		return false
	}
	return len(segments) > 0
}

// MeetingRecordingPart 是草稿下的一段录音。
//
// 每段独立成一个音频对象（同一路 MediaRecorder 的分片拼出来后仍是完整 webm），
// 结束录音时（Finalize）才把全部段用 ffmpeg 拼成一条完整音频。
// PartNo 从 1 递增；删除中间段时不重排，拼装时按 PartNo 排序并重算 StartMs。
type MeetingRecordingPart struct {
	ID          string    `json:"id" gorm:"type:varchar(36);primaryKey"`
	RecordingID string    `json:"recording_id" gorm:"type:varchar(36);index"`
	PartNo      int       `json:"part_no"`
	StartMs     int64     `json:"start_ms"`
	DurationMs  int64     `json:"duration_ms"`
	Bytes       int64     `json:"bytes"`
	StoragePath string    `json:"-" gorm:"column:storage_path;type:text"`
	CreatedAt   time.Time `json:"created_at"`
}

// MeetingRecordingChunk 是边录边传的一片。
//
// 唯一索引 (recording_id, seq) 让重传天然幂等：同一片传两次不会产生两行。
// 该唯一索引必须写在结构体上（与迁移里的 uq_mrc_recording_seq 约束一致），
// 否则 Task 5 的 clause.OnConflict 在 AutoMigrate 建出的 SQLite 库上会因
// 找不到匹配的唯一约束而直接报错。
type MeetingRecordingChunk struct {
	ID          string    `json:"id" gorm:"type:varchar(36);primaryKey"`
	RecordingID string    `json:"recording_id" gorm:"type:varchar(36);uniqueIndex:uq_mrc_recording_seq"`
	Seq         int       `json:"seq" gorm:"uniqueIndex:uq_mrc_recording_seq"`
	StartMs     int64     `json:"start_ms"`
	Bytes       int64     `json:"bytes"`
	StoragePath string    `json:"-" gorm:"column:storage_path;type:text"`
	CreatedAt   time.Time `json:"created_at"`
}
