package repository

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// meetingRecordingRepository 是会议录音仓储实现。
//
// 归属口径：读写一律带 tenant_id + owner_id 条件，越权等同于不存在
// （只返回 gorm.ErrRecordNotFound，不返回 403）。
// 软删由结构体上的 gorm.DeletedAt 承担，这里再显式写一次 deleted_at IS NULL，
// 与仓储层其他实现保持同一套可读的 SQL。
type meetingRecordingRepository struct {
	db *gorm.DB
}

// NewMeetingRecordingRepository 构造会议录音仓储。
func NewMeetingRecordingRepository(db *gorm.DB) interfaces.MeetingRecordingRepository {
	return &meetingRecordingRepository{db: db}
}

const (
	// meetingRecordingDefaultListLimit 是列表接口的默认条数（与前端默认 limit=50 一致）。
	meetingRecordingDefaultListLimit = 50
	// meetingRecordingMaxListLimit 是列表接口的硬上限，避免一次拉回上千条。
	meetingRecordingMaxListLimit = 200
	// meetingRecordingExpiryBatchLimit 是保留期清理的默认批量。
	meetingRecordingExpiryBatchLimit = 100
)

// meetingRecordingListColumns 是列表查询的列集合，刻意不含转写与纪要原文
// （segments / speaker_map / summary_json 可能上百 KB，列表页不需要）。
// audio_path 也不在列表里：它是内部存储路径，不对外下发。
// slice_state 必须在列表里：会议列表卡片要用 done/total 画进度条、用 failed 标出缺失片段。
const meetingRecordingListColumns = `id, tenant_id, owner_id, item_id, source, status, title,
	audio_mime, audio_bytes, duration_ms, language, asr_model_id, chat_model_id,
	slice_state, error_code, error_message, created_at, updated_at`

// meetingRecordingMutableFields 是 UpdateFields 允许写的列白名单。
// 白名单之外一律丢弃，防止调用方顺手改 owner_id / tenant_id / item_id / created_at。
var meetingRecordingMutableFields = map[string]bool{
	"status": true, "title": true, "segments": true, "speaker_map": true,
	"summary_json": true, "slice_state": true, "error_code": true,
	"error_message": true, "duration_ms": true, "audio_path": true,
	"audio_mime": true, "audio_bytes": true, "audio_expires_at": true,
	"language": true, "hotwords": true, "asr_model_id": true,
	"chat_model_id": true, "updated_at": true,
}

// CreateRecording 插入一条录音元数据。
func (r *meetingRecordingRepository) CreateRecording(
	ctx context.Context, rec *types.MeetingRecording,
) error {
	return r.db.WithContext(ctx).Create(rec).Error
}

// GetRecording 读取单条录音（含转写与纪要原文）。
func (r *meetingRecordingRepository) GetRecording(
	ctx context.Context, tenantID uint64, ownerID, id string,
) (*types.MeetingRecording, error) {
	var rec types.MeetingRecording
	err := r.db.WithContext(ctx).
		Model(&types.MeetingRecording{}).
		Where("id = ? AND tenant_id = ? AND owner_id = ? AND deleted_at IS NULL",
			id, tenantID, ownerID).
		Take(&rec).Error
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

// IsSoftDeleted 判断某条录音是否被软删（不看 tenant/owner）。
//
// 必须 Unscoped：常规查询会把软删行过滤掉，那样「被删」与「不存在」就不可区分了，
// 而后台任务恰恰要靠这个区别决定「安静收尾」还是「报错让部署事故可见」。
func (r *meetingRecordingRepository) IsSoftDeleted(ctx context.Context, id string) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).
		Unscoped().
		Model(&types.MeetingRecording{}).
		Where("id = ? AND deleted_at IS NOT NULL", id).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// ListRecordings 返回本人最近的录音，按创建时间倒序。
func (r *meetingRecordingRepository) ListRecordings(
	ctx context.Context, tenantID uint64, ownerID string, limit int,
) ([]*types.MeetingRecording, error) {
	rows := make([]*types.MeetingRecording, 0)
	err := r.db.WithContext(ctx).
		Model(&types.MeetingRecording{}).
		Select(meetingRecordingListColumns).
		Where("tenant_id = ? AND owner_id = ? AND deleted_at IS NULL", tenantID, ownerID).
		Order("created_at DESC, id DESC").
		Limit(clampMeetingListLimit(limit)).
		Find(&rows).Error
	return rows, err
}

// CountActiveTranscriptions 统计仍在转写链路里的录音数（跨租户、跨用户）。
//
// 只数真实占用 ASR 的状态：上传中/草稿还没进流水线，转写完成后也不再占用服务。
// 软删的行不计入——worker 拿到它们会直接收尾，不会调用 sidecar。
func (r *meetingRecordingRepository) CountActiveTranscriptions(ctx context.Context) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).
		Model(&types.MeetingRecording{}).
		Where("status IN ? AND deleted_at IS NULL", []string{
			types.MeetingStatusQueued,
			types.MeetingStatusPreprocessing,
			types.MeetingStatusTranscribing,
			types.MeetingStatusSummarizing,
		}).
		Count(&count).Error
	return count, err
}

// ListByItem 反查某个工作台条目关联的录音（同一条目可重录多次），新的在前。
func (r *meetingRecordingRepository) ListByItem(
	ctx context.Context, tenantID uint64, ownerID, itemID string,
) ([]*types.MeetingRecording, error) {
	rows := make([]*types.MeetingRecording, 0)
	err := r.db.WithContext(ctx).
		Model(&types.MeetingRecording{}).
		Select(meetingRecordingListColumns).
		Where("tenant_id = ? AND owner_id = ? AND item_id = ? AND deleted_at IS NULL",
			tenantID, ownerID, itemID).
		Order("created_at DESC, id DESC").
		Find(&rows).Error
	return rows, err
}

// UpdateFields 按列白名单局部更新。
//
// 白名单之外的键静默丢弃：这是一条安全边界，调用方（HTTP 处理层）会把用户
// 可编辑字段直接透传进来，不能靠上层记得剔除 owner_id / tenant_id。
func (r *meetingRecordingRepository) UpdateFields(
	ctx context.Context, tenantID uint64, ownerID, id string, fields map[string]any,
) error {
	updates := make(map[string]any, len(fields)+1)
	for key, value := range fields {
		if !meetingRecordingMutableFields[key] {
			continue
		}
		updates[key] = value
	}
	scoped := r.db.WithContext(ctx).
		Model(&types.MeetingRecording{}).
		Where("id = ? AND tenant_id = ? AND owner_id = ? AND deleted_at IS NULL",
			id, tenantID, ownerID)
	if len(updates) == 0 {
		// 全是非法列：不写库、也不顺手刷新 updated_at，但仍要如实报告行是否存在。
		var count int64
		if err := scoped.Count(&count).Error; err != nil {
			return err
		}
		if count == 0 {
			return gorm.ErrRecordNotFound
		}
		return nil
	}
	res := scoped.Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		// MySQL 在「新值等于旧值」时也报 0 行，不能据此断定记录不存在，
		// 必须再查一次存在性才能区分 NotFound 与无变化。
		return r.ensureRecordingExists(ctx, tenantID, ownerID, id)
	}
	return nil
}

// UpdateFieldsIfStatus 在 status 仍属于 allowed 时更新；返回是否写入。
//
// 为什么需要它：UpdateFields 没有状态谓词，「读状态 → 判定 → 写」之间用户的一次
// Cancel 会被并发 worker 覆盖（cancelled → ready 依然可达）。把状态放进同一条
// UPDATE 的 WHERE 里，判定与写入就是一次原子比较，取消语义不再依赖调用方的时序。
//
// 谓词没命中时返回 (false, nil)：对状态机而言「行已经被别人推进/取消」与「行不存在」
// 是同一件事 —— 轮不到我写。数据库错误才返回非 nil error。
func (r *meetingRecordingRepository) UpdateFieldsIfStatus(
	ctx context.Context, tenantID uint64, ownerID, id string,
	allowed []string, fields map[string]any,
) (bool, error) {
	// 空集合等于「任何状态都不许写」：不能退化成无谓词的 UPDATE，那正是要堵的洞。
	if len(allowed) == 0 {
		return false, nil
	}
	updates := make(map[string]any, len(fields)+1)
	for key, value := range fields {
		if !meetingRecordingMutableFields[key] {
			continue
		}
		updates[key] = value
	}
	scoped := r.db.WithContext(ctx).
		Model(&types.MeetingRecording{}).
		Where("id = ? AND tenant_id = ? AND owner_id = ? AND status IN ? AND deleted_at IS NULL",
			id, tenantID, ownerID, allowed)
	if len(updates) == 0 {
		// 全是非法列：不写库，但仍要如实报告「谓词是否命中这一行」。
		return predicateHits(r.db.WithContext(ctx), tenantID, ownerID, id, allowed)
	}
	res := scoped.Updates(updates)
	if res.Error != nil {
		return false, res.Error
	}
	if res.RowsAffected == 0 {
		// MySQL 在「新值等于旧值」时也报 0 行：0 行不能直接当成谓词拒绝，
		// 必须再查一次谓词。命中说明这次写入只是没有产生变更，仍然算写成功。
		return predicateHits(r.db.WithContext(ctx), tenantID, ownerID, id, allowed)
	}
	return true, nil
}

// predicateHits 复核「这一行仍在 allowed 里」。
func predicateHits(
	db *gorm.DB, tenantID uint64, ownerID, id string, allowed []string,
) (bool, error) {
	var count int64
	err := db.
		Model(&types.MeetingRecording{}).
		Where("id = ? AND tenant_id = ? AND owner_id = ? AND status IN ? AND deleted_at IS NULL",
			id, tenantID, ownerID, allowed).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// SoftDelete 写 deleted_at；软删是唯一的删除方式（音频文件由保留期任务清理）。
func (r *meetingRecordingRepository) SoftDelete(
	ctx context.Context, tenantID uint64, ownerID, id string,
) error {
	res := r.db.WithContext(ctx).
		Model(&types.MeetingRecording{}).
		Where("id = ? AND tenant_id = ? AND owner_id = ? AND deleted_at IS NULL",
			id, tenantID, ownerID).
		Update("deleted_at", time.Now().UTC())
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		// deleted_at 一定变化（Update 的 SET 列不受「新值等于旧值」影响），
		// 因此 0 行只可能是「没有这条活着的记录」，无需再查一次存在性。
		return gorm.ErrRecordNotFound
	}
	return nil
}

// ListExpiredAudio 返回音频已到期的记录（保留期清理入口）。
//
// 不带租户/属主条件：到期是全局事实，清理任务需要有跨用户的扫描口径；
// audio_path 为空的行已经在清理过程中，不重复处理。
//
// 必须 Unscoped：软删记录同样可能有还没删掉的音频对象。Delete 是「先软删再删
// 文件」的尽力操作，文件删失败时只剩这一处能兜底，若这里跟着 gorm 的软删条件
// 一起把行过滤掉，那份对象就永远没人回收了。到期语义与是否软删无关。
func (r *meetingRecordingRepository) ListExpiredAudio(
	ctx context.Context, now time.Time, limit int,
) ([]*types.MeetingRecording, error) {
	if limit <= 0 {
		limit = meetingRecordingExpiryBatchLimit
	}
	// 与列表查询共用同一个硬上限：调用方传 100000 时不至于构造出巨大的结果集。
	if limit > meetingRecordingMaxListLimit {
		limit = meetingRecordingMaxListLimit
	}
	rows := make([]*types.MeetingRecording, 0)
	err := r.db.WithContext(ctx).
		Unscoped().
		Model(&types.MeetingRecording{}).
		Where(`audio_expires_at IS NOT NULL AND audio_expires_at <= ?
			AND audio_path <> ''`, now).
		Order("audio_expires_at ASC").
		Limit(limit).
		Find(&rows).Error
	return rows, err
}

// ClearAudio 清空音频四列，保留转写与纪要（音频是可重建/可过期的，正文不是）。
//
// expectedPath 是调用方读到的 audio_path，构成一次 compare-and-swap：
//
//	UPDATE ... SET audio_path='' ... WHERE id=? AND audio_path=?
//
// 为什么需要 CAS：ListExpiredAudio 到 ClearAudio 之间，一条麦克风录音可能刚拼装
// 完成并写入了新的 audio_path / audio_expires_at（chunk.go 的 finalize）。只按 id
// 清列会把「新鲜的指针」擦掉，而新对象还在存储上，于是既丢了引用（行从此扫不到、
// 再也不会被清理），又留下一个无人认领的对象。CAS 命中失败说明行已被刷新，返回值
// false 表示「本次没有清空任何列」，调用方应把它当作「不是我这轮的行」跳过。
//
// 同时必须 Unscoped：软删记录的到期音频也要能被清掉（见 ListExpiredAudio）。
func (r *meetingRecordingRepository) ClearAudio(
	ctx context.Context, id, expectedPath string,
) (bool, error) {
	// 空路径没有任何可 CAS 的目标，且 SET audio_path='' 会让条件退化成「匹配任意
	// 尚未清空的行」——那是按 id 盲清，正是这里要避免的。调用方的路径来自
	// ListExpiredAudio（已过滤 audio_path <> ''），空值只可能是程序错误。
	if id == "" || expectedPath == "" {
		return false, nil
	}
	res := r.db.WithContext(ctx).
		Unscoped().
		Model(&types.MeetingRecording{}).
		Where("id = ? AND audio_path = ?", id, expectedPath).
		Updates(map[string]any{
			"audio_path":       "",
			"audio_mime":       "",
			"audio_bytes":      int64(0),
			"audio_expires_at": nil,
			"updated_at":       time.Now().UTC(),
		})
	if res.Error != nil {
		return false, res.Error
	}
	// SET 里带 updated_at=now()，命中的行一定会产生变更，因此 RowsAffected 就是
	// 「WHERE 是否命中」，不必再查一次存在性来区分「没变化」与「不存在」。
	return res.RowsAffected > 0, nil
}

// TouchAudioExpiry 把一批记录的 audio_expires_at 推后到 next（整批卡住时的退避）。
//
// 只改到期时间，不动 audio_path / mime / bytes：这些行仍是回收对象，退避只是让它
// 暂时让出 ListExpiredAudio 的队头（那里按 audio_expires_at 升序截窗口），从而保证
// 下一轮扫描能越过它们、看到后面那些真正可清的行。若像 ClearAudio 那样清列，对象
// 就再也没人认领了 — 那是泄漏，不是退避。
//
// 同时必须 Unscoped：软删记录的到期音频也在这条队列上。ids 为空是 no-op（GORM 的
// IN () 会生成非法 SQL）。
func (r *meetingRecordingRepository) TouchAudioExpiry(
	ctx context.Context, ids []string, next time.Time,
) error {
	if len(ids) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).
		Unscoped().
		Model(&types.MeetingRecording{}).
		Where("id IN ?", ids).
		Updates(map[string]any{
			"audio_expires_at": next.UTC(),
			"updated_at":       time.Now().UTC(),
		}).Error
}

// UpsertChunk 幂等写入一片：唯一索引 (recording_id, seq) 冲突时覆盖
// start_ms / bytes / storage_path，保留原行的 id 与 created_at。
func (r *meetingRecordingRepository) UpsertChunk(
	ctx context.Context, chunk *types.MeetingRecordingChunk,
) error {
	return r.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "recording_id"}, {Name: "seq"}},
			DoUpdates: clause.AssignmentColumns([]string{"start_ms", "bytes", "storage_path"}),
		}).
		Create(chunk).Error
}

// ListChunks 按 seq 升序返回一条录音的全部切片（拼装顺序）。
func (r *meetingRecordingRepository) ListChunks(
	ctx context.Context, recordingID string,
) ([]*types.MeetingRecordingChunk, error) {
	rows := make([]*types.MeetingRecordingChunk, 0)
	err := r.db.WithContext(ctx).
		Model(&types.MeetingRecordingChunk{}).
		Where("recording_id = ?", recordingID).
		Order("seq ASC").
		Find(&rows).Error
	return rows, err
}

// DeleteChunks 删除一条录音的全部切片（拼装完成后的垃圾清理）。
func (r *meetingRecordingRepository) DeleteChunks(ctx context.Context, recordingID string) error {
	return r.db.WithContext(ctx).
		Where("recording_id = ?", recordingID).
		Delete(&types.MeetingRecordingChunk{}).Error
}

// CreatePart 插入一段已收尾的录音。
func (r *meetingRecordingRepository) CreatePart(
	ctx context.Context, p *types.MeetingRecordingPart,
) error {
	return r.db.WithContext(ctx).Create(p).Error
}

// ListParts 按 part_no 升序返回全部段落。
//
// 删段不重排段号，因此 part_no 可能有空洞；拼装与展示都只看顺序，不看连续性。
func (r *meetingRecordingRepository) ListParts(
	ctx context.Context, recordingID string,
) ([]*types.MeetingRecordingPart, error) {
	rows := make([]*types.MeetingRecordingPart, 0)
	err := r.db.WithContext(ctx).
		Model(&types.MeetingRecordingPart{}).
		Where("recording_id = ?", recordingID).
		Order("part_no ASC").
		Find(&rows).Error
	return rows, err
}

// DeletePart 按段号删除一段；段号不存在时视为成功（幂等）。
func (r *meetingRecordingRepository) DeletePart(
	ctx context.Context, recordingID string, partNo int,
) error {
	return r.db.WithContext(ctx).
		Where("recording_id = ? AND part_no = ?", recordingID, partNo).
		Delete(&types.MeetingRecordingPart{}).Error
}

// DeleteAllParts 删除一条录音的全部段落。
func (r *meetingRecordingRepository) DeleteAllParts(ctx context.Context, recordingID string) error {
	return r.db.WithContext(ctx).
		Where("recording_id = ?", recordingID).
		Delete(&types.MeetingRecordingPart{}).Error
}

// ensureRecordingExists 在「0 行受影响」后复核行是否存在，统一转换成
// gorm.ErrRecordNotFound 供服务层映射成 not found。
func (r *meetingRecordingRepository) ensureRecordingExists(
	ctx context.Context, tenantID uint64, ownerID, id string,
) error {
	var count int64
	err := r.db.WithContext(ctx).
		Model(&types.MeetingRecording{}).
		Where("id = ? AND tenant_id = ? AND owner_id = ? AND deleted_at IS NULL",
			id, tenantID, ownerID).
		Count(&count).Error
	if err != nil {
		return err
	}
	if count == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// clampMeetingListLimit 把调用方给的 limit 收进 [1, max]。
func clampMeetingListLimit(limit int) int {
	if limit <= 0 {
		return meetingRecordingDefaultListLimit
	}
	if limit > meetingRecordingMaxListLimit {
		return meetingRecordingMaxListLimit
	}
	return limit
}
