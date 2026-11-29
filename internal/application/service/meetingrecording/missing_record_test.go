package meetingrecording

import (
	"context"
	"fmt"
	"testing"

	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
)

// 任务消费方找不到记录时，必须区分两件完全不同的事：
//
//  1. 记录被用户删了（软删）—— 正常收尾，任务静默成功；
//  2. 记录从来不属于这个 worker 连的库 —— 部署事故（多实例共用 Redis 却指向
//     不同数据库）。这时如果也静默 return nil，任务会凭空消失、行永远停在中间态，
//     而且队列里不留任何痕迹。真实事故：隔离测试实例连了同一个 Redis，把它从主站
//     队列里抢到并「成功」丢弃，记录卡在 queued 无人知晓。
//
// 因此这两个用例锁住第 2 种：查不到且不是软删，处理器必须返回错误。
func TestProcessTranscribeSurfacesMissingRecord(t *testing.T) {
	svc := newServiceWithRepo(t, &missingRepo{})

	err := svc.ProcessTranscribe(context.Background(), transcribeTaskFor(t, "rec-missing"))
	require.Error(t, err, "worker 找不到记录时必须报错，不能静默丢弃")
	require.Contains(t, err.Error(), "rec-missing")
}

func TestProcessChunkFinalizeSurfacesMissingRecord(t *testing.T) {
	svc := newServiceWithRepo(t, &missingRepo{})

	err := svc.ProcessChunkFinalize(context.Background(), finalizeTaskFor(t, &types.MeetingRecording{
		ID: "rec-missing", TenantID: 1, OwnerID: "u1",
	}))
	require.Error(t, err, "worker 找不到记录时必须报错，不能静默丢弃")
	require.Contains(t, err.Error(), "rec-missing")
}

// 反例：记录确实被用户软删了，任务应当安静收尾。
// 用户删了记录还让队列堆一条失败，只会让运维去追一个不存在的问题。
func TestProcessTranscribeSilentOnSoftDeletedRecord(t *testing.T) {
	svc := newServiceWithRepo(t, &missingRepo{softDeleted: true})

	err := svc.ProcessTranscribe(context.Background(), transcribeTaskFor(t, "rec-deleted"))
	require.NoError(t, err, "软删导致的查不到应当静默成功")
}

// missingRepo 模拟「按 tenant+owner+未删 查不到」的仓储。
//
// softDeleted 切换 IsSoftDeleted 的回答：真实仓储里 GetRecording 对「软删」与
// 「不存在」都返回 ErrRecordNotFound，区别只能靠这一次额外查询来判定 ——
// 处理器据此决定静默收尾还是报错。
type missingRepo struct {
	partRepoStub
	chunkRepo
	softDeleted bool
}

func (r *missingRepo) GetRecording(context.Context, uint64, string, string) (*types.MeetingRecording, error) {
	return nil, gorm.ErrRecordNotFound
}

func (r *missingRepo) IsSoftDeleted(context.Context, string) (bool, error) {
	return r.softDeleted, nil
}

func newServiceWithRepo(t *testing.T, repo *missingRepo) *Service {
	t.Helper()
	return NewService(repo, nil, nil, nil, config.MeetingRecordingConfig{})
}

// transcribeTaskFor 造一份指向指定录音的转写任务。
func transcribeTaskFor(t *testing.T, recordingID string) *asynq.Task {
	t.Helper()
	body := []byte(fmt.Sprintf(`{"tenant_id":1,"owner_id":"u1","recording_id":%q}`, recordingID))
	return asynq.NewTask(types.TypeMeetingTranscribe, body)
}
