// IM 待办 HTTP 车道的服务层薄方法（子项目 B / Task 8）。
//
// 只做三件事：取调用者身份（callerScope）、校验入参、转调仓储。业务规则都在
// 仓储与识别/反馈车道里，这里不重复。
//
// 归属校验：仓储的 MarkCandidate / MarkUpdate 只按 id 更新，签名里没有租户与
// owner。为了不让一个泄漏的 id 改到别人的行，这里先用「列出本人 pending 行」
// 的方式确认 id 属于调用者，再执行标记；不在列表里一律按 404（2400）处理，
// 与其它工作台资源同一口径（不泄露存在性）。
//
// 归属扫描用独立的 todoOwnershipScanLimit（1000），不复用 UI 列表的
// todoCandidateListLimit（100）：后者是给首屏返回的展示上限，会随产品口味调整；
// 归属校验是安全判断，若共用 100 条，积压超过 100 条的用户会对自己更旧的候选/
// 变更收到假 404（明明是本人的行却改不动）。两者语义不同，故分开取常量。
package workbench

import (
	"context"
	"strings"
	"time"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

const (
	// todoCandidateListLimit 是一次候选列表最多返回的条数。候选会一直停在
	// pending 直到用户确认，太少会掩盖积压，太多则前端首屏过重。
	todoCandidateListLimit = 100
	// todoOwnershipScanLimit 是归属校验时「列出本人 pending 行」的上限，只用于
	// MarkTodoCandidate / MarkTodoUpdateApplied 里的 verify-ownership 查询，
	// 不影响 ListTodoCandidates 的展示上限。取 1000 而不是 100：归属校验是安全
	// 判断，用户积压超过 100 条时，用 100 去扫会让更旧的本人行被判成 404
	// （假 404）。1000 条足以覆盖单个用户的正常积压，同时给这条同步查询一个
	// 明确的硬上限，避免有人把 pending 表堆成无界扫描。
	todoOwnershipScanLimit = 1000
	// todoMirrorRowsMax 是一次镜像同步最多接受的行数。整表上报可能几百行，
	// 超过这个量说明调用方传错了（例如把整库当一张表）。
	todoMirrorRowsMax = 500
	// todoMirrorTitleMaxRunes / todoMirrorFieldMaxRunes 限制入库字段长度，
	// 与表的 varchar 上限对齐，避免一条超长标题把整批同步写失败。
	todoMirrorTitleMaxRunes = 200
	todoMirrorFieldMaxRunes = 64
	// todoMirrorDueDateMaxRunes 对应 due_date 的 varchar(16)（YYYY-MM-DD）。
	todoMirrorDueDateMaxRunes = 16
)

// MirrorRow 是前端「同步到提醒」上报的一行纯字段。
//
// 服务端不解析 Y.Doc：状态、优先级、截止日期都是前端算好的短字符串，原样存，
// 只有 RemindAt 参与到期扫描。
type MirrorRow struct {
	RowID    string
	Title    string
	Status   string
	Priority string
	DueDate  string
	RemindAt time.Time
}

// todoStore 取待办仓储；未装配时按「功能不可用」处理（503），而不是静默返回空。
//
// 与识别车道的降级口径不同：识别是对话旁路，缺仓储要静默跳过；HTTP 车道是
// 用户主动点击，必须明确告诉他后端还没就绪。
func (s *AIService) todoStore() (interfaces.WorkbenchTodoRepository, error) {
	if s == nil || s.todoRepo == nil {
		return nil, apperrors.NewServiceUnavailableError("workbench todo storage is not configured")
	}
	return s.todoRepo, nil
}

// ListTodoCandidates 返回调用者本人待确认的候选（新→旧，最多 100 条）。
func (s *AIService) ListTodoCandidates(
	ctx context.Context,
) ([]*types.WorkbenchTodoCandidate, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	repo, err := s.todoStore()
	if err != nil {
		return nil, err
	}
	return repo.ListCandidates(
		ctx, tenantID, ownerID, types.WorkbenchTodoPending, todoCandidateListLimit,
	)
}

// MarkTodoCandidate 把本人的一条 pending 候选标成 consumed 或 dismissed。
//
// 只接受这两个目标状态：pending 由识别车道负责，applied 是变更补丁的语义，
// 让调用方随意写状态会把状态机弄脏。
func (s *AIService) MarkTodoCandidate(ctx context.Context, id, status string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return apperrors.NewBadRequestError("candidate id is required")
	}
	if status != types.WorkbenchTodoConsumed && status != types.WorkbenchTodoDismissed {
		return apperrors.NewBadRequestError("candidate status must be consumed or dismissed")
	}
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return err
	}
	repo, err := s.todoStore()
	if err != nil {
		return err
	}
	pending, err := repo.ListCandidates(
		ctx, tenantID, ownerID, types.WorkbenchTodoPending, todoOwnershipScanLimit,
	)
	if err != nil {
		return err
	}
	if !containsCandidate(pending, id) {
		return notFound("todo candidate not found")
	}
	return repo.MarkCandidate(ctx, id, status, time.Now())
}

// SyncTodoMirror 用一次上报覆盖本人某张表（item）的提醒镜像。
//
// 逐行 Upsert（按 tenant+owner+item+row 唯一），因此重复上报是幂等的；
// 上报里没出现的旧行不会被删——删除由前端显式做（本任务没有该端点）。
func (s *AIService) SyncTodoMirror(ctx context.Context, itemID string, rows []MirrorRow) error {
	itemID = strings.TrimSpace(itemID)
	if itemID == "" {
		return apperrors.NewBadRequestError("item_id is required")
	}
	if len(rows) > todoMirrorRowsMax {
		return apperrors.NewBadRequestError("too many mirror rows")
	}
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return err
	}
	repo, err := s.todoStore()
	if err != nil {
		return err
	}
	now := time.Now()
	for _, row := range rows {
		rowID := strings.TrimSpace(row.RowID)
		if rowID == "" {
			return apperrors.NewBadRequestError("mirror row_id is required")
		}
		mirror := &types.WorkbenchTodoMirror{
			ID:       uuid.NewString(),
			TenantID: tenantID,
			OwnerID:  ownerID,
			ItemID:   itemID,
			RowID:    rowID,
			Title:    clipRunes(strings.TrimSpace(row.Title), todoMirrorTitleMaxRunes),
			Status:   clipRunes(strings.TrimSpace(row.Status), todoMirrorFieldMaxRunes),
			Priority: clipRunes(strings.TrimSpace(row.Priority), todoMirrorFieldMaxRunes),
			DueDate:  clipRunes(strings.TrimSpace(row.DueDate), todoMirrorDueDateMaxRunes),
			RemindAt: row.RemindAt,
			SyncedAt: now,
		}
		if err := repo.UpsertMirror(ctx, mirror); err != nil {
			return err
		}
	}
	return nil
}

// ListTodoUpdates 返回本人某张表待应用的变更（新→旧）。
//
// itemID 允许为空：仓储把空 item 当作「没有关联表的行」，按完整键隔离，
// 不会退化成「所有表」。
func (s *AIService) ListTodoUpdates(
	ctx context.Context, itemID string,
) ([]*types.WorkbenchTodoUpdate, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	repo, err := s.todoStore()
	if err != nil {
		return nil, err
	}
	return repo.ListUpdates(
		ctx, tenantID, ownerID, strings.TrimSpace(itemID), types.WorkbenchTodoPending,
	)
}

// ListTodoUpdatesAll 跨表列出本人的变更（最新优先），供记录页展示。
func (s *AIService) ListTodoUpdatesAll(
	ctx context.Context,
) ([]*types.WorkbenchTodoUpdate, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	repo, err := s.todoStore()
	if err != nil {
		return nil, err
	}
	return repo.ListUpdatesByOwner(ctx, tenantID, ownerID, "", 200)
}

// ListTodoMirrors 全量列出本人的提醒镜像（不限状态），最新优先，供记录页展示。
func (s *AIService) ListTodoMirrors(
	ctx context.Context,
) ([]*types.WorkbenchTodoMirror, error) {
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return nil, err
	}
	repo, err := s.todoStore()
	if err != nil {
		return nil, err
	}
	return repo.ListMirrors(ctx, tenantID, ownerID, 200)
}

// MarkTodoUpdateApplied 把本人的一条 pending 变更标成 applied。
//
// itemID 是归属校验的必需输入：MarkUpdate 只按 id 更新，没有它就列不出
// 本人的 pending 集合，也就无法挡住跨用户的 id。列表本身很小（单表积压），
// 这点代价换来「泄漏的 id 改不动别人的行」是值得的。
func (s *AIService) MarkTodoUpdateApplied(ctx context.Context, itemID, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return apperrors.NewBadRequestError("update id is required")
	}
	tenantID, ownerID, err := callerScope(ctx)
	if err != nil {
		return err
	}
	repo, err := s.todoStore()
	if err != nil {
		return err
	}
	pending, err := repo.ListUpdates(
		ctx, tenantID, ownerID, strings.TrimSpace(itemID), types.WorkbenchTodoPending,
	)
	if err != nil {
		return err
	}
	if !containsUpdate(pending, id) {
		return notFound("todo update not found")
	}
	return repo.MarkUpdate(ctx, id, types.WorkbenchTodoApplied, time.Now())
}

// containsCandidate 报告 id 是否在本人 pending 候选里（nil 安全）。
func containsCandidate(rows []*types.WorkbenchTodoCandidate, id string) bool {
	for _, row := range rows {
		if row != nil && row.ID == id {
			return true
		}
	}
	return false
}

// containsUpdate 报告 id 是否在本人 pending 变更里（nil 安全）。
func containsUpdate(rows []*types.WorkbenchTodoUpdate, id string) bool {
	for _, row := range rows {
		if row != nil && row.ID == id {
			return true
		}
	}
	return false
}
