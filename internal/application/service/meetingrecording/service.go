// 会议录音的服务层：上传、列表、详情、删除。
//
// 与同包的 slice.go / summarize.go 分工：那些文件是纯函数与模型调用，
// 这里才碰 DB、存储与任务队列。归属口径与工作台一致 —— 租户/属主只从
// ctx 取，绝不信任请求体。
package meetingrecording

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/adapters/asrclient"
	"github.com/Tencent/WeKnora/internal/config"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// ItemGuard 是工作台条目归属的只读闸门（R7）。
//
// 只暴露一个方法：会议录音只需要确认「这个 item_id 是我的」，不需要读
// 条目内容、更不需要写。由 container 注入一个包住 workbench 仓储
// GetItemMeta 的适配器，本包因此不 import workbench 服务。
type ItemGuard interface {
	AssertOwned(ctx context.Context, tenantID uint64, ownerID, itemID string) error
}

// chatModelProvider 是纪要生成需要的模型能力面（同 workbench 的窄接口做法）。
type chatModelProvider interface {
	GetChatModel(ctx context.Context, modelID string) (chat.Chat, error)
	ListModels(ctx context.Context) ([]*types.Model, error)
}

// Service 是会议录音的业务入口。
//
// client 允许为 nil（sidecar 未启用 / 单测）：此时上传仍可落库，
// 但转写任务会立刻以 engine_unavailable 终态结束，而不是让用户以为在排队。
type Service struct {
	repo    interfaces.MeetingRecordingRepository
	files   interfaces.FileService
	queue   interfaces.TaskEnqueuer
	client  *asrclient.Client
	models  chatModelProvider
	cfg     config.MeetingRecordingConfig
	itemAPI ItemGuard
	sidecar SidecarStarter
	// hostASR 启停宿主机上的对话语音输入 ASR（SenseVoiceASR），可为 nil。
	hostASR HostASRStarter

	// 一键安装（asr_status.go）的进度状态：由后台 goroutine 写入、
	// asr-status 接口读取，必须走 installMu。
	installMu sync.Mutex
	install   ASRInstallState

	// 回音壁：文章仓储 + 智能体读取 + 会话/AgentQA 通道。
	// 三者都可能为 nil（未启用回音壁的环境），此时生成接口直接报不支持。
	echoRepo   interfaces.MeetingEchoArticleRepository
	echoAgents echoAgentProvider
	echoQA     echoSessionRunner
}

// NewService 构造服务。queue / client / models 都可以为 nil。
func NewService(
	repo interfaces.MeetingRecordingRepository,
	files interfaces.FileService,
	queue interfaces.TaskEnqueuer,
	client *asrclient.Client,
	cfg config.MeetingRecordingConfig,
) *Service {
	return &Service{
		repo: repo, files: files, queue: queue, client: client, cfg: cfg,
		// 初始为 idle：没点过安装的部署不该显示「安装失败」。
		install: ASRInstallState{State: installIdle},
	}
}

// WithItemGuard 注入条目归属闸门，返回自身便于链式装配。
//
// 未注入时上传直接拒绝：没有闸门就无法判定 item_id 是不是调用方的，
// 宁可不提供上传，也不要接受一个无法校验的归属参数。
func (s *Service) WithItemGuard(guard ItemGuard) *Service {
	s.itemAPI = guard
	return s
}

// WithChatModels 注入模型提供者（纪要生成用）。
func (s *Service) WithChatModels(provider chatModelProvider) *Service {
	s.models = provider
	return s
}

// WithEchoArticle 注入回音壁依赖：文章仓储、智能体读取、会话 + AgentQA 通道。
func (s *Service) WithEchoArticle(
	repo interfaces.MeetingEchoArticleRepository,
	agents echoAgentProvider,
	runner echoSessionRunner,
) *Service {
	s.echoRepo = repo
	s.echoAgents = agents
	s.echoQA = runner
	return s
}

// callerScope 从 ctx 取调用者的租户与用户。
//
// 与 workbench 的 callerScope 同一口径（同一个上下文键、同一套校验），
// 但不 import 那个包：两个包之间没有业务关系，为两行取值建立依赖不划算。
func callerScope(ctx context.Context) (uint64, string, error) {
	caller := types.CallerFromContext(ctx)
	if caller.TenantID == 0 {
		return 0, "", apperrors.NewUnauthorizedError("workspace context is required")
	}
	if caller.UserID == "" {
		return 0, "", apperrors.NewUnauthorizedError("user context is required")
	}
	if types.IsSyntheticUserID(caller.UserID) {
		return 0, "", apperrors.NewUnauthorizedError("meeting recording requires a real user")
	}
	return caller.TenantID, caller.UserID, nil
}

// notFound 是「不存在或不属于当前用户」的唯一出口。
func notFound(message string) error {
	if message == "" {
		message = "meeting recording not found"
	}
	return apperrors.NewWorkbenchNotFoundError(message)
}

// translateErr 把仓储的 NotFound 翻成 2400，其余原样上抛。
func translateErr(err error, message string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return notFound(message)
	}
	return err
}

// audioExtensions 是允许上传的扩展名白名单。
//
// 与 sidecar 的 MIME 白名单对齐（audio/* + mp4/mov）：ffmpeg 能解的更多，
// 但放行越多越容易收到「能传不能转」的文件，宁可在这里缩窄。
var audioExtensions = map[string]string{
	".wav":  "audio/wav",
	".mp3":  "audio/mpeg",
	".m4a":  "audio/mp4",
	".aac":  "audio/aac",
	".flac": "audio/flac",
	".ogg":  "audio/ogg",
	".amr":  "audio/amr",
	".wma":  "audio/x-ms-wma",
	".mp4":  "video/mp4",
	".mov":  "video/quicktime",
	".mkv":  "video/x-matroska",
	".webm": "audio/webm",
}

// AudioMimeFor 返回扩展名对应的 MIME；不在白名单时 ok=false。
func AudioMimeFor(name string) (string, bool) {
	mime, ok := audioExtensions[strings.ToLower(filepath.Ext(name))]
	return mime, ok
}

// maxAudioBytes 把配置的 MB 上限换成字节数；非法值退回默认 500MB。
func (s *Service) maxAudioBytes() int64 {
	limit := s.cfg.AudioMaxMB
	if limit <= 0 {
		limit = 500
	}
	return int64(limit) << 20
}

// MaxAudioBytes 暴露单条上传的体积上限给 HTTP 层。
//
// handler 必须用同一个数字包 http.MaxBytesReader：只看客户端声明的
// header.Size 挡不住伪造的声明，body 仍会被一点点读进内存。
func (s *Service) MaxAudioBytes() int64 { return s.maxAudioBytes() }

// UploadInput 是上传一个整段音频的入参。
type UploadInput struct {
	ItemID   string
	Title    string
	Language string
	Hotwords string
	FileName string
	Size     int64
	// Open 在服务端确认过扩展名与大小之后才被调用：先把 2GB 的请求拒掉，
	// 再去读它的内容。
	Open func() ([]byte, error)
}

// Upload 保存一段上传的音频并返回记录。
//
// 顺序是有意的：校验（扩展名 → 大小 → 条目归属）全部在写任何东西之前完成，
// 避免为一个注定失败的请求先落一份音频到对象存储。
//
// 不在请求路径上探测音频时长：那样得把一个最大 500MB 的文件整个写到临时文件再
// 交给 ffprobe，等于把 I/O 翻倍、把响应卡在探测上，还顺带把「建行 → 置 queued」
// 之间的竞态窗口拉长（用户更容易在这段里点取消）。上传路径因此总是以
// unknownDurationTimeout（4 小时）入队。
//
// 4 小时不是「预算」，是安全阀：一个 8 分钟的任务提前跑完完全不受它影响，而
// 慷慨的上限唯一代价是「任务真的卡死时多占一个 worker 槽位」—— 这也不可能发生，
// 因为每片调用自己带 900s 超时，队列层又是 MaxRetry(0)，不会有重试风暴。
// 反过来，把预算算小才是灾难：超时杀掉的任务写不回终态（ctx 已死），
// 行会永远停在中间态。已知时长的调用方（麦克风拼装、重试）仍然按秒算，见
// meetingTaskTimeout。
func (s *Service) Upload(ctx context.Context, in UploadInput) (*types.MeetingRecording, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.ItemID) == "" {
		return nil, apperrors.NewValidationError("item_id is required")
	}
	mime, ok := AudioMimeFor(in.FileName)
	if !ok {
		return nil, apperrors.NewValidationError("unsupported audio format").
			WithDetails(map[string]any{"file_name": in.FileName})
	}
	if in.Size <= 0 {
		return nil, apperrors.NewValidationError("file is empty")
	}
	if limit := s.maxAudioBytes(); in.Size > limit {
		return nil, apperrors.NewWorkbenchTooLarge(limit, in.Size)
	}
	if err := s.assertItem(ctx, tenantID, ownerID, in.ItemID); err != nil {
		return nil, err
	}

	data, err := in.Open()
	if err != nil {
		return nil, apperrors.NewValidationError("failed to read upload").WithDetails(err.Error())
	}
	if int64(len(data)) > s.maxAudioBytes() {
		// 头部声明的大小可以造假，读完再比一次真实长度。
		return nil, apperrors.NewWorkbenchTooLarge(s.maxAudioBytes(), int64(len(data)))
	}

	rec := s.newRecording(tenantID, ownerID, in.ItemID, in.Title, types.MeetingSourceUpload)
	rec.Language = normalizedLanguage(in.Language)
	rec.Hotwords = strings.TrimSpace(in.Hotwords)
	rec.AudioMime = mime
	rec.AudioBytes = int64(len(data))

	if s.files == nil {
		return nil, apperrors.NewServiceUnavailableError("file storage is not configured")
	}
	// 扩展名跟着存储路径走：转写时需要按原格式写临时文件，ffmpeg 靠扩展名选解复用器。
	path, err := s.files.SaveBytes(ctx, data, tenantID,
		"meeting/"+rec.ID+"/audio"+strings.ToLower(filepath.Ext(in.FileName)), false)
	if err != nil {
		return nil, apperrors.NewInternalServerError("failed to store audio").WithDetails(err.Error())
	}
	rec.AudioPath = path
	rec.AudioExpiresAt = s.expiresAt()

	if err := s.repo.CreateRecording(ctx, rec); err != nil {
		// 落库失败要把刚写的音频删掉，否则它永远没人引用。
		s.deleteAudio(ctx, path)
		return nil, apperrors.NewInternalServerError("failed to create meeting recording").WithDetails(err.Error())
	}
	// 上传路径没有分片、也不需要拼装：音频已经在存储里，直接把状态推到 queued
	// 并入队转写。这里绝不能入队 finalize —— 那个 handler 只服务麦克风分片，
	// 对上传记录是一次空转，行会永远停在 uploading（C1 的原始症状）。
	//
	// 状态与错误列在同一次写入里落库：分两步写会出现「queued 但
	// error_code 还留着上一次的值」的中间态。
	//
	// 必须带状态谓词（uploading → queued），不能再走无条件的 UpdateFields：
	// 建行（uploading）与这次写之间用户可能已经点了取消，无条件写会把 cancelled
	// 覆盖成 queued，而 queued 是非终态 —— 并发 worker 的守卫于是全部放行，
	// cancelled → ready 依旧可达。谓词与赋值在同一条 UPDATE 里，这个窗口才消失。
	fields := map[string]any{
		"status":        types.MeetingStatusQueued,
		"error_code":    "",
		"error_message": "",
	}
	written, err := s.repo.UpdateFieldsIfStatus(ctx, tenantID, ownerID, rec.ID,
		[]string{types.MeetingStatusUploading}, fields)
	if err != nil {
		// 行已经建好、音频也在：这里失败只意味着没法自动开跑，用户仍能在详情页重试。
		logger.Warnf(ctx, "meeting: mark %s queued failed: %v", rec.ID, err)
		return rec, nil
	}
	if !written {
		// 行在建行之后被推走了（取消，或别的路径已经接手）。这里绝不能入队转写：
		// 那会给一条 cancelled 的记录派一个注定要被守卫拒绝的 worker，白占槽位。
		//
		// 返回的 rec 是建行时的副本（状态仍是 uploading），调用方要拿真实状态必须
		// 重新读一次 GetRecording —— 刻意不在这里再查一遍：这条分支是异常路径，
		// HTTP 响应只需要「没成功」这个事实，详情页随后会自己轮询到真值。
		logger.Infof(ctx, "meeting: recording %s left uploading before queueing, skip transcribe", rec.ID)
		return rec, nil
	}
	rec.Status = types.MeetingStatusQueued
	rec.ErrorCode, rec.ErrorMessage = "", ""
	// 入队失败不回滚：记录已在库里，用户可以在详情页重试。
	//
	// 上传路径不再预探时长（见 Upload 顶部注释），因此这里必然走
	// meetingTaskTimeout(0) = unknownDurationTimeout 的上限预算。
	if err := s.enqueueTranscribe(ctx, rec, RetryScope{SliceIndex: -1}); err != nil {
		logger.Warnf(ctx, "meeting: enqueue transcribe for %s failed: %v", rec.ID, err)
	}
	return rec, nil
}

// newRecording 组装一条新记录。
//
// 空标题就存空串，不写死任何语言的占位名：占位名（「未命名回声」）由前端按
// 当前界面语言渲染，库里写死中文会在英文界面下露出来。
func (s *Service) newRecording(
	tenantID uint64, ownerID, itemID, title, source string,
) *types.MeetingRecording {
	now := time.Now().UTC()
	title = strings.TrimSpace(title)
	return &types.MeetingRecording{
		ID:        uuid.NewString(),
		TenantID:  tenantID,
		OwnerID:   ownerID,
		ItemID:    itemID,
		Source:    source,
		Status:    types.MeetingStatusUploading,
		Title:     title,
		Language:  "zh",
		CreatedAt: now,
		UpdatedAt: now,
	}
}

// normalizedLanguage 把空的语种补成 zh，其它给什么用什么（sidecar 自己判定）。
func normalizedLanguage(lang string) string {
	lang = strings.TrimSpace(lang)
	if lang == "" {
		return "zh"
	}
	return lang
}

// expiresAt 按保留期算音频到期时间；0 天表示永久保留，返回 nil。
func (s *Service) expiresAt() *time.Time {
	if s.cfg.RetentionDays <= 0 {
		return nil
	}
	at := time.Now().UTC().AddDate(0, 0, s.cfg.RetentionDays)
	return &at
}

// assertItem 校验工作台条目归属；没注入闸门时一律拒绝（见 WithItemGuard）。
//
// 闸门抛出的「没找到」要在这里翻成 2400 而不是原始 gorm 错误：handler 只认
// AppError，其它错误会被统一渲染成 500，越权上传就会报成服务端故障。
func (s *Service) assertItem(ctx context.Context, tenantID uint64, ownerID, itemID string) error {
	if s.itemAPI == nil {
		return apperrors.NewServiceUnavailableError("meeting recording requires workbench integration")
	}
	err := s.itemAPI.AssertOwned(ctx, tenantID, ownerID, itemID)
	if err == nil {
		return nil
	}
	if _, ok := apperrors.IsAppError(err); ok {
		return err
	}
	return notFound("workbench item not found")
}

// deleteAudio 尽力删掉一个音频对象；失败只记日志（记录已经看不到它了）。
//
// 「对象本来就不存在」按成功处理：想要的结果（存储上没有这个对象）已经成立，
// 重试它不会让任何事情变好。在本包的清理链路上，这种「删不掉的幽灵行」还会
// 永久占住队列头部，把它后面的所有到期音频一起饿死（见 cleanup.go 的退避）。
func (s *Service) deleteAudio(ctx context.Context, path string) {
	if s.files == nil || path == "" {
		return
	}
	err := s.files.DeleteFile(ctx, path)
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		return
	}
	logger.Warnf(ctx, "meeting: delete audio %s failed: %v", path, err)
}

// marshalJSON 把任意值编成 types.JSON；nil 切片编成 null，读取方按空处理。
func marshalJSON(v any) (types.JSON, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("marshal meeting json: %w", err)
	}
	return types.JSON(raw), nil
}

// unmarshalSegments 解出转写分段；空的、非法的都当没有（不报错）。
func unmarshalSegments(raw types.JSON) []types.MeetingSegment {
	if len(raw) == 0 {
		return nil
	}
	var segments []types.MeetingSegment
	if err := json.Unmarshal(raw, &segments); err != nil {
		return nil
	}
	return segments
}

// unmarshalSpeakerMap 解出说话人映射；空/非法返回空 map。
func unmarshalSpeakerMap(raw types.JSON) map[string]string {
	out := map[string]string{}
	if len(raw) == 0 {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	if out == nil {
		out = map[string]string{}
	}
	return out
}

// List 返回本人的录音列表（按创建时间倒序）。
func (s *Service) List(ctx context.Context, limit int) ([]*types.MeetingRecording, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListRecordings(ctx, tenantID, ownerID, limit)
	if err != nil {
		return nil, apperrors.NewInternalServerError("failed to list meeting recordings").
			WithDetails(err.Error())
	}
	// 草稿卡片要显示段数与累计时长；终态记录的段早已合并删除，不必查。
	for _, rec := range rows {
		if rec.Status != types.MeetingStatusDraft {
			continue
		}
		parts, listErr := s.repo.ListParts(ctx, rec.ID)
		if listErr != nil {
			logger.Warnf(ctx, "meeting: list parts of %s failed: %v", rec.ID, listErr)
			continue
		}
		fillPartStarts(parts)
		rec.Parts = parts
	}
	return rows, nil
}

// Get 读一条录音详情；越权按不存在处理。
func (s *Service) Get(ctx context.Context, id string) (*types.MeetingRecording, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	rec, err := s.repo.GetRecording(ctx, tenantID, ownerID, strings.TrimSpace(id))
	if err != nil {
		return nil, translateErr(err, "meeting recording not found")
	}
	// 草稿详情要带上段列表：抽屉据此渲染录音段、试听与删除。
	if rec.Status == types.MeetingStatusDraft {
		parts, listErr := s.repo.ListParts(ctx, rec.ID)
		if listErr != nil {
			logger.Warnf(ctx, "meeting: list parts of %s failed: %v", rec.ID, listErr)
		} else {
			fillPartStarts(parts)
			rec.Parts = parts
		}
	}
	return rec, nil
}

// maxTitleLen 是回声标题的长度上限（字符数）。
//
// 标题在列表卡片与详情页头部都是单行显示，过长会被截断成「看不出是哪一场」，
// 因此在服务端收紧成 200 字符；与说话人名字上限同一口径（校验在写库之前）。
const maxTitleLen = 200

// Rename 修改一条回声的标题。
//
// 只改 `title` 一列，不碰状态机：改名是纯展示属性，转写中的记录也应该允许改
// （用户往往在排队时就发现标题取错了）。空标题合法：前端会渲染成「未命名回声」，
// 与新建时不填标题的行为一致。
func (s *Service) Rename(ctx context.Context, id, title string) (*types.MeetingRecording, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	clean := strings.TrimSpace(title)
	if len([]rune(clean)) > maxTitleLen {
		return nil, apperrors.NewValidationError("title is too long").
			WithDetails(map[string]any{"limit": maxTitleLen})
	}
	rec, err := s.repo.GetRecording(ctx, tenantID, ownerID, strings.TrimSpace(id))
	if err != nil {
		return nil, translateErr(err, "meeting recording not found")
	}
	// 值没变就不写库：UpdateFields 会刷新 updated_at，列表里这条记录的排序
	// 与「最近改动」都会跟着动一次，而用户其实什么都没改。
	if rec.Title == clean {
		return rec, nil
	}
	if err := s.repo.UpdateFields(ctx, tenantID, ownerID, rec.ID, map[string]any{
		"title": clean,
	}); err != nil {
		return nil, translateErr(err, "meeting recording not found")
	}
	rec.Title = clean
	return rec, nil
}

// AudioStream 返回一条录音的音频字节流。
// 归属校验与详情一致；音频已过期（audio_path 被清空）时返回 not-found，
// 前端据此展示「音频已归档」而不是一个坏掉的播放器。
//
// 之所以走服务端流式转发而不是直接把存储地址给前端：audio_path 是内部存储
// 路径（json:"-"），签名 URL 也会在保留期后被清理掉，只有服务端能稳定判定
// 「这个字节流现在归不归你」。
func (s *Service) AudioStream(ctx context.Context, id string) (io.ReadCloser, string, int64, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, "", 0, err
	}
	rec, err := s.repo.GetRecording(ctx, tenantID, ownerID, strings.TrimSpace(id))
	if err != nil {
		return nil, "", 0, translateErr(err, "meeting recording not found")
	}
	// 保留期任务只清空 audio_path、保留文字。这条记录仍然可读，
	// 所以这里报 404 而不是 410：前端已经按 404「音频不可用」渲染归档态，
	// 多一个状态码只会多一条永远走不到的分支。
	if rec.AudioPath == "" {
		return nil, "", 0, notFound("meeting recording audio is not available")
	}
	if s.files == nil {
		return nil, "", 0, apperrors.NewServiceUnavailableError("file storage is not configured")
	}
	reader, err := s.files.GetFile(ctx, rec.AudioPath)
	if err != nil {
		return nil, "", 0, apperrors.NewInternalServerError("failed to read meeting audio").
			WithDetails(err.Error())
	}
	// MIME 以上传时判定的为准：扩展名可能已在落盘时被存储层改写，
	// 而 rec.AudioMime 是白名单校验过的结果。缺失时用 octet-stream 兜底，
	// 让浏览器按下载处理而不是猜一个错的解码器。
	mime := rec.AudioMime
	if mime == "" {
		mime = "application/octet-stream"
	}
	return reader, mime, rec.AudioBytes, nil
}

// Delete 软删记录并尽力删掉音频。
//
// 顺序：先软删再删文件。文件删不掉只会泄漏一份音频（保留期任务还会兜一次），
// 而反过来（先删文件、软删失败）会让用户看到一条「详情能打开、音频却没了」的记录。
//
// 「兜一次」之所以成立：软删不动 audio_path / audio_expires_at，而
// ListExpiredAudio 连已软删的行一起扫（不走 gorm 的软删条件），因此这份对象
// 仍然会出现在下一轮清理里。反过来，文件删成功之后必须立刻把 audio_path 清空
// （CAS 到读到的旧路径）：留着指针会让这行永远是清理候选，而它指向的对象已经
// 不存在了 —— 每轮都会拿到一次必然失败的删除，最终把队列头部堵死。
func (s *Service) Delete(ctx context.Context, id string) error {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return err
	}
	rec, err := s.repo.GetRecording(ctx, tenantID, ownerID, strings.TrimSpace(id))
	if err != nil {
		return translateErr(err, "meeting recording not found")
	}
	if err := s.repo.SoftDelete(ctx, tenantID, ownerID, rec.ID); err != nil {
		return translateErr(err, "meeting recording not found")
	}
	if rec.AudioPath != "" {
		s.deleteAudio(ctx, rec.AudioPath)
		// 删完对象就把指针清掉：行已经软删，留着 audio_path 只会让它成为保留期
		// 任务的候选 —— 而它指向的对象刚刚已经没了，下一轮清理会拿到一个必然
		// 失败的删除（修复前就是这样把队列头部堵死的）。清列失败只记日志：
		// 用户的删除请求已经生效，不能因为一行派生状态回写失败而报错。
		if cleared, clearErr := s.repo.ClearAudio(ctx, rec.ID, rec.AudioPath); clearErr != nil {
			logger.Warnf(ctx, "meeting: clear audio pointer of %s after delete failed: %v",
				rec.ID, clearErr)
		} else if !cleared {
			logger.Infof(ctx, "meeting: audio pointer of %s already refreshed, keep it", rec.ID)
		}
	}
	// 分片可能还没拼装完：清掉它们，避免留下无主的对象。
	//
	// 先读分片列表再删行：删完行就拿不到 storage_path 了，那些对象会永远留在
	// 存储上（没有任何记录再引用它们，保留期任务也扫不到）。删除本身是尽力的 ——
	// 单个对象删失败只记日志，不能因此让用户的删除请求失败。
	chunks, err := s.repo.ListChunks(ctx, rec.ID)
	if err != nil {
		logger.Warnf(ctx, "meeting: list chunks of %s failed: %v", rec.ID, err)
	}
	for _, chunk := range chunks {
		s.deleteAudio(ctx, chunk.StoragePath)
	}
	if err := s.repo.DeleteChunks(ctx, rec.ID); err != nil {
		logger.Warnf(ctx, "meeting: delete chunks of %s failed: %v", rec.ID, err)
	}
	// 草稿的段对象同样要回收：它们只被段行引用，保留期任务只扫 audio_path。
	parts, partsErr := s.repo.ListParts(ctx, rec.ID)
	if partsErr != nil {
		logger.Warnf(ctx, "meeting: list parts of %s failed: %v", rec.ID, partsErr)
	}
	for _, part := range parts {
		s.deleteAudio(ctx, part.StoragePath)
	}
	if err := s.repo.DeleteAllParts(ctx, rec.ID); err != nil {
		logger.Warnf(ctx, "meeting: delete parts of %s failed: %v", rec.ID, err)
	}
	return nil
}

// RetryScope 是重试范围的解析结果。
type RetryScope struct {
	// Summary 为真时只重跑纪要（要求已有转写）。
	Summary bool
	// SliceIndex >= 0 时只重跑该片。
	SliceIndex int
}

// ParseRetryScope 解析 ?scope=summary / ?scope=slice:N。
//
// 无 scope 返回零值（重跑整单）。无法识别的写法报 400 而不是静默当成整单：
// 前端拼错参数却让服务端偷偷重跑一小时音频，代价太大。
func ParseRetryScope(raw string) (RetryScope, error) {
	raw = strings.TrimSpace(raw)
	switch {
	case raw == "":
		return RetryScope{SliceIndex: -1}, nil
	case raw == "summary":
		return RetryScope{Summary: true, SliceIndex: -1}, nil
	case strings.HasPrefix(raw, "slice:"):
		var idx int
		if _, err := fmt.Sscanf(raw, "slice:%d", &idx); err != nil || idx < 0 {
			return RetryScope{}, apperrors.NewValidationError("scope must be slice:<index>").
				WithDetails(map[string]any{"scope": raw})
		}
		return RetryScope{SliceIndex: idx}, nil
	default:
		return RetryScope{}, apperrors.NewValidationError("unsupported retry scope").
			WithDetails(map[string]any{"scope": raw})
	}
}

// retryGuard 判定某个状态下能否重试。
//
// 只有终态（ready / partial / failed）可以重跑：中间态（uploading … summarizing）
// 说明已经有一个 worker 在写这一行，再入队一次会让两个 worker 同时写同一条记录，
// 后完成的那份覆盖先完成的那份，用户看到的可能是半成品纪要。
// cancelled 单独拒绝：它是用户的显式决定，恢复的方式是重新上传而不是重试。
//
// scope=summary 没有额外放宽——它同样要求终态，唯一多出来的前置条件是
// 「必须已有转写」（由调用方检查）。
func retryGuard(status string) error {
	if status == types.MeetingStatusCancelled {
		return apperrors.NewConflictError("cancelled recording cannot be retried").
			WithDetails(map[string]any{"status": status})
	}
	if !(&types.MeetingRecording{Status: status}).IsTerminal() {
		return apperrors.NewConflictError("recording is still in progress").
			WithDetails(map[string]any{"status": status})
	}
	return nil
}

// Retry 按范围重跑转写或摘要。
func (s *Service) Retry(ctx context.Context, id, rawScope string) (*types.MeetingRecording, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := ParseRetryScope(rawScope)
	if err != nil {
		return nil, err
	}
	rec, err := s.repo.GetRecording(ctx, tenantID, ownerID, strings.TrimSpace(id))
	if err != nil {
		return nil, translateErr(err, "meeting recording not found")
	}
	if scope.Summary && !rec.HasTranscript() {
		return nil, apperrors.NewValidationError("recording has no transcript to summarize").
			WithDetails(map[string]any{"recording_id": rec.ID})
	}
	if err := retryGuard(rec.Status); err != nil {
		return nil, err
	}

	next := types.MeetingStatusQueued
	if scope.Summary {
		next = types.MeetingStatusSummarizing
	}
	if err := s.repo.UpdateFields(ctx, tenantID, ownerID, rec.ID, map[string]any{
		"status":        next,
		"error_code":    "",
		"error_message": "",
	}); err != nil {
		return nil, translateErr(err, "meeting recording not found")
	}
	if err := s.enqueueTranscribe(ctx, rec, scope); err != nil {
		return nil, apperrors.NewServiceUnavailableError("failed to enqueue transcription").
			WithDetails(err.Error())
	}
	rec.Status = next
	rec.ErrorCode, rec.ErrorMessage = "", ""
	return rec, nil
}

// enqueueTranscribe 入队转写任务。
//
// 超时按音频时长算（meetingTaskTimeout）：asynq 默认 30 分钟，两小时的会议
// 切片后只要 6 片、并发 2，也早已越过这条线，任务会被无条件杀在中间。
// 时长未知（0）的调用方拿到的是上限预算，见 unknownDurationTimeout。
func (s *Service) enqueueTranscribe(ctx context.Context, rec *types.MeetingRecording, scope RetryScope) error {
	if s.queue == nil {
		return errors.New("task queue is not configured")
	}
	payload := types.MeetingTranscribePayload{
		TenantID:   rec.TenantID,
		OwnerID:    rec.OwnerID,
		Recording:  rec.ID,
		SliceIndex: scope.SliceIndex,
	}
	if scope.Summary {
		payload.Scope = "summary"
	} else if scope.SliceIndex >= 0 {
		payload.Scope = "slice"
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal transcribe payload: %w", err)
	}
	_, err = s.queue.Enqueue(asynqTask(types.TypeMeetingTranscribe, body),
		meetingTaskOptions(meetingTaskTimeout(rec.DurationMs))...)
	return err
}

// enqueueFinalize 入队拼装兜底任务（仅麦克风录音）。
//
// 上传路径刻意不调它：那条记录没有分片，音频已经在存储里，入队 finalize 只会
// 让 handler 空转一次（C1 的原始 bug 就是这样把行留在 uploading 的）。
//
// delay 是这条任务的全部意义：正常拼装走 HTTP 同步完成，兜底任务只负责捞起
// 「客户端消失了」的会话。因此它必须晚到 —— 立即入队会与客户端自己的 finalize
// 抢同一行（那份任务会在 uploading 阶段看到半截分片并触发重试），而 0 延迟
// 也意味着它救不了任何东西。
func (s *Service) enqueueFinalize(
	ctx context.Context, rec *types.MeetingRecording, delay time.Duration,
) error {
	if s.queue == nil {
		return errors.New("task queue is not configured")
	}
	body, err := json.Marshal(types.MeetingChunkFinalizePayload{
		TenantID:  rec.TenantID,
		OwnerID:   rec.OwnerID,
		Recording: rec.ID,
	})
	if err != nil {
		return fmt.Errorf("marshal finalize payload: %w", err)
	}
	opts := finalizeTaskOptions(finalizeTaskTimeout)
	if delay > 0 {
		opts = append(opts, asynq.ProcessIn(delay))
	}
	_, err = s.queue.Enqueue(asynqTask(types.TypeMeetingChunkFinalize, body), opts...)
	return err
}

// asynqTask 把已序列化的 payload 包成任务。抽出来只为让两处入队不必各自重复
// 一遍 asynq.NewTask 的类型名。
func asynqTask(taskType string, payload []byte) *asynq.Task {
	return asynq.NewTask(taskType, payload)
}

// timeNow 是更新时间戳出口（包级变量，与 probeDurationFn 同一做法）。
//
// 做成变量而不是普通函数只为一件事：兜底任务的「心跳是否还活着」判定需要一个
// 可控的时钟，否则测试只能靠 time.Sleep 去凑窗口边界。生产路径永远指向真实时钟。
var timeNow = func() time.Time { return time.Now().UTC() }

// finalizeTaskTimeout 是拼装兜底任务的固定超时。
//
// 这条任务本身不发请求、不转写，只是「确认记录还在」的一瞥，5 分钟足够；
// 真正的拼装在 HTTP 里同步做完，兜底不需要跟着音频变长。
const finalizeTaskTimeout = 5 * time.Minute

// finalizeSafetyDelay 是麦克风兜底任务延迟多久执行。
//
// 为什么是 10 分钟而不是立即：正常路径是同步 HTTP finalize，这条任务只在客户端
// 消失时才有意义。太早会与客户端自己的 finalize 抢同一行（那份任务会看到半截
// 分片、白跑一轮重试）；10 分钟足够覆盖一次「传完最后一片再点结束」的抖动，
// 又远短于用户对「录音卡住了」的容忍上限。
const finalizeSafetyDelay = 10 * time.Minute

// micLiveWindow 是「这条麦克风录音还活着」的心跳窗口。
//
// UpdateFields 每次写入都会刷新 updated_at，而 PutChunk 每接受一片就会写一次
// slice_state，所以 updated_at 实际上是一条心跳：客户端真的在录音时，它每
// MicChunkMs（30 秒）就前进一次。
//
// 取 2 分钟而不是 30 秒：客户端每 30 秒发一片，2 分钟的空白容忍三次连续丢片
// （网络抖动、切后台、浏览器掐一下定时器），又不至于让一个真的消失的客户端
// 躲过兜底 —— 10 分钟的 safety delay 内一定判得出来，而 40 分钟的会议在
// 第 10 分钟时心跳必然是新鲜的（否则它就不是「还在录」，而是真的断了）。
//
// 这个常量存在的唯一目的是修掉一个致命误判：没有它，兜底任务在最后一次重试时
// 会把一条仍在录音的长会议直接写成 failed/upload_interrupted，用户丢掉自己
// 还在开的那场会的全部转写。
const micLiveWindow = 2 * time.Minute

// micWatchdogMaxLifetime 是麦克风看门狗愿意复查多久（从记录创建算起）。
//
// 为什么是 6 小时：看门狗现在会自我续期（见 ProcessChunkFinalize），每次 10 分钟，
// 没有上限的话一条孤儿行能永远在队列上打转 —— 每隔 10 分钟醒来一次、读几行、
// 再排一份，谁都注意不到它，却一直占着队列与数据库。浏览器里录一场超过 6 小时的
// 会议不是真实场景（MediaRecorder 的 webm 分片、标签页存活、用户注意力都会先崩），
// 所以这条线之上一定是「客户端早就没了」，按放弃处理比继续等更诚实：
// 用户至少能看到 failed + 重新录音，而不是一个永远转的圈。
//
// 为什么必须独立于心跳判定：孤儿行的 updated_at 也可能看起来新鲜（客户端崩溃前
// 刚好传过一片），只看心跳就永远判不死它。
const micWatchdogMaxLifetime = 6 * time.Hour

// unknownDurationTimeout 是「时长未知」时的任务预算。
//
// 两个调用方共用它：时长探测失败（麦克风路径理论上不会，但保留兜底），以及
// 上传路径 —— 后者刻意不探时长，永远从这里入队（理由见 Upload 的注释）。
//
// 取上限而不是 30 分钟下限：我们不知道这份音频有多长，而被提前杀掉的长任务会
// 留下一条永远停在中间态、且 retryGuard 也不放行的记录（用户没有任何出路）。
// 宁可多占一会儿 worker 槽位，也不要中途杀长文件。
const unknownDurationTimeout = 4 * time.Hour

// finalizeTaskOptions 是拼装兜底任务自己的选项。
//
// 不能复用 meetingTaskOptions：那里把 MaxRetry 钉成 0（转写重试是用户的显式
// 动作），而兜底任务恰恰需要重试 —— 它的职责是等到「客户端不再发片」这个
// 事实成立，第一次看到 uploading 时有分片是正常现象。3 次足够覆盖一次
// 客户端抖动，又不会把一条坏记录长期占在队列上。
func finalizeTaskOptions(timeout time.Duration) []asynq.Option {
	return []asynq.Option{
		asynq.Queue(types.QueueMeeting),
		asynq.MaxRetry(finalizeMaxRetry),
		asynq.Timeout(timeout),
	}
}

// finalizeMaxRetry 是兜底任务的重试次数（与 ProcessChunkFinalize 的
// 「最后一次尝试」判定共用同一个数字）。
const finalizeMaxRetry = 3

// meetingTaskTimeout 按音频时长给会议任务算超时。
//
// 下限 30 分钟（与 asynq 默认一致，短音频不至于被收紧）；在此之上每 20 分钟
// 音频加一份切片预算（单片 20 分钟，但 CPU 上转写比实时慢，给 2 倍），
// 上限 4 小时防止一条坏记录把 worker 永远占住。
//
// durationMs <= 0（时长未知）时给 unknownDurationTimeout（即上限），而不是下限：
// 见那个常量的注释 —— 宁可多占槽位也不能杀掉一份未知长度的长音频。
func meetingTaskTimeout(durationMs int64) time.Duration {
	const (
		floor   = 30 * time.Minute
		ceiling = 4 * time.Hour
		// sliceBudget 是「每 20 分钟音频」的预算；2 倍实时是 CPU 上 Paraformer
		// 的保守上界，并发 2 时整体约等于实时量级。
		sliceBudget = 40 * time.Minute
		sliceMs     = int64(SliceLengthMs)
	)
	if durationMs <= 0 {
		return unknownDurationTimeout
	}
	budget := floor + time.Duration(durationMs/sliceMs)*sliceBudget
	if budget > ceiling {
		return ceiling
	}
	if budget < floor {
		return floor
	}
	return budget
}

// meetingTaskOptions 把会议任务固定投到 QueueMeeting，并钉死重试与超时。
//
// MaxRetry(0) 是刻意的：转写内部的「单次失败即降级」判断（见 pipeline.go）
// 已经把可恢复的窗口用完了，重试是用户点按钮的显式动作。留 asynq 默认的 25 次，
// 一条注定失败的记录会以串行方式把队列堵上几个小时，还把失败藏起来。
// 拼装兜底任务不用这套选项 —— 它恰恰需要重试，见 finalizeTaskOptions。
//
// 超时也必须显式给：只设 queue 一项时 asynq 会套用 30 分钟默认值，长会议
// 的任务会被静默杀掉，行永远停在中间态。
func meetingTaskOptions(timeout time.Duration) []asynq.Option {
	return []asynq.Option{
		asynq.Queue(types.QueueMeeting),
		// 队列层不重试：重试是用户的显式动作（Retry），静默重跑 25 次
		// 会让一条坏记录把整个 meeting 队列串行占住。
		asynq.MaxRetry(0),
		asynq.Timeout(timeout),
	}
}

// filepathFromLocal 从 local://<rel> 形式的存储路径还原出可读的本地绝对路径。
//
// 只认 local:// 前缀：其它后端（cos:// / ks3://）返回空串，由调用方走 GetFile
// 下载。路径里若仍带 local:// 前缀直接交给 ffmpeg，会被当成协议名而失败。
func filepathFromLocal(storagePath string) string {
	const scheme = "local://"
	if !strings.HasPrefix(storagePath, scheme) {
		return ""
	}
	rel := strings.TrimPrefix(storagePath, scheme)
	// 本地存储把 baseDir 藏在自己的实现里，这里拿不到；从工作目录拼也不可靠。
	// 因此只接受「已经是绝对路径」的形态，其余交给 GetFile —— 正确性优先于省一次拷贝。
	if filepath.IsAbs(rel) {
		return rel
	}
	return ""
}

// copyFile 复制一个文件到目标路径（同目录内的整段转写场景）。
func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("read %s: %w", src, err)
	}
	if err := os.WriteFile(dst, data, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", dst, err)
	}
	return nil
}

// writeStream 把 reader 的内容落成文件。
func writeStream(dst string, reader io.Reader) error {
	file, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, copyErr := io.Copy(file, reader); copyErr != nil {
		_ = file.Close()
		return copyErr
	}
	return file.Close()
}
