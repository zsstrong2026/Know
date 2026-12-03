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

	// IsSoftDeleted 判断某条录音是否被软删（不看 tenant/owner）。
	//
	// 只服务一个场景：后台任务拿着 tenant+owner 查不到记录时，要区分「用户删了」
	// 与「这条任务根本不属于我连的库」。后者是多实例共用 Redis 却指向不同数据库
	// 的部署事故 —— 任务被抢走后静默成功，行永远停在中间态、队列里不留痕迹。
	//
	// 返回值 (false, nil) 表示「按这个 id 查不到任何行，包括软删的」，即任务与库
	// 对不上；(true, nil) 表示行在但被删了，属于正常收尾。
	IsSoftDeleted(ctx context.Context, id string) (bool, error)

	// ListRecordings 返回本人的录音，按创建时间倒序；limit <= 0 时用默认值。
	ListRecordings(ctx context.Context, tenantID uint64, ownerID string, limit int) ([]*types.MeetingRecording, error)

	// CountActiveTranscriptions 统计仍在转写链路里的录音数（全租户，跨用户）。
	//
	// 不带 owner 条件：ASR 服务是部署级共享资源，停服务会打断所有人的转写，
	// 不能只统计调用者自己的记录。软删的行不计入——它们不会再被 worker 处理。
	CountActiveTranscriptions(ctx context.Context) (int64, error)

	// ListByItem 反查某个工作台条目关联的录音，按创建时间倒序（同一条目可重录多次）。
	ListByItem(ctx context.Context, tenantID uint64, ownerID, itemID string) ([]*types.MeetingRecording, error)

	// UpdateFields 按列白名单局部更新。白名单之外的键被静默丢弃（包括 owner_id /
	// tenant_id / item_id / created_at），防止调用方顺手改归属。
	// 只写白名单内且行存在时生效；行不存在或已软删时返回 gorm.ErrRecordNotFound。
	UpdateFields(ctx context.Context, tenantID uint64, ownerID, id string, fields map[string]any) error

	// UpdateFieldsIfStatus 在 status 仍属于 allowed 时更新；返回是否写入。
	// 用于「状态机迁移必须原子」的场景（取消/终止不能被并发 worker 覆盖）：
	// 状态谓词与更新在同一条 UPDATE 里，调用方的「先读后判」不再存在竞态窗口。
	// 白名单与 UpdateFields 相同；allowed 为空表示什么都不写。
	// 谓词未命中（行已推进/已取消/已软删/不存在）返回 (false, nil)，只有数据库错误
	// 才返回 error —— 调用方据此区分「轮不到我写」与「真的写失败了」。
	UpdateFieldsIfStatus(
		ctx context.Context, tenantID uint64, ownerID, id string,
		allowed []string, fields map[string]any,
	) (bool, error)

	// SoftDelete 写 deleted_at，行不存在或已软删时返回 gorm.ErrRecordNotFound。
	SoftDelete(ctx context.Context, tenantID uint64, ownerID, id string) error

	// ListExpiredAudio 是保留期清理的入口：返回音频已到期且仍挂在磁盘上的记录。
	// 它不带租户/属主条件 —— 到期是全局事实，调用方只需按返回行里的 audio_path 删文件，
	// 再调 ClearAudio 清空路径。结果包含已软删的记录：Delete 是「先软删再删文件」的
	// 尽力操作，文件删失败时只有这里能兜底回收那份对象。
	ListExpiredAudio(ctx context.Context, now time.Time, limit int) ([]*types.MeetingRecording, error)

	// ClearAudio 清空音频相关的四列（路径/mime/字节数/到期时间），是一条件式更新
	// （compare-and-swap）：只有行的 audio_path 仍等于 expectedPath 时才清空，
	// 恰好挡住「扫描后、清理前这条录音刚被写入新音频」的竞态 —— 那种情况下按 id 盲清
	// 会擦掉新指针，而新对象还留在存储上，行从此再也扫不到。
	//
	// 不清租户/属主条件：清理任务已经通过 ListExpiredAudio 拿到行，再按属主过滤会让
	// 「任务跑完后用户把记录转给别人」这类竞态把文件永远留在盘上。
	// 也不排除已软删的行（软删记录的音频同样要被回收）。
	//
	// 返回值 cleared=false 表示 CAS 未命中（路径已被刷新成别的对象、行已不存在、
	// 或 expectedPath 为空），即「这一行不是本轮该清的行」：不是错误，调用方
	// 应跳过它而不要计入已清理数量；行若仍有到期的 audio_path，下一轮会被再次扫到。
	// 只有数据库错误才返回非 nil error。
	ClearAudio(ctx context.Context, id, expectedPath string) (cleared bool, err error)

	// TouchAudioExpiry 把一批记录的 audio_expires_at 推后到 next，用于「整批都删不掉」
	// 的退避。
	//
	// 为什么需要它：ListExpiredAudio 按 audio_expires_at 升序截取窗口，一条永远删不掉
	// 的行（例如对象已经不存在、而存储侧把「不存在」报成错误）会永久占据每个窗口的
	// 头部，把后面所有到期音频一起饿死。退避只改到期时间、保留 audio_path —— 行仍是
	// 回收对象，时间一到照样会被重扫，不会像清列那样把对象变成无人认领的孤儿。
	//
	// 不清租户/属主条件，理由同 ClearAudio。ids 为空时是 no-op。
	TouchAudioExpiry(ctx context.Context, ids []string, next time.Time) error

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

	// CreatePart 插入一段已收尾的录音。
	CreatePart(ctx context.Context, p *types.MeetingRecordingPart) error

	// ListParts 按 part_no 升序返回一条录音的全部段落（拼装顺序）。
	// 段落不带归属列，越权保护同样由调用方先用 GetRecording 校验。
	ListParts(ctx context.Context, recordingID string) ([]*types.MeetingRecordingPart, error)

	// DeletePart 删除指定段（按 recording_id + part_no）。
	// 调用方负责先校验归属，并自行删除该段的音频对象。
	DeletePart(ctx context.Context, recordingID string, partNo int) error

	// DeleteAllParts 删除一条录音的全部段落（取消、软删与转写完成后的清理）。
	DeleteAllParts(ctx context.Context, recordingID string) error
}
