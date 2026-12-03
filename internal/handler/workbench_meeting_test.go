package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/adapters/asrclient"
	"github.com/Tencent/WeKnora/internal/application/service/meetingrecording"
	"github.com/Tencent/WeKnora/internal/config"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
)

// fakeMeetingRepo 是最小的会议录音仓储：只服务 handler 层需要的那几条路径。
//
// 归属口径照抄真实实现：按 tenant+owner 找不到就返回 gorm.ErrRecordNotFound，
// 这样「他人记录」走的是与线上一致的错误分支（而不是一个特判的 403）。
type fakeMeetingRepo struct {
	rows   map[string]*types.MeetingRecording
	chunks map[string][]*types.MeetingRecordingChunk
	parts  map[string][]*types.MeetingRecordingPart
}

// 段落方法的空实现：handler 用例只关心 HTTP 层，不校验段落内容。
func (r *fakeMeetingRepo) CreatePart(_ context.Context, p *types.MeetingRecordingPart) error {
	if r.parts == nil {
		r.parts = map[string][]*types.MeetingRecordingPart{}
	}
	r.parts[p.RecordingID] = append(r.parts[p.RecordingID], p)
	return nil
}

func (r *fakeMeetingRepo) ListParts(
	_ context.Context, recordingID string,
) ([]*types.MeetingRecordingPart, error) {
	return r.parts[recordingID], nil
}

func (r *fakeMeetingRepo) DeletePart(_ context.Context, recordingID string, partNo int) error {
	rows := r.parts[recordingID]
	out := rows[:0]
	for _, row := range rows {
		if row.PartNo != partNo {
			out = append(out, row)
		}
	}
	r.parts[recordingID] = out
	return nil
}

func (r *fakeMeetingRepo) DeleteAllParts(_ context.Context, recordingID string) error {
	delete(r.parts, recordingID)
	return nil
}

func newFakeMeetingRepo() *fakeMeetingRepo {
	return &fakeMeetingRepo{
		rows:   map[string]*types.MeetingRecording{},
		chunks: map[string][]*types.MeetingRecordingChunk{},
	}
}

func (r *fakeMeetingRepo) CreateRecording(_ context.Context, rec *types.MeetingRecording) error {
	r.rows[rec.ID] = rec
	return nil
}

func (r *fakeMeetingRepo) GetRecording(
	_ context.Context, tenantID uint64, ownerID, id string,
) (*types.MeetingRecording, error) {
	rec, ok := r.rows[id]
	if !ok || rec.TenantID != tenantID || rec.OwnerID != ownerID {
		return nil, gorm.ErrRecordNotFound
	}
	return rec, nil
}

func (r *fakeMeetingRepo) ListRecordings(
	_ context.Context, tenantID uint64, ownerID string, _ int,
) ([]*types.MeetingRecording, error) {
	out := make([]*types.MeetingRecording, 0)
	for _, rec := range r.rows {
		if rec.TenantID == tenantID && rec.OwnerID == ownerID {
			out = append(out, rec)
		}
	}
	return out, nil
}

func (r *fakeMeetingRepo) ListByItem(
	_ context.Context, tenantID uint64, ownerID, itemID string,
) ([]*types.MeetingRecording, error) {
	out := make([]*types.MeetingRecording, 0)
	for _, rec := range r.rows {
		if rec.TenantID == tenantID && rec.OwnerID == ownerID && rec.ItemID == itemID {
			out = append(out, rec)
		}
	}
	return out, nil
}

// CountActiveTranscriptions 供 ASR 停止前的在途检查使用；本组用例不涉及转写，
// 返回 0 表示没有进行中的任务。
func (r *fakeMeetingRepo) CountActiveTranscriptions(context.Context) (int64, error) {
	return 0, nil
}

func (r *fakeMeetingRepo) UpdateFields(
	_ context.Context, tenantID uint64, ownerID, id string, fields map[string]any,
) error {
	rec, ok := r.rows[id]
	if !ok || rec.TenantID != tenantID || rec.OwnerID != ownerID {
		return gorm.ErrRecordNotFound
	}
	if v, ok := fields["status"].(string); ok {
		rec.Status = v
	}
	if v, ok := fields["title"].(string); ok {
		rec.Title = v
	}
	if v, ok := fields["speaker_map"].(types.JSON); ok {
		rec.SpeakerMap = v
	}
	return nil
}

// UpdateFieldsIfStatus 复刻真实仓储的状态谓词：当前状态不在 allowed 里就拒绝写入。
func (r *fakeMeetingRepo) UpdateFieldsIfStatus(
	ctx context.Context, tenantID uint64, ownerID, id string,
	allowed []string, fields map[string]any,
) (bool, error) {
	rec, ok := r.rows[id]
	if !ok || rec.TenantID != tenantID || rec.OwnerID != ownerID {
		return false, nil
	}
	matched := false
	for _, status := range allowed {
		if rec.Status == status {
			matched = true
			break
		}
	}
	if !matched {
		return false, nil
	}
	if err := r.UpdateFields(ctx, tenantID, ownerID, id, fields); err != nil {
		return false, err
	}
	return true, nil
}

func (r *fakeMeetingRepo) SoftDelete(_ context.Context, tenantID uint64, ownerID, id string) error {
	rec, ok := r.rows[id]
	if !ok || rec.TenantID != tenantID || rec.OwnerID != ownerID {
		return gorm.ErrRecordNotFound
	}
	delete(r.rows, id)
	return nil
}

func (r *fakeMeetingRepo) ListExpiredAudio(
	context.Context, time.Time, int,
) ([]*types.MeetingRecording, error) {
	return nil, nil
}

func (r *fakeMeetingRepo) ClearAudio(context.Context, string, string) (bool, error) { return true, nil }

// IsSoftDeleted 默认回答「不是软删」：接口新增这个方法只是为了让后台任务区分
// 「用户删了」与「任务连错了库」，HTTP 层的用例不涉及这条分支。
func (r *fakeMeetingRepo) IsSoftDeleted(context.Context, string) (bool, error) { return false, nil }

func (r *fakeMeetingRepo) TouchAudioExpiry(context.Context, []string, time.Time) error { return nil }

func (r *fakeMeetingRepo) UpsertChunk(_ context.Context, c *types.MeetingRecordingChunk) error {
	r.chunks[c.RecordingID] = append(r.chunks[c.RecordingID], c)
	return nil
}

func (r *fakeMeetingRepo) ListChunks(
	_ context.Context, recordingID string,
) ([]*types.MeetingRecordingChunk, error) {
	return r.chunks[recordingID], nil
}

func (r *fakeMeetingRepo) DeleteChunks(_ context.Context, recordingID string) error {
	delete(r.chunks, recordingID)
	return nil
}

// fakeItemGuard 只认预先登记的 (owner, item) 组合。
type fakeItemGuard struct {
	owned map[string]string // itemID -> ownerID
}

func (g *fakeItemGuard) AssertOwned(_ context.Context, _ uint64, ownerID, itemID string) error {
	if g.owned[itemID] == ownerID {
		return nil
	}
	return gorm.ErrRecordNotFound
}

// fakeFiles 在内存里存音频对象。
type fakeFiles struct {
	objects map[string][]byte
	// saves 记录 SaveBytes 的调用次数：假实现按同一个 key 落同一个 map 项，
	// 只看 objects 的条数发现不了「重传又写了一次」，必须数调用。
	saves int
	// seekable 为真时把对象包成可 seek 的 reader，用来冒充本地存储
	// （localFileService.GetFile 返回 *os.File，本身就是 io.ReadSeeker）。
	// 默认 false：对象存储那条单向流路径也仍被既有用例覆盖。
	seekable bool
}

func newFakeFiles() *fakeFiles { return &fakeFiles{objects: map[string][]byte{}} }

func (f *fakeFiles) CheckConnectivity(context.Context) error { return nil }

func (f *fakeFiles) SaveFile(
	context.Context, *multipart.FileHeader, uint64, string,
) (string, error) {
	return "", nil
}

func (f *fakeFiles) SaveBytes(
	_ context.Context, data []byte, _ uint64, name string, _ bool,
) (string, error) {
	f.saves++
	path := "local://" + name
	f.objects[path] = data
	return path, nil
}

func (f *fakeFiles) GetFile(_ context.Context, path string) (io.ReadCloser, error) {
	data, ok := f.objects[path]
	if !ok {
		return nil, io.EOF
	}
	if f.seekable {
		return seekableReader{bytes.NewReader(data)}, nil
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

// seekableReader 同时满足 io.ReadCloser 与 io.ReadSeeker：
// 模拟本地存储 GetFile 返回的 *os.File，使 handler 走 ServeContent 分支。
type seekableReader struct{ *bytes.Reader }

func (seekableReader) Close() error { return nil }

func (f *fakeFiles) GetFileURL(_ context.Context, path string) (string, error) {
	return path, nil
}

func (f *fakeFiles) DeleteFile(_ context.Context, path string) error {
	delete(f.objects, path)
	return nil
}

func (f *fakeFiles) CopyFile(
	_ context.Context, src string, _ uint64, _ string,
) (string, error) {
	return src, nil
}

// fakeQueue 记录入队的任务类型。
type fakeQueue struct {
	types []string
}

func (q *fakeQueue) Enqueue(task *asynq.Task, _ ...asynq.Option) (*asynq.TaskInfo, error) {
	q.types = append(q.types, task.Type())
	return &asynq.TaskInfo{}, nil
}

// meetingFixture 是一个装配好 handler 的测试环境。
type meetingFixture struct {
	engine *gin.Engine
	repo   *fakeMeetingRepo
	files  *fakeFiles
	queue  *fakeQueue
	guard  *fakeItemGuard
}

// newMeetingFixture 起一个只挂了会议录音端点的 gin 引擎，ctx 固定为 user-a。
func newMeetingFixture(t *testing.T) *meetingFixture {
	t.Helper()
	return newMeetingFixtureWithLimit(t, 500)
}

// newMeetingFixtureWithLimit 同上，但把单条音频上限换成 maxMB。
//
// 抽这一层只为让「超过上限」的用例不必真的造 500MB 请求体。
func newMeetingFixtureWithLimit(t *testing.T, maxMB int) *meetingFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)

	repo := newFakeMeetingRepo()
	files := newFakeFiles()
	queue := &fakeQueue{}
	guard := &fakeItemGuard{owned: map[string]string{"item-a": "user-a"}}

	svc := meetingrecording.NewService(repo, files, queue, (*asrclient.Client)(nil),
		config.MeetingRecordingConfig{AudioMaxMB: maxMB, RetentionDays: 30}).
		WithItemGuard(guard)
	h := NewWorkbenchMeetingHandler(svc)

	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		ctx := c.Request.Context()
		ctx = context.WithValue(ctx, types.TenantIDContextKey, uint64(1))
		ctx = context.WithValue(ctx, types.UserIDContextKey, "user-a")
		ctx = types.WithCaller(ctx, types.Caller{TenantID: 1, UserID: "user-a", Role: types.TenantRoleOwner})
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	group := r.Group("/api/v1/workbench")
	group.GET("/meeting-recordings", h.List)
	group.POST("/meeting-recordings", h.Upload)
	group.POST("/meeting-recordings/mic", h.StartMic)
	group.PUT("/meeting-recordings/:id/chunks/:seq", h.PutChunk)
	group.GET("/meeting-recordings/:id/audio", h.GetAudio)
	group.POST("/meeting-recordings/:id/finalize", h.Finalize)
	group.POST("/meeting-recordings/:id/cancel", h.Cancel)
	group.GET("/meeting-recordings/:id", h.Get)
	group.PATCH("/meeting-recordings/:id", h.Rename)
	group.POST("/meeting-recordings/:id/retry", h.Retry)
	group.PUT("/meeting-recordings/:id/speakers", h.RenameSpeakers)
	group.DELETE("/meeting-recordings/:id", h.Delete)

	return &meetingFixture{engine: r, repo: repo, files: files, queue: queue, guard: guard}
}

// multipartUpload 组装一个带 file 与若干表单字段的 multipart 请求。
func multipartUpload(
	t *testing.T, method, path, fileName, formFile string, fields map[string]string,
) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range fields {
		require.NoError(t, writer.WriteField(key, value))
	}
	if formFile != "" {
		part, err := writer.CreateFormFile("file", fileName)
		require.NoError(t, err)
		_, err = part.Write([]byte(formFile))
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())

	req := httptest.NewRequest(method, path, &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

// 上传缺 item_id 时必须 400，且不落任何记录（否则会留下没有归属的孤儿音频）。
func TestMeetingUploadWithoutItemIDReturns400(t *testing.T) {
	f := newMeetingFixture(t)
	req := multipartUpload(t, http.MethodPost, "/api/v1/workbench/meeting-recordings",
		"meeting.wav", "RIFF....", map[string]string{"title": "周会"})

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code, "body=%s", rec.Body.String())
	require.Empty(t, f.repo.rows, "缺 item_id 不应创建记录")
	require.Empty(t, f.files.objects, "缺 item_id 不应写入音频")
}

// 缺 file 同样 400。
func TestMeetingUploadWithoutFileReturns400(t *testing.T) {
	f := newMeetingFixture(t)
	req := multipartUpload(t, http.MethodPost, "/api/v1/workbench/meeting-recordings",
		"", "", map[string]string{"item_id": "item-a"})

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code, "body=%s", rec.Body.String())
}

// 上传成功：201，记录归属当前用户，状态直接是 queued 并入了转写任务。
//
// 旧契约（status=uploading + 入队 finalize）是死的：finalize 只服务麦克风
// 分片，对上传记录是一次空转，行会永远停在 uploading。
func TestMeetingUploadCreatesRecording(t *testing.T) {
	f := newMeetingFixture(t)
	req := multipartUpload(t, http.MethodPost, "/api/v1/workbench/meeting-recordings",
		"meeting.wav", "RIFF....", map[string]string{"item_id": "item-a", "title": "周会"})

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code, "body=%s", rec.Body.String())

	var payload struct {
		Data types.MeetingRecording `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &payload))
	require.Equal(t, "user-a", payload.Data.OwnerID)
	require.Equal(t, "item-a", payload.Data.ItemID)
	require.Equal(t, types.MeetingStatusQueued, payload.Data.Status,
		"上传后必须直接进 queued，而不是永远停在 uploading")
	require.Equal(t, []string{types.TypeMeetingTranscribe}, f.queue.types,
		"上传路径只能入队转写任务；finalize 是麦克风专属")
}

// 超过上限的请求体必须 413，且不落记录、不写存储。
//
// 这道闸在 http.MaxBytesReader 上：构造一个「1MB 上限 + 2MB 真实内容」的
// multipart，处理器读完才发现越界，响应必须是 413 而不是 400。
func TestMeetingUploadOverCapReturns413(t *testing.T) {
	f := newMeetingFixtureWithLimit(t, 1)
	blob := strings.Repeat("A", 2<<20)
	req := multipartUpload(t, http.MethodPost, "/api/v1/workbench/meeting-recordings",
		"meeting.wav", blob, map[string]string{"item_id": "item-a"})

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, req)

	require.Equal(t, http.StatusRequestEntityTooLarge, rec.Code, "body=%s", rec.Body.String())
	require.Empty(t, f.repo.rows, "超限请求不应创建记录")
	require.Empty(t, f.files.objects, "超限请求不应写入音频")
	require.Empty(t, f.queue.types, "超限请求不应入队")
}

// 读别人的录音必须 404（与「不存在」同一个响应，不泄漏存在性）。
func TestMeetingGetOtherOwnersRecordingReturns404(t *testing.T) {
	f := newMeetingFixture(t)
	f.repo.rows["other"] = &types.MeetingRecording{
		ID: "other", TenantID: 1, OwnerID: "user-b", ItemID: "item-b",
		Source: types.MeetingSourceUpload, Status: types.MeetingStatusReady,
	}

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec,
		httptest.NewRequest(http.MethodGet, "/api/v1/workbench/meeting-recordings/other", nil))

	require.Equal(t, http.StatusNotFound, rec.Code, "body=%s", rec.Body.String())
	// 消息里不能出现对方的名字/条目，否则仍然泄漏了「这条记录存在」。
	require.NotContains(t, rec.Body.String(), "user-b")
}

// 自己的录音能读到（用来证明上一条的 404 是归属判定而不是路由没挂上）。
func TestMeetingGetOwnRecordingReturns200(t *testing.T) {
	f := newMeetingFixture(t)
	f.repo.rows["mine"] = &types.MeetingRecording{
		ID: "mine", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceUpload, Status: types.MeetingStatusReady,
	}

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec,
		httptest.NewRequest(http.MethodGet, "/api/v1/workbench/meeting-recordings/mine", nil))
	require.Equal(t, http.StatusOK, rec.Code, "body=%s", rec.Body.String())
}

// speakers 的 map 类型不对必须 400，而不是静默当成空 map 后回 200。
func TestMeetingRenameSpeakersWithMalformedMapReturns400(t *testing.T) {
	f := newMeetingFixture(t)
	f.repo.rows["mine"] = &types.MeetingRecording{
		ID: "mine", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceUpload, Status: types.MeetingStatusReady,
	}

	req := httptest.NewRequest(http.MethodPut,
		"/api/v1/workbench/meeting-recordings/mine/speakers",
		strings.NewReader(`{"map":"not-an-object"}`))
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code, "body=%s", rec.Body.String())
}

// 本人的音频可流式读取：状态 200、Content-Type 取自 audio_mime、字节一致。
//
// 这条同时证明 audio_path 虽然 json:"-" 不对外暴露，但仍能被服务端读出来喂给
// 播放器——否则前端只有一个打不开的播放器。
func TestMeetingAudioStreamsOwnRecording(t *testing.T) {
	f := newMeetingFixture(t)
	f.repo.rows["mine"] = &types.MeetingRecording{
		ID: "mine", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceUpload, Status: types.MeetingStatusReady,
		AudioPath: "local://meeting/mine/audio.wav", AudioMime: "audio/wav", AudioBytes: 4,
	}
	f.files.objects["local://meeting/mine/audio.wav"] = []byte("RIFF")

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/api/v1/workbench/meeting-recordings/mine/audio", nil))

	require.Equal(t, http.StatusOK, rec.Code, "body=%s", rec.Body.String())
	require.Equal(t, "audio/wav", rec.Header().Get("Content-Type"))
	require.Equal(t, "bytes", rec.Header().Get("Accept-Ranges"))
	require.Equal(t, "inline", rec.Header().Get("Content-Disposition"))
	require.Equal(t, "RIFF", rec.Body.String(), "必须原样流出音频字节")
}

// 带 Range 的音频请求必须回 206 + Content-Range：前端点转写时间戳要跳到
// 对应秒数，只会发分段请求；若端点始终回整段 200，seek 永远落不回去。
//
// 假文件服务在这里返回可 seek 的 reader（等价于本地存储的 *os.File），
// 覆盖 handler 的 ServeContent 分支。
func TestMeetingAudioRangeRequestReturns206(t *testing.T) {
	f := newMeetingFixture(t)
	f.files.seekable = true
	f.repo.rows["mine"] = &types.MeetingRecording{
		ID: "mine", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceUpload, Status: types.MeetingStatusReady,
		AudioPath: "local://meeting/mine/audio.wav", AudioMime: "audio/wav", AudioBytes: 10,
	}
	f.files.objects["local://meeting/mine/audio.wav"] = []byte("0123456789")

	req := httptest.NewRequest(http.MethodGet,
		"/api/v1/workbench/meeting-recordings/mine/audio", nil)
	req.Header.Set("Range", "bytes=2-5")

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, req)

	require.Equal(t, http.StatusPartialContent, rec.Code, "body=%s", rec.Body.String())
	require.Equal(t, "bytes 2-5/10", rec.Header().Get("Content-Range"))
	require.Equal(t, "2345", rec.Body.String(), "只应流出请求的那 4 个字节")
	// 显式设置的 Content-Type 不能被 ServeContent 的嗅探覆盖。
	require.Equal(t, "audio/wav", rec.Header().Get("Content-Type"))
}

// 别人的音频必须 404：与详情同一套归属口径，且响应里不能出现存储路径。
func TestMeetingAudioOfOtherOwnerReturns404(t *testing.T) {
	f := newMeetingFixture(t)
	f.repo.rows["other"] = &types.MeetingRecording{
		ID: "other", TenantID: 1, OwnerID: "user-b", ItemID: "item-b",
		Source: types.MeetingSourceUpload, Status: types.MeetingStatusReady,
		AudioPath: "local://meeting/other/audio.wav", AudioMime: "audio/wav", AudioBytes: 4,
	}
	f.files.objects["local://meeting/other/audio.wav"] = []byte("RIFF")

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/api/v1/workbench/meeting-recordings/other/audio", nil))

	require.Equal(t, http.StatusNotFound, rec.Code, "body=%s", rec.Body.String())
	require.NotContains(t, rec.Body.String(), "audio.wav", "错误响应不能泄漏存储路径")
}

// 音频过期（保留期任务清空了 audio_path）→ 404 + 2400/9000 口径，
// 前端据此显示「音频已归档」，而不是拿到空字节流去喂播放器。
func TestMeetingAudioExpiredReturns404NotFoundCode(t *testing.T) {
	f := newMeetingFixture(t)
	f.repo.rows["mine"] = &types.MeetingRecording{
		ID: "mine", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceUpload, Status: types.MeetingStatusReady,
		AudioMime: "audio/wav", AudioBytes: 4, // AudioPath 为空 = 已归档
	}

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
		"/api/v1/workbench/meeting-recordings/mine/audio", nil))

	require.Equal(t, http.StatusNotFound, rec.Code, "body=%s", rec.Body.String())
	var body struct {
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), "body=%s", rec.Body.String())
	require.Equal(t, int(apperrors.ErrWorkbenchNotFound), body.Error.Code,
		"过期音频要复用 not-found 码: %s", rec.Body.String())
}

func TestMeetingRenameSpeakersPersists(t *testing.T) {
	f := newMeetingFixture(t)
	f.repo.rows["mine"] = &types.MeetingRecording{
		ID: "mine", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceUpload, Status: types.MeetingStatusReady,
	}

	req := httptest.NewRequest(http.MethodPut,
		"/api/v1/workbench/meeting-recordings/mine/speakers",
		strings.NewReader(`{"map":{"spk0":"张三"}}`))
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, "body=%s", rec.Body.String())

	var stored map[string]string
	require.NoError(t, json.Unmarshal(f.repo.rows["mine"].SpeakerMap, &stored))
	require.Equal(t, "张三", stored["spk0"])
}

// 改标题只写 title 一列：转写中的记录也能改，空标题合法。
func TestMeetingRenamePersists(t *testing.T) {
	f := newMeetingFixture(t)
	f.repo.rows["mine"] = &types.MeetingRecording{
		ID: "mine", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceMic, Status: types.MeetingStatusTranscribing, Title: "旧标题",
	}

	req := httptest.NewRequest(http.MethodPatch,
		"/api/v1/workbench/meeting-recordings/mine",
		strings.NewReader(`{"title":"  新标题  "}`))
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, "body=%s", rec.Body.String())
	require.Equal(t, "新标题", f.repo.rows["mine"].Title, "首尾空白要被去掉")
	require.Equal(t, types.MeetingStatusTranscribing, f.repo.rows["mine"].Status,
		"改名不得改动状态机")
}

// 空标题允许：前端渲染「未命名回声」，与新建时不填标题一致。
func TestMeetingRenameAcceptsEmptyTitle(t *testing.T) {
	f := newMeetingFixture(t)
	f.repo.rows["mine"] = &types.MeetingRecording{
		ID: "mine", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceMic, Status: types.MeetingStatusDraft, Title: "草稿",
	}

	req := httptest.NewRequest(http.MethodPatch,
		"/api/v1/workbench/meeting-recordings/mine", strings.NewReader(`{"title":""}`))
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, "body=%s", rec.Body.String())
	require.Empty(t, f.repo.rows["mine"].Title)
}

// 别人的记录按不存在处理：不能靠改名探测记录是否存在。
func TestMeetingRenameOthersRecordingReturns404(t *testing.T) {
	f := newMeetingFixture(t)
	f.repo.rows["theirs"] = &types.MeetingRecording{
		ID: "theirs", TenantID: 1, OwnerID: "user-b", ItemID: "item-a",
		Source: types.MeetingSourceMic, Status: types.MeetingStatusReady, Title: "别人的",
	}

	req := httptest.NewRequest(http.MethodPatch,
		"/api/v1/workbench/meeting-recordings/theirs", strings.NewReader(`{"title":"改掉"}`))
	req.Header.Set("Content-Type", "application/json")

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, req)
	require.Equal(t, http.StatusNotFound, rec.Code, "body=%s", rec.Body.String())
	require.Equal(t, "别人的", f.repo.rows["theirs"].Title)
}

// 分片超限必须 400，且不落任何对象：声明的 Content-Length 就够拒了，
// 不需要真的发 8MB（测试里也不该造那么大的 body）。
func TestMeetingPutChunkRejectsOversizedContentLength(t *testing.T) {
	f := newMeetingFixture(t)
	f.repo.rows["mine"] = &types.MeetingRecording{
		ID: "mine", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceMic, Status: types.MeetingStatusUploading,
	}

	req := multipartUpload(t, http.MethodPut,
		"/api/v1/workbench/meeting-recordings/mine/chunks/0",
		"chunk.webm", "RIFF", nil)
	// 只改声明的大小：body 仍是上面那点字节，处理器按 Content-Length 提前拒。
	req.ContentLength = int64(meetingrecording.MaxChunkBytes()) + 1

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, req)

	require.Equal(t, http.StatusBadRequest, rec.Code, "body=%s", rec.Body.String())
	require.Empty(t, f.files.objects, "超限的分片不应写入存储")
	require.Empty(t, f.repo.chunks["mine"], "超限的分片不应落行")
}

// 分片重传必须 200 幂等：同一 seq 的第二次 PUT 不得再写一个对象。
//
// 底层存储不按 key 覆盖（local 追加时间戳、对象存储自己 mint uuid），所以
// 「确定性对象名」并不能保证只落一份；服务层必须在写之前就短路。这里断言
// 两次都 200 且分片 id 相同，并且假文件服务只被调用一次。
func TestMeetingPutChunkDuplicateSeqIsIdempotent(t *testing.T) {
	f := newMeetingFixture(t)
	f.repo.rows["mine"] = &types.MeetingRecording{
		ID: "mine", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceMic, Status: types.MeetingStatusUploading,
	}

	ids := make([]string, 0, 2)
	for _, body := range []string{"RIFF-first", "RIFF-second"} {
		req := multipartUpload(t, http.MethodPut,
			"/api/v1/workbench/meeting-recordings/mine/chunks/0",
			"chunk.webm", body, map[string]string{"start_ms": "0"})
		rec := httptest.NewRecorder()
		f.engine.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, "body=%s", rec.Body.String())

		var payload struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &payload), "body=%s", rec.Body.String())
		require.NotEmpty(t, payload.Data.ID, "分片 id 不能为空: %s", rec.Body.String())
		ids = append(ids, payload.Data.ID)
	}

	require.Equal(t, 1, f.files.saves, "重传同一 seq 只能写一次对象")
	require.Len(t, f.repo.chunks["mine"], 1, "重传同一 seq 只能有一行")
	require.Equal(t, ids[0], ids[1], "两次 PUT 必须返回同一个分片 id")
}

// finalize 在分片 seq 有缺口时必须 400 并指出缺哪一片：
// 拼一份中间被挖掉 30 秒的音频比直接报错糟得多。
func TestMeetingFinalizeWithMissingSeqReturns400(t *testing.T) {
	f := newMeetingFixture(t)
	f.repo.rows["mine"] = &types.MeetingRecording{
		ID: "mine", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceMic, Status: types.MeetingStatusUploading,
	}
	f.repo.chunks["mine"] = []*types.MeetingRecordingChunk{
		{RecordingID: "mine", Seq: 0, StoragePath: "local://meeting/mine/chunk-0.webm"},
		{RecordingID: "mine", Seq: 2, StoragePath: "local://meeting/mine/chunk-2.webm"},
	}

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, httptest.NewRequest(http.MethodPost,
		"/api/v1/workbench/meeting-recordings/mine/finalize", nil))

	require.Equal(t, http.StatusBadRequest, rec.Code, "body=%s", rec.Body.String())

	// 断言 details 里的字段与值：只 contains "1" 是平凡成立的（状态码、时间戳
	// 里到处都有 1），证明不了缺失片号真的透出来了。
	var body struct {
		Error struct {
			Details struct {
				MissingSeq *int `json:"missing_seq"`
			} `json:"details"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body), "body=%s", rec.Body.String())
	require.NotNil(t, body.Error.Details.MissingSeq, "details 必须带 missing_seq: %s", rec.Body.String())
	require.Equal(t, 1, *body.Error.Details.MissingSeq, "缺失的片号应为 1: %s", rec.Body.String())
}

// 删除录音时要连分片对象一起删：否则那些对象再没有任何记录引用，
// 保留期任务也扫不到，只能永久占着存储。
func TestMeetingDeleteRemovesChunkObjects(t *testing.T) {
	f := newMeetingFixture(t)
	f.repo.rows["mine"] = &types.MeetingRecording{
		ID: "mine", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceMic, Status: types.MeetingStatusUploading,
	}
	f.files.objects["local://meeting/mine/chunk-0.webm"] = []byte("RIFF")
	f.repo.chunks["mine"] = []*types.MeetingRecordingChunk{
		{RecordingID: "mine", Seq: 0, StoragePath: "local://meeting/mine/chunk-0.webm"},
	}

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete,
		"/api/v1/workbench/meeting-recordings/mine", nil))

	require.Equal(t, http.StatusOK, rec.Code, "body=%s", rec.Body.String())
	require.Empty(t, f.files.objects, "分片对象必须随之删除")
	require.Empty(t, f.repo.chunks["mine"], "分片行必须随之删除")
}

// retry 的 scope 写错必须 400（不能让服务端偷偷重跑一小时音频）。
func TestMeetingRetryWithBadScopeReturns400(t *testing.T) {
	f := newMeetingFixture(t)
	f.repo.rows["mine"] = &types.MeetingRecording{
		ID: "mine", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceUpload, Status: types.MeetingStatusFailed,
	}

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, httptest.NewRequest(http.MethodPost,
		"/api/v1/workbench/meeting-recordings/mine/retry?scope=nope", nil))
	require.Equal(t, http.StatusBadRequest, rec.Code, "body=%s", rec.Body.String())
}

// scope=summary 但没有转写 → 400（白跑一次模型不如直接提示）。
func TestMeetingRetrySummaryWithoutTranscriptReturns400(t *testing.T) {
	f := newMeetingFixture(t)
	f.repo.rows["mine"] = &types.MeetingRecording{
		ID: "mine", TenantID: 1, OwnerID: "user-a", ItemID: "item-a",
		Source: types.MeetingSourceUpload, Status: types.MeetingStatusFailed,
	}

	rec := httptest.NewRecorder()
	f.engine.ServeHTTP(rec, httptest.NewRequest(http.MethodPost,
		"/api/v1/workbench/meeting-recordings/mine/retry?scope=summary", nil))
	require.Equal(t, http.StatusBadRequest, rec.Code, "body=%s", rec.Body.String())
}
