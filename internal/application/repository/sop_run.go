package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

// 编译期断言：运行仓储实现必须满足接口契约（T12–T24 的消费面）。
var _ interfaces.SopRunRepository = (*SopRunRepo)(nil)

// SopRunFilter 是 types.SopRunFilter 的包内别名：消费方（T16 触发派发等）习惯按
// repository.SopRunFilter 书写，而接口定义在 interfaces 包、不能反向 import 本包。
type SopRunFilter = types.SopRunFilter

// sopClaimAttempts 是单次 ClaimDue 在「抢输了」时的重试上限：并发调度器抢同一条
// queued run 时，落败方换个候选再试，避免一轮就空手而归。
const sopClaimAttempts = 16

// systemRunCreator 是历史/定时派发写进 sop_runs.created_by 的系统占位账号
// （与 service/sop 的 systemTriggerUser 同口径）。
const systemRunCreator = "system"

// SopRunRepo 是 SOP 运行、节点运行与产物的 GORM 实现。
//
// 不变式：
//   - 每条查询都带 tenant_id（GetRun 的 tenantID==0 是引擎内部直通分支，仅供调度器/执行器
//     使用，不得由 HTTP handler 传入未解析的租户 id）；
//   - 认领是 CAS：只有真正把 status 从 queued 改成 running 的一方拿得到（PG 以
//     UPDATE…RETURNING 回传的 id 为准，SQLite 以条件更新的 RowsAffected 为准），
//     并发调度器不可能双重认领；
//   - sop_node_runs 无软删：运行历史不可变，重跑走 ResetNodes 改状态。
type SopRunRepo struct{ db *gorm.DB }

// NewSopRunRepo 构造 SOP 运行仓储。
func NewSopRunRepo(db *gorm.DB) *SopRunRepo { return &SopRunRepo{db: db} }

// CreateRun 插入运行：状态/时间戳/JSON 列默认值由模型 BeforeCreate 补齐。
func (r *SopRunRepo) CreateRun(ctx context.Context, run *types.SopRun) error {
	return r.db.WithContext(ctx).Create(run).Error
}

// GetRun 按 (租户, id) 取运行；查不到返回 gorm.ErrRecordNotFound。
//
// tenantID == 0 保留给引擎内部使用：调度器/执行器没有租户上下文，按 id 直通读取，
// 返回的行仍带真实 TenantID，因此后续写路径（UpdateRun 等）照常按租户收口。与
// ListRuns 的 tenantID==0 同为引擎内部的跨租户读入口，HTTP handler 绝不得把未解析
// 成功（仍为 0）的租户 id 转发进来，否则等于绕过租户隔离；handler 应在进仓储前
// 校验租户缺失并直接返回 400。
func (r *SopRunRepo) GetRun(ctx context.Context, tenantID uint64, id string) (*types.SopRun, error) {
	var run types.SopRun
	q := r.db.WithContext(ctx)
	if tenantID == 0 {
		q = q.Where("id = ?", id)
	} else {
		q = q.Where("tenant_id = ? AND id = ?", tenantID, id)
	}
	err := q.First(&run).Error
	return &run, err
}

// ListRuns 按过滤条件分页列运行（created_at 倒序，最新在前）。
// 过滤在 SQL 内完成；PageSize<=0 表示不分页。
//
// tenantID == 0 与 GetRun 同口径：保留给引擎内部（调度器没有租户上下文，需按状态
// 扫描全部租户的 waiting 运行做重启恢复与审批超时清扫），返回的行仍带真实
// TenantID；HTTP handler 不得转发未解析成功的租户 id。
func (r *SopRunRepo) ListRuns(
	ctx context.Context, tenantID uint64, f types.SopRunFilter, page, pageSize int,
) ([]types.SopRun, error) {
	q := r.applyRunFilter(r.db.WithContext(ctx), tenantID, f)
	if pageSize > 0 {
		if page <= 0 {
			page = 1
		}
		q = q.Offset((page - 1) * pageSize).Limit(pageSize)
	}
	var list []types.SopRun
	err := q.Order("created_at DESC, id DESC").Find(&list).Error
	return list, err
}

// StatItemArtifacts 统计某事项产物的文件数、总大小与最近产出时间。
// onlySucceeded=true 时只算成功轮次，不区分触发方式（手动跑通的一轮同样是成功轮次）。
func (r *SopRunRepo) StatItemArtifacts(
	ctx context.Context, tenantID uint64, itemID string, onlySucceeded bool,
) (*types.SopItemArtifactStat, error) {
	stat := &types.SopItemArtifactStat{}
	q := r.db.WithContext(ctx).Table("sop_artifacts AS a").
		Joins("JOIN sop_runs AS r ON r.id = a.run_id").
		Where("a.deleted_at IS NULL AND r.deleted_at IS NULL").
		Where("r.tenant_id = ? AND r.item_id = ?", tenantID, itemID)
	if onlySucceeded {
		q = q.Where("r.status = ?", types.SopRunSucceeded)
	}
	err := q.Select("COUNT(a.id) AS file_count, COALESCE(SUM(a.size), 0) AS total_size, MAX(a.created_at) AS latest_at").
		Scan(stat).Error
	if err != nil {
		return nil, err
	}
	return stat, nil
}

// CountArtifactsByItem 按事项统计产物文件数（一次查询覆盖整个项目，避免逐行统计）。
// CountArtifactsByItem 按事项统计产物数，并区分来源：main=人工主线轮次、scheduled=定时轮次。
//
// 与「执行情况」同一套切分口径（见 ItemService.aggregateRuns）：事项侧只看主线产物，
// 定时清单只看定时产物，两边不重复计。两次统计共用一次分组查询，不随行数放大。
func (r *SopRunRepo) CountArtifactsByItem(
	ctx context.Context, tenantID uint64, projectID string,
) (main map[string]int64, scheduled map[string]int64, err error) {
	type row struct {
		ItemID     string
		MainTotal  int64
		SchedTotal int64
	}
	rows := make([]row, 0, 16)
	err = r.db.WithContext(ctx).Table("sop_artifacts AS a").
		Joins("JOIN sop_runs AS r ON r.id = a.run_id").
		Where("a.deleted_at IS NULL AND r.deleted_at IS NULL").
		Where("r.tenant_id = ? AND r.project_id = ?", tenantID, projectID).
		Select(`r.item_id AS item_id,
			COUNT(CASE WHEN r.trigger_kind = ? THEN a.id END) AS sched_total,
			COUNT(CASE WHEN r.trigger_kind <> ? THEN a.id END) AS main_total`,
			types.SopRunTriggerItemSchedule, types.SopRunTriggerItemSchedule).
		Group("r.item_id").
		Scan(&rows).Error
	if err != nil {
		return nil, nil, err
	}
	main = make(map[string]int64, len(rows))
	scheduled = make(map[string]int64, len(rows))
	for _, it := range rows {
		if it.ItemID == "" {
			continue
		}
		main[it.ItemID] = it.MainTotal
		scheduled[it.ItemID] = it.SchedTotal
	}
	return main, scheduled, nil
}

// CountRuns 返回与 ListRuns 同口径的命中总数（运行记录页分页用）。
func (r *SopRunRepo) CountRuns(
	ctx context.Context, tenantID uint64, f types.SopRunFilter,
) (int64, error) {
	var total int64
	q := r.applyRunFilter(r.db.WithContext(ctx).Model(&types.SopRun{}), tenantID, f)
	err := q.Count(&total).Error
	return total, err
}

// applyRunFilter 把过滤条件拼到查询上：ListRuns 与 CountRuns 必须共用，
// 否则「共 N 条」与实际列表会对不上。
func (r *SopRunRepo) applyRunFilter(
	q *gorm.DB, tenantID uint64, f types.SopRunFilter,
) *gorm.DB {
	if tenantID != 0 {
		q = q.Where("tenant_id = ?", tenantID)
	}
	if f.ProjectID != "" {
		q = q.Where("project_id = ?", f.ProjectID)
	}
	if f.ItemID != "" {
		q = q.Where("item_id = ?", f.ItemID)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.TemplateID != "" {
		q = q.Where("template_id = ?", f.TemplateID)
	}
	if f.TriggerKind != "" {
		q = q.Where("trigger_kind = ?", f.TriggerKind)
	}
	if len(f.ExcludeTriggerKinds) > 0 {
		// 定时轮次与主线轮次分开统计：事项侧排除 item_schedule，定时侧只取它。
		q = q.Where("trigger_kind NOT IN ?", f.ExcludeTriggerKinds)
	}
	if f.StartedAfter != nil {
		q = q.Where("started_at >= ?", *f.StartedAfter)
	}
	if f.StartedBefore != nil {
		q = q.Where("started_at <= ?", *f.StartedBefore)
	}
	if f.Q != "" {
		// 运行记录页的检索框同时匹配运行 id 与事项标题：标题走子查询，
		// 避免 join 影响分页/计数（一条运行只对应一个事项）。
		like := "%" + strings.ToLower(escapeLike(f.Q)) + "%"
		q = q.Where(
			"LOWER(id) LIKE ? ESCAPE ? OR item_id IN ("+
				"SELECT id FROM sop_items WHERE deleted_at IS NULL AND LOWER(title) LIKE ? ESCAPE ?)",
			like, likeEscapeChar, like, likeEscapeChar,
		)
	}
	if f.CreatedBy != "" {
		// 「本人发起」口径：历史/定时来源（SOP 任务、事项定时）可能把创建者写成
		// system 占位，这类运行按事项归属（创建者/负责人/定时负责人）认领，否则
		// 需要审批的 SOP 任务运行不会出现在 Myra 记录页的「运行」分类里。
		q = q.Where(
			"(created_by = ? OR (created_by = ? AND item_id IN ("+
				"SELECT id FROM sop_items WHERE deleted_at IS NULL AND (created_by = ? OR owner = ? OR schedule_owner = ?))))",
			f.CreatedBy, systemRunCreator, f.CreatedBy, f.CreatedBy, f.CreatedBy,
		)
	}
	return q
}

// sopRunUpdateColumns 是 UpdateRun 允许写入的列白名单（运行态字段）。
//
// 其余列一律不由 UpdateRun 改动：
//   - tenant_id/template_id/revision_id/workflow_snapshot/project_id/item_id/parent_run_id/
//     trigger_kind/trigger_ref_id/created_by/created_at：归属与创建态，运行期恒不可变
//     （被 DTO 零值冲掉会让运行与事项/模板失联，或跨租户改写）；
//   - deleted_at：软删不走本方法。
var sopRunUpdateColumns = []string{
	"status", "input", "human_context", "project_context", "workspace_dir",
	"lease_until", "heartbeat_at", "cancel_requested", "pause_requested",
	"usage", "execution_duration_ms", "error", "started_at", "finished_at", "updated_at",
}

// UpdateRun 只写运行态列白名单，条件强制拼接 tenant_id（未命中返回 gorm.ErrRecordNotFound）。
//
// 引擎从 GetRun(0) 拿到的行带真实 TenantID，因此内部写路径同样按租户收口；
// 跨租户拿着同一 id 的结构体无法改到别人的运行。
func (r *SopRunRepo) UpdateRun(ctx context.Context, run *types.SopRun) error {
	if run == nil {
		return gorm.ErrRecordNotFound
	}
	if run.Input == nil {
		run.Input = map[string]any{}
	}
	if run.HumanContext == nil {
		run.HumanContext = []types.SopHumanContextEntry{}
	}
	run.UpdatedAt = time.Now()
	res := r.db.WithContext(ctx).Model(&types.SopRun{}).
		Where("id = ? AND tenant_id = ?", run.ID, run.TenantID).
		Select(sopRunUpdateColumns).
		Updates(run)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// AppendHumanContextOnce 幂等追加一条人工上下文（审批超时提醒的「先占位、再通知」）。
//
// 去重键是条目的 (Source, NodeID)：库里已有同键条目时返回 (false, nil)，说明别的
// 副本或上一轮已占过位；读到快照后以 updated_at 做乐观 CAS，落败同样返回
// (false, nil)——下一轮清扫（2 秒后）会重新读行再判断，既不丢提醒也不重复提醒。
//
// 只写 human_context 与 updated_at 两列：调用方手里的运行快照可能已落后，整行回写
// 会把调度器同时改动的 status/lease_until 等列冲回旧值。
func (r *SopRunRepo) AppendHumanContextOnce(
	ctx context.Context, tenantID uint64, runID string, entry types.SopHumanContextEntry,
) (bool, error) {
	db := r.db.WithContext(ctx)
	var snap types.SopRun
	q := db.Select("id", "tenant_id", "human_context", "updated_at")
	if tenantID == 0 {
		q = q.Where("id = ?", runID)
	} else {
		q = q.Where("tenant_id = ? AND id = ?", tenantID, runID)
	}
	if err := q.First(&snap).Error; err != nil {
		return false, err
	}
	for _, h := range snap.HumanContext {
		if h.Source == entry.Source && h.NodeID == entry.NodeID {
			return false, nil
		}
	}

	next := make([]types.SopHumanContextEntry, 0, len(snap.HumanContext)+1)
	next = append(next, snap.HumanContext...)
	next = append(next, entry)
	res := db.Model(&types.SopRun{}).
		Select("human_context", "updated_at").
		Where("id = ? AND tenant_id = ? AND updated_at = ?", runID, snap.TenantID, snap.UpdatedAt).
		Updates(types.SopRun{HumanContext: next, UpdatedAt: time.Now()})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// ClaimDue 以 CAS 认领一个 queued run 并转 running、写入租约。
//
// 并发正确性：只有真正把 status 从 queued 改成 running 的调用方（RowsAffected>0 /
// RETURNING 有行）拿到该 run；落败方换个候选重试，候选耗尽返回 (nil, nil)。
// PostgreSQL 用单条 UPDATE…RETURNING 完成「选最新一条 + 条件更新」，SQLite 不支持
// 同样的行锁语义，退化为「先读候选 → WHERE status='queued' 条件更新」，两条语句各自
// 自动提交（不进事务，避免共享缓存下的读锁升级死锁），更新语句本身就是 CAS。
func (r *SopRunRepo) ClaimDue(ctx context.Context, leaseUntil time.Time) (*types.SopRun, error) {
	for attempt := 0; attempt < sopClaimAttempts; attempt++ {
		claimed, retry, err := r.claimOnce(ctx, leaseUntil)
		if err != nil {
			return nil, err
		}
		if claimed != nil {
			return claimed, nil
		}
		if !retry {
			return nil, nil
		}
	}
	// 连续抢输（高并发下极端情况）：本轮空手，下一轮调度再试。
	return nil, nil
}

// claimOnce 尝试认领一次；retry 表示「候选还在但已被别人抢走」，值得再试。
func (r *SopRunRepo) claimOnce(
	ctx context.Context, leaseUntil time.Time,
) (claimed *types.SopRun, retry bool, err error) {
	db := r.db.WithContext(ctx)
	now := time.Now()
	if db.Dialector.Name() == "postgres" {
		return r.claimPostgres(ctx, leaseUntil, now)
	}

	var candidate types.SopRun
	findErr := db.Where("status = ? AND deleted_at IS NULL", types.SopRunQueued).
		Order("created_at ASC, id ASC").First(&candidate).Error
	if errors.Is(findErr, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if findErr != nil {
		return nil, false, findErr
	}
	res := db.Model(&types.SopRun{}).
		Where("id = ? AND status = ? AND deleted_at IS NULL", candidate.ID, types.SopRunQueued).
		Updates(map[string]any{
			"status":       types.SopRunRunning,
			"lease_until":  leaseUntil,
			"heartbeat_at": now,
			"started_at":   gorm.Expr("COALESCE(started_at, ?)", now),
			"updated_at":   now,
		})
	if res.Error != nil {
		return nil, false, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, true, nil
	}
	candidate.Status = types.SopRunRunning
	candidate.LeaseUntil = &leaseUntil
	candidate.HeartbeatAt = &now
	if candidate.StartedAt == nil {
		candidate.StartedAt = &now
	}
	candidate.UpdatedAt = now
	return &candidate, false, nil
}

// claimDecision 依据 PG `UPDATE … RETURNING id` 的执行结果判定认领成败。
//
// 判据只看 RETURNING 回传的 id（claimedID），不看 res.RowsAffected：GORM 对
// `UPDATE … RETURNING` + Scan 的 RowsAffected 跨驱动/版本并不可靠，可能出现
// RowsAffected==0 而 claimedID 已填的情况。若按 RowsAffected 判负，真正抢到的一行
// 会被判成「抢输了」，调用方重新数 pending 得 0 后返回 (nil, nil)，run 就卡在
// running、租约没人续，直到 ExpireLeases 才被回收为 failed。
//
// 返回 won=true 表示本调用方拿到了该行；won=false 且 err==nil 表示没拿到，
// 此时由调用方数 pending 决定是否重试（候选还在就 retry）。res.RowsAffected
// 有意不参与判定，仅为让调用点显式表明「RETURNING 行才是判据」。
func claimDecision(claimedID string, res *gorm.DB) (won bool, err error) {
	if res != nil && res.Error != nil {
		return false, res.Error
	}
	return claimedID != "", nil
}

// claimPostgres 用一条 UPDATE…RETURNING 完成认领：子查询挑最老的 queued，
// 外层 WHERE status='queued' 保证并发下只有一方拿到（另一方重评估后 0 行）。
// 成功判据见 claimDecision（RETURNING 有行，而非 RowsAffected）；返回 (nil,nil,nil)
// 由调用方区分「没有候选」与「抢输了」：判负时先探一次 pending 再决定是否重试。
func (r *SopRunRepo) claimPostgres(
	ctx context.Context, leaseUntil, now time.Time,
) (*types.SopRun, bool, error) {
	db := r.db.WithContext(ctx)
	var claimedID string
	res := db.Raw(`UPDATE sop_runs
		SET status = ?, lease_until = ?, heartbeat_at = ?, started_at = COALESCE(started_at, ?), updated_at = ?
		WHERE id = (SELECT id FROM sop_runs
			WHERE status = ? AND deleted_at IS NULL
			ORDER BY created_at ASC, id ASC LIMIT 1)
		  AND status = ? AND deleted_at IS NULL
		RETURNING id`,
		types.SopRunRunning, leaseUntil, now, now, now, types.SopRunQueued, types.SopRunQueued).
		Scan(&claimedID)
	won, err := claimDecision(claimedID, res)
	if err != nil {
		return nil, false, err
	}
	if !won {
		var pending int64
		if err := db.Model(&types.SopRun{}).
			Where("status = ? AND deleted_at IS NULL", types.SopRunQueued).Count(&pending).Error; err != nil {
			return nil, false, err
		}
		return nil, pending > 0, nil
	}
	run, err := r.GetRun(ctx, 0, claimedID)
	if err != nil {
		return nil, false, err
	}
	return run, false, nil
}

// Heartbeat 续租：刷新 lease_until 与 heartbeat_at。
// 只按 id 更新（执行中的实例已持有该 run，租约续期不改变归属）。
func (r *SopRunRepo) Heartbeat(ctx context.Context, runID string, leaseUntil time.Time) error {
	return r.db.WithContext(ctx).Model(&types.SopRun{}).
		Where("id = ? AND deleted_at IS NULL", runID).
		Updates(map[string]any{
			"lease_until":  leaseUntil,
			"heartbeat_at": time.Now(),
			"updated_at":   time.Now(),
		}).Error
}

// sopLeaseExpiredError 是回收文案：进程崩溃后租约过期，运行可重试。
const sopLeaseExpiredError = "执行租约过期（进程崩溃回收），可重试"

// ExpireLeases 回收租约过期的 running/waiting 运行。
//
// 分成两条路径，顺序不可颠倒：
//  1. cancel_requested=true 的行收口为 cancelled（先把它在途节点一并取消）——取消
//     请求已经落库、但推进协程在收口前崩溃时，不能让「取消」被租约回收写成 failed
//     （取消不是失败）。这一步放在仓储里，是因为调度器每轮只能看到条数，看不到
//     「哪些行是取消标记」；在引擎侧再扫一遍 failed 行会把整张失败表拉进内存。
//  2. 其余过期行标记 failed 并写回收原因。
//
// 返回两条路径实际回收的条数之和（调度器用于日志）。
func (r *SopRunRepo) ExpireLeases(ctx context.Context, now time.Time) (int64, error) {
	n, _, err := r.ExpireLeasesWithRuns(ctx, now)
	return n, err
}

// ExpireLeasesWithRuns 与 ExpireLeases 同语义，额外返回本次被判 failed 的运行行。
//
// 为什么需要行而不只是条数：租约回收没有推进协程，引擎收口回调（黑板摘要、
// 定时事项连败计数）只在这条路径上补不了。取消路径不返回——取消不是失败，
// 与引擎 OnRunFinal 的口径一致。
func (r *SopRunRepo) ExpireLeasesWithRuns(
	ctx context.Context, now time.Time,
) (int64, []*types.SopRun, error) {
	db := r.db.WithContext(ctx)
	expired := func() *gorm.DB {
		return db.Model(&types.SopRun{}).
			Where("status IN ? AND lease_until IS NOT NULL AND lease_until < ? AND deleted_at IS NULL",
				[]string{types.SopRunRunning, types.SopRunWaiting}, now)
	}
	// 1a. 先取消取消标记运行的未终态节点（子查询必须能在运行改状态之前命中这些行）。
	cancelScope := func() *gorm.DB {
		return db.Model(&types.SopRun{}).Select("id").
			Where("cancel_requested = ? AND status IN ? AND lease_until IS NOT NULL AND lease_until < ? AND deleted_at IS NULL",
				true, []string{types.SopRunRunning, types.SopRunWaiting}, now)
	}
	if err := db.Model(&types.SopNodeRun{}).
		Where("run_id IN (?)", cancelScope()).
		Where("status IN ?", []string{
			types.SopNodePending, types.SopNodeRunning,
			types.SopNodeWaitingApproval, types.SopNodePendingInput,
		}).
		Updates(map[string]any{
			"status":      types.SopNodeCancelled,
			"finished_at": now,
			"updated_at":  now,
		}).Error; err != nil {
		return 0, nil, err
	}
	// 1b. 取消标记的运行收口为 cancelled（清标记，与引擎 finishCancelled 同口径）。
	cancelled := db.Model(&types.SopRun{}).
		Where("cancel_requested = ? AND status IN ? AND lease_until IS NOT NULL AND lease_until < ? AND deleted_at IS NULL",
			true, []string{types.SopRunRunning, types.SopRunWaiting}, now).
		Updates(map[string]any{
			"status":           types.SopRunCancelled,
			"cancel_requested": false,
			"error":            "",
			"finished_at":      now,
			"updated_at":       now,
		})
	if cancelled.Error != nil {
		return 0, nil, cancelled.Error
	}
	// 1c. 未带取消标记的过期行也要先收口节点：运行马上被判 failed，非终态节点
	// 若留在 running/pending，详情页会一直显示「仍在执行」。
	// 已开始/等待人工的节点是失败现场，置 failed 并写入回收原因（详情页红框 + 失败原因）；
	// 还没轮到的 pending 节点没跑过，不算失败，置 cancelled。
	if err := db.Model(&types.SopNodeRun{}).
		Where("run_id IN (?)", expired().Where("cancel_requested = ?", false).Select("id")).
		Where("status IN ?", []string{
			types.SopNodeRunning, types.SopNodeWaitingApproval, types.SopNodePendingInput,
		}).
		Updates(map[string]any{
			"status":      types.SopNodeFailed,
			"error":       sopLeaseExpiredError,
			"gate_reason": sopLeaseExpiredError,
			"finished_at": now,
			"updated_at":  now,
		}).Error; err != nil {
		return 0, nil, err
	}
	if err := db.Model(&types.SopNodeRun{}).
		Where("run_id IN (?)", expired().Where("cancel_requested = ?", false).Select("id")).
		Where("status = ?", types.SopNodePending).
		Updates(map[string]any{
			"status":      types.SopNodeCancelled,
			"finished_at": now,
			"updated_at":  now,
		}).Error; err != nil {
		return 0, nil, err
	}
	// 2. 其余过期行照旧回收为 failed。
	//    先取候选行再按 id 回读：不同库对时间戳的精度不同，用 finished_at = now
	//    当唯一凭据不可靠；按 id 回读还能顺带排除「读与写之间被续租救回」的行。
	var candidates []*types.SopRun
	if err := expired().Where("cancel_requested = ?", false).
		Find(&candidates).Error; err != nil {
		return cancelled.RowsAffected, nil, err
	}
	if len(candidates) == 0 {
		return cancelled.RowsAffected, nil, nil
	}
	ids := make([]string, 0, len(candidates))
	for _, c := range candidates {
		ids = append(ids, c.ID)
	}
	failed := db.Model(&types.SopRun{}).
		Where("id IN ? AND status IN ? AND cancel_requested = ? AND lease_until IS NOT NULL AND lease_until < ? AND deleted_at IS NULL",
			ids, []string{types.SopRunRunning, types.SopRunWaiting}, false, now).
		Updates(map[string]any{
			"status":      types.SopRunFailed,
			"error":       sopLeaseExpiredError,
			"finished_at": now,
			"updated_at":  now,
		})
	if failed.Error != nil {
		return cancelled.RowsAffected, nil, failed.Error
	}
	count := cancelled.RowsAffected + failed.RowsAffected
	var reclaimed []*types.SopRun
	if err := db.
		Where("id IN ? AND status = ? AND deleted_at IS NULL", ids, types.SopRunFailed).
		Find(&reclaimed).Error; err != nil {
		return count, nil, err
	}
	return count, reclaimed, nil
}

// CreateNodeRun 插入节点运行记录；(run_id, node_id) 唯一，重复返回唯一约束错误。
func (r *SopRunRepo) CreateNodeRun(ctx context.Context, nr *types.SopNodeRun) error {
	return r.db.WithContext(ctx).Create(nr).Error
}

// GetNodeRun 按 (租户, run, node) 取节点运行，查不到返回 gorm.ErrRecordNotFound。
func (r *SopRunRepo) GetNodeRun(
	ctx context.Context, tenantID uint64, runID, nodeID string,
) (*types.SopNodeRun, error) {
	var nr types.SopNodeRun
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND run_id = ? AND node_id = ?", tenantID, runID, nodeID).
		First(&nr).Error
	return &nr, err
}

// ListNodeRuns 列某次运行的全部节点记录（created_at 升序，同刻按 node_id 稳定排序）。
func (r *SopRunRepo) ListNodeRuns(
	ctx context.Context, tenantID uint64, runID string,
) ([]types.SopNodeRun, error) {
	var list []types.SopNodeRun
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND run_id = ?", tenantID, runID).
		Order("created_at ASC, node_id ASC").
		Find(&list).Error
	return list, err
}

// sopNodeRunUpdateColumns 是 UpdateNodeRun 允许写入的列白名单（节点运行态字段）。
// run_id/tenant_id/id 是归属键，创建后不可变。
var sopNodeRunUpdateColumns = []string{
	"status", "attempt", "rework_count", "output", "error", "feedback",
	"gate_result", "gate_reason", "session_id", "resume_session_id", "child_run_id",
	"route", "evidence", "usage", "started_at", "finished_at", "updated_at",
}

// UpdateNodeRun 只写节点运行态列白名单，条件强制拼接 tenant_id（未命中返回
// gorm.ErrRecordNotFound）。
func (r *SopRunRepo) UpdateNodeRun(ctx context.Context, nr *types.SopNodeRun) error {
	if nr == nil {
		return gorm.ErrRecordNotFound
	}
	nr.UpdatedAt = time.Now()
	res := r.db.WithContext(ctx).Model(&types.SopNodeRun{}).
		Where("id = ? AND tenant_id = ?", nr.ID, nr.TenantID).
		Select(sopNodeRunUpdateColumns).
		Updates(nr)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// TransitionNodeRun 以 CAS 迁移节点运行状态：只有库里当前状态仍等于 from 时才把
// status 改为 to 并写入 patch，返回是否命中（rows affected == 1）。
//
// 用途：人工审批的录取是「谁先改到谁算」，两个并发审批必须恰好一个成功；用
// UpdateNodeRun（无条件按 id 写）会让后者静默覆盖前者的节点状态，并各自落一份
// 决定文件。patch 只接受节点运行态白名单列（status 由 to 决定，patch 里的 status
// 会被 to 覆盖），归属键与创建态字段一律忽略。
func (r *SopRunRepo) TransitionNodeRun(
	ctx context.Context, tenantID uint64, runID, nodeID, from, to string, patch map[string]any,
) (bool, error) {
	cols := map[string]any{}
	for k, v := range patch {
		if k == "status" || k == "updated_at" {
			continue
		}
		for _, allowed := range sopNodeRunUpdateColumns {
			if allowed == k {
				cols[k] = v
				break
			}
		}
	}
	cols["status"] = to
	cols["updated_at"] = time.Now()
	res := r.db.WithContext(ctx).Model(&types.SopNodeRun{}).
		Where("tenant_id = ? AND run_id = ? AND node_id = ? AND status = ?",
			tenantID, runID, nodeID, from).
		Updates(cols)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// ResetNodes 把指定节点重置为 pending 并清空执行痕迹（重跑/打回共用）。
//
// 计时与用量必须清（started_at/usage），否则运行详情会把上一轮的耗时与 token
// 当成这一轮的算。会话不能一刀切：带 carry_over 的节点靠 session_id 续跑，
// 只有不在 carryOver 集合里的节点才允许清空会话。因此按两组分别 UPDATE。
func (r *SopRunRepo) ResetNodes(
	ctx context.Context, runID string, nodeIDs []string, carryOver map[string]bool,
) error {
	if len(nodeIDs) == 0 {
		return nil
	}
	var keepSession, clearSession []string
	for _, id := range nodeIDs {
		if carryOver[id] {
			keepSession = append(keepSession, id)
			continue
		}
		clearSession = append(clearSession, id)
	}
	// 用零值结构体 + 显式 Select：usage 是 serializer:json 列，走 map 更新会以
	// struct 形式直接进驱动（unsupported type）；结构体路径由 GORM 负责编码。
	fresh := &types.SopNodeRun{Status: types.SopNodePending}
	baseCols := []string{
		"status", "attempt", "output", "error", "feedback", "gate_result", "gate_reason",
		"started_at", "usage", "child_run_id", "finished_at", "updated_at", "route", "evidence",
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if len(keepSession) > 0 {
			if err := tx.Model(&types.SopNodeRun{}).
				Where("run_id = ? AND node_id IN ?", runID, keepSession).
				Select(baseCols).Updates(fresh).Error; err != nil {
				return err
			}
		}
		if len(clearSession) > 0 {
			if err := tx.Model(&types.SopNodeRun{}).
				Where("run_id = ? AND node_id IN ?", runID, clearSession).
				Select(append(baseCols, "session_id", "resume_session_id")).
				Updates(fresh).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// ResetRunForRetry 在一个事务里把运行与待重跑节点一起重置：
//
//   - 运行回 queued，清掉错误/完成时间/租约/取消与暂停标记；started_at 置 NULL，
//     由下一次 ClaimDue 的 COALESCE(started_at, now) 重新打点，execution_duration_ms
//     清零——否则最终耗时会包含两次执行之间的停机时间；
//   - 待重跑节点回 pending（ResetNodes 同口径），Attempt 归零让自动重试预算重新可用。
//
// 分两次独立写入会在中途失败时留下「节点已重置、运行仍失败」，重试按钮按下去没反应。
func (r *SopRunRepo) ResetRunForRetry(
	ctx context.Context, tenantID uint64, runID string, nodeIDs []string,
) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		res := tx.Model(&types.SopRun{}).
			Where("id = ? AND tenant_id = ?", runID, tenantID).
			Updates(map[string]any{
				"status":                types.SopRunQueued,
				"error":                 "",
				"finished_at":           nil,
				"started_at":            nil,
				"execution_duration_ms": 0,
				"lease_until":           nil,
				"heartbeat_at":          nil,
				"cancel_requested":      false,
				"pause_requested":       false,
				"updated_at":            now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		if len(nodeIDs) == 0 {
			return nil
		}
		// 清掉待重跑节点的旧产物行，避免重跑后同路径产物重复登记。
		if err := tx.Unscoped().
			Where("tenant_id = ? AND run_id = ? AND node_id IN ?", tenantID, runID, nodeIDs).
			Delete(&types.SopArtifact{}).Error; err != nil {
			return err
		}
		return tx.Model(&types.SopNodeRun{}).
			Where("run_id = ? AND node_id IN ?", runID, nodeIDs).
			Updates(map[string]any{
				"status":       types.SopNodePending,
				"attempt":      0,
				"output":       "",
				"error":        "",
				"feedback":     "",
				"gate_result":  "",
				"gate_reason":  "",
				"child_run_id": "",
				"finished_at":  nil,
				"updated_at":   now,
			}).Error
	})
}

// DeleteRunsByItem 物理删除某事项关联的全部运行（含派生子运行）及附属节点运行/产物。
//
// 事项删除后运行记录失去归属，页面上会显示「关联事项 —」且永远打不开事项；
// 这里连同节点运行（无软删）与产物一起清掉，避免留下孤儿行。返回删除的运行条数。
// itemID 为空直接返回 0：调用方漏传时绝不允许把整表运行清空。
func (r *SopRunRepo) DeleteRunsByItem(
	ctx context.Context, tenantID uint64, itemID string,
) (int64, error) {
	if itemID == "" {
		return 0, nil
	}
	ids, err := r.collectItemRunIDs(ctx, tenantID, itemID)
	if err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	var deleted int64
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("tenant_id = ? AND run_id IN ?", tenantID, ids).
			Delete(&types.SopNodeRun{}).Error; err != nil {
			return err
		}
		// 产物可能已被软删，Unscoped 确保旧行一并物理清理。
		if err := tx.Unscoped().Where("tenant_id = ? AND run_id IN ?", tenantID, ids).
			Delete(&types.SopArtifact{}).Error; err != nil {
			return err
		}
		res := tx.Unscoped().Where("tenant_id = ? AND id IN ?", tenantID, ids).
			Delete(&types.SopRun{})
		if res.Error != nil {
			return res.Error
		}
		deleted = res.RowsAffected
		return nil
	})
	return deleted, err
}

// collectItemRunIDs 取事项关联的运行 id 及其派生子运行 id（BFS，兼容软删行）。
//
// 子运行的 item_id 通常为空、只靠 parent_run_id 挂在父运行下；只按 item_id 删会
// 留下孤儿子运行，因此顺着 parent_run_id 继续收集。
func (r *SopRunRepo) collectItemRunIDs(
	ctx context.Context, tenantID uint64, itemID string,
) ([]string, error) {
	var seeded []string
	if err := r.db.WithContext(ctx).Unscoped().Model(&types.SopRun{}).
		Where("tenant_id = ? AND item_id = ?", tenantID, itemID).
		Pluck("id", &seeded).Error; err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(seeded))
	ids := make([]string, 0, len(seeded))
	frontier := make([]string, 0, len(seeded))
	for _, id := range seeded {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
			frontier = append(frontier, id)
		}
	}
	for len(frontier) > 0 {
		var kids []string
		if err := r.db.WithContext(ctx).Unscoped().Model(&types.SopRun{}).
			Where("tenant_id = ? AND parent_run_id IN ?", tenantID, frontier).
			Pluck("id", &kids).Error; err != nil {
			return nil, err
		}
		frontier = frontier[:0]
		for _, id := range kids {
			if seen[id] {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
			frontier = append(frontier, id)
		}
	}
	return ids, nil
}

// CreateArtifact 插入产物记录（id/attempt=1 由模型 BeforeCreate 补齐）。
func (r *SopRunRepo) CreateArtifact(ctx context.Context, a *types.SopArtifact) error {
	return r.db.WithContext(ctx).Create(a).Error
}

// ListArtifacts 列某次运行的全部产物（created_at 升序）；软删自动排除。
func (r *SopRunRepo) ListArtifacts(
	ctx context.Context, tenantID uint64, runID string,
) ([]types.SopArtifact, error) {
	var list []types.SopArtifact
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND run_id = ?", tenantID, runID).
		Order("created_at ASC, node_id ASC, attempt ASC").
		Find(&list).Error
	return list, err
}

// GetArtifact 按 (租户, id) 取产物，查不到返回 gorm.ErrRecordNotFound。
func (r *SopRunRepo) GetArtifact(
	ctx context.Context, tenantID uint64, id string,
) (*types.SopArtifact, error) {
	var a types.SopArtifact
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&a).Error
	return &a, err
}

// UpdateArtifact 保存产物的归档回填列（kb_id/knowledge_id/ingested_at）。
//
// 条件强制拼接 tenant_id；未命中返回 gorm.ErrRecordNotFound。
func (r *SopRunRepo) UpdateArtifact(ctx context.Context, art *types.SopArtifact) error {
	if art == nil {
		return gorm.ErrRecordNotFound
	}
	res := r.db.WithContext(ctx).Model(&types.SopArtifact{}).
		Where("id = ? AND tenant_id = ?", art.ID, art.TenantID).
		Select("kb_id", "knowledge_id", "ingested_at").
		Updates(art)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// DeleteArtifactsByNode 软删某运行某节点的全部产物行，返回删除条数。
//
// 子流程节点重新拉起子运行后，父运行该节点此前的产物行属于旧子运行的事实：先整体
// 作废再按新子运行的产物重建，同一路径才不会同时挂着新旧内容。软删而非物理删：
// 产物表本身是运行历史的一部分，软删让旧行对读路径（ListArtifacts 等）不可见即可。
func (r *SopRunRepo) DeleteArtifactsByNode(
	ctx context.Context, tenantID uint64, runID, nodeID string,
) (int64, error) {
	res := r.db.WithContext(ctx).
		Where("tenant_id = ? AND run_id = ? AND node_id = ?", tenantID, runID, nodeID).
		Delete(&types.SopArtifact{})
	return res.RowsAffected, res.Error
}

// FindChildRun 查找某运行某子流程节点当前仍活跃的子运行；找不到返回 (nil, nil)。
//
// 子 run 的「CreateRun → 回写 ChildRunID」不是原子两步，崩溃会留下一条孤儿子运行；
// 拉起前先探测并复用它，避免一轮一轮重复创建。活跃态口径与 SopRunActiveStatuses 一致。
// 只按 parent_run_id（全局唯一）过滤，属于引擎内部入口，不对外暴露租户旁路。
func (r *SopRunRepo) FindChildRun(
	ctx context.Context, parentRunID, nodeID string,
) (*types.SopRun, error) {
	if parentRunID == "" || nodeID == "" {
		return nil, nil
	}
	var run types.SopRun
	err := r.db.WithContext(ctx).
		Where("parent_run_id = ? AND trigger_ref_id = ? AND status IN ?",
			parentRunID, nodeID, types.SopRunActiveStatuses).
		Order("created_at DESC, id DESC").
		First(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &run, nil
}

// ListChildRuns 列某运行派生的全部子运行（created_at 升序）；取消向下传播用。
func (r *SopRunRepo) ListChildRuns(
	ctx context.Context, parentRunID string,
) ([]types.SopRun, error) {
	if parentRunID == "" {
		return nil, nil
	}
	var list []types.SopRun
	err := r.db.WithContext(ctx).
		Where("parent_run_id = ?", parentRunID).
		Order("created_at ASC, id ASC").
		Find(&list).Error
	return list, err
}

// CountActiveRunsByItem 统计某事项下 status ∈ 活跃四态（queued/running/waiting/paused）的运行数。
//
// 事项级定时派发前用它判断「上一轮还没结束」：重叠时只跳过本次触发，不排补跑。
func (r *SopRunRepo) CountActiveRunsByItem(
	ctx context.Context, tenantID uint64, itemID string,
) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&types.SopRun{}).
		Where("tenant_id = ? AND item_id = ? AND status IN ?", tenantID, itemID, types.SopRunActiveStatuses).
		Count(&n).Error
	return n, err
}

// StatsByStatus 按状态分组计数（不含其它租户、不含软删）。
func (r *SopRunRepo) StatsByStatus(ctx context.Context, tenantID uint64) (map[string]int64, error) {
	type row struct {
		Status string
		N      int64
	}
	var rows []row
	err := r.db.WithContext(ctx).Model(&types.SopRun{}).
		Select("status, COUNT(*) AS n").
		Where("tenant_id = ?", tenantID).
		Group("status").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make(map[string]int64, len(rows))
	for _, x := range rows {
		out[x.Status] = x.N
	}
	return out, nil
}

// StatsSummary 运行统计摘要：各状态计数、总数、已结束数、成功率与累计 token。
//
// 成功率分母只取已结束（succeeded+failed+cancelled），running/queued/waiting 不算
// 成功也不算失败；没有已结束运行时成功率为 0（不除零）。
// projectID 为空表示全租户，非空时限定项目。
func (r *SopRunRepo) StatsSummary(
	ctx context.Context, tenantID uint64, projectID string,
) (*types.SopRunStats, error) {
	q := r.db.WithContext(ctx).Model(&types.SopRun{}).Where("tenant_id = ?", tenantID)
	if projectID != "" {
		q = q.Where("project_id = ?", projectID)
	}
	type row struct {
		Status string
		N      int64
	}
	var rows []row
	if err := q.Select("status, COUNT(*) AS n").Group("status").Scan(&rows).Error; err != nil {
		return nil, err
	}
	counts := make(map[string]int64, len(rows))
	var total int64
	for _, x := range rows {
		counts[x.Status] = x.N
		total += x.N
	}
	finished := counts[types.SopRunSucceeded] + counts[types.SopRunFailed] + counts[types.SopRunCancelled]
	stats := &types.SopRunStats{
		TotalCount:    total,
		FinishedCount: finished,
		StatusCounts:  counts,
	}
	if finished > 0 {
		stats.SuccessRate = float64(counts[types.SopRunSucceeded]) / float64(finished)
	}
	tokens, err := r.sumUsageTokens(ctx, tenantID, projectID)
	if err != nil {
		return nil, err
	}
	stats.TotalTokens = tokens
	return stats, nil
}

// sumUsageTokens 累计 usage 里的 input_tokens + output_tokens。
// usage 是 JSON 文档列，两种 dialector 的取数表达式不同，故按 dialector 分支。
func (r *SopRunRepo) sumUsageTokens(ctx context.Context, tenantID uint64, projectID string) (int64, error) {
	express := "COALESCE(SUM(json_extract(usage, '$.input_tokens')), 0) + " +
		"COALESCE(SUM(json_extract(usage, '$.output_tokens')), 0)"
	if r.db.Dialector.Name() == "postgres" {
		express = "COALESCE(SUM((usage->>'input_tokens')::bigint), 0) + " +
			"COALESCE(SUM((usage->>'output_tokens')::bigint), 0)"
	}
	q := r.db.WithContext(ctx).Model(&types.SopRun{}).Where("tenant_id = ? AND deleted_at IS NULL", tenantID)
	if projectID != "" {
		q = q.Where("project_id = ?", projectID)
	}
	var total int64
	if err := q.Select(express).Scan(&total).Error; err != nil {
		return 0, fmt.Errorf("sum sop run usage tokens: %w", err)
	}
	return total, nil
}
