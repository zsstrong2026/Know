package interfaces

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// MeetingRecordingRepository 是会议录音的持久化入口（录音元数据 + 边录边传切片）。
//
// 归属口径：所有按人读取/写入的方法一律用 tenant_id + owner_id 过滤，
// 越权的记录等同于不存在 —— 仓储只返回 gorm.ErrRecordNotFound，不返回 403，
// 以免把「别人的记录存在」这条信息漏给调用方。租户/属主由服务层从上下文取，
// 不信任请求体里的 owner_id。
//
// 列表与清理方法（ListRecordings / ListByItem / ListExpiredAudio）返回空的切片而非 nil，
// 让上层不必区分「没有记录」和「查询失败」之外的情形。
type MeetingRecordingRepository interface {
	// CreateRecording 插入一条录音元数据；r.ID 必须由调用方生成。
	CreateRecording(ctx context.Context, r *types.MeetingRecording) error

	// GetRecording 读取单条（含转写与纪要原文），按 tenant_id + owner_id 过滤，软删视为不存在。
	GetRecording(ctx context.Context, tenantID uint64, ownerID, id string) (*types.MeetingRecording, error)

	// ListRecordings 返回本人的录音，按创建时间倒序；limit <= 0 时用默认值。
	ListRecordings(ctx context.Context, tenantID uint64, ownerID string, limit int) ([]*types.MeetingRecording, error)

	// ListByItem 反查某个工作台条目关联的录音，按创建时间倒序（同一条目可重录多次）。
	ListByItem(ctx context.Context, tenantID uint64, ownerID, itemID string) ([]*types.MeetingRecording, error)

	// UpdateFields 按列白名单局部更新。白名单之外的键被静默丢弃（包括 owner_id /
	// tenant_id / item_id / created_at），防止调用方顺手改归属。
	// 只写白名单内且行存在时生效；行不存在或已软删时返回 gorm.ErrRecordNotFound。
	UpdateFields(ctx context.Context, tenantID uint64, ownerID, id string, fields map[string]any) error

	// SoftDelete 写 deleted_at，行不存在或已软删时返回 gorm.ErrRecordNotFound。
	SoftDelete(ctx context.Context, tenantID uint64, ownerID, id string) error

	// ListExpiredAudio 是保留期清理的入口：返回音频已到期且仍挂在磁盘上的记录。
	// 它不带租户/属主条件 —— 到期是全局事实，调用方只需按返回行里的 audio_path 删文件，
	// 再调 ClearAudio 清空路径。
	ListExpiredAudio(ctx context.Context, now time.Time, limit int) ([]*types.MeetingRecording, error)

	// ClearAudio 清空音频相关的四列（路径/mime/字节数/到期时间）。
	// 只按 id 定位：清理任务已经通过 ListExpiredAudio 拿到行，再按属主过滤会让
	// 「任务跑完后用户把记录转给别人」这类竞态把文件永远留在盘上。
	ClearAudio(ctx context.Context, id string) error

	// UpsertChunk 幂等写入一片音频：(recording_id, seq) 冲突时覆盖 start_ms/bytes/storage_path，
	// 保持原行 id 与 created_at 不变，因此重传同一片不会产生两行。
	UpsertChunk(ctx context.Context, c *types.MeetingRecordingChunk) error

	// ListChunks 返回一条录音的全部切片，按 seq 升序（拼装顺序）。
	// 切片不带归属列，越权保护由调用方先用 GetRecording 校验录音归属。
	ListChunks(ctx context.Context, recordingID string) ([]*types.MeetingRecordingChunk, error)

	// DeleteChunks 删除一条录音的全部切片（录音删除或拼装完成后清理）。
	// 切片不带归属列，且这是破坏性操作：调用方必须先按 tenant_id + owner_id
	// 用 GetRecording 校验录音归属，再把 recordingID 传进来。
	DeleteChunks(ctx context.Context, recordingID string) error
}
