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

// 编译期断言：事项仓储实现必须满足接口契约（接口是 Task 22/12 的消费面）。
var _ interfaces.SopItemRepository = (*SopItemRepo)(nil)

// ErrSopItemIllegalTransition 事项状态非法迁移：由 UpdateStatus / BulkUpdateStatus 返回。
var ErrSopItemIllegalTransition = errors.New("sop item: illegal status transition")

// ErrSopItemStatusConflict 状态在读取之后被他人改走（并发迁移落败）：服务层据此提示
// 「状态已被他人变更，请刷新」，而不是把对方的迁移当成自己成功。
var ErrSopItemStatusConflict = errors.New("sop item: status changed by someone else")

// SopItemRepo 是 SOP 事项仓储的 GORM 实现。
// 所有方法都显式接收 tenantID 并写进 WHERE，避免跨租户越权。
// 事项状态的唯一写入口是 UpdateStatus / BulkUpdateStatus，Update 不改状态。
type SopItemRepo struct{ db *gorm.DB }

// NewSopItemRepo 构造 SOP 事项仓储。
func NewSopItemRepo(db *gorm.DB) *SopItemRepo { return &SopItemRepo{db: db} }

// Create 插入事项：JSON 列空值兜底由模型 BeforeCreate 完成。
func (r *SopItemRepo) Create(ctx context.Context, it *types.SopItem) error {
	return r.db.WithContext(ctx).Create(it).Error
}

// GetByID 按 (租户, id) 取事项，查不到返回 gorm.ErrRecordNotFound。
func (r *SopItemRepo) GetByID(ctx context.Context, tenantID uint64, id string) (*types.SopItem, error) {
	var it types.SopItem
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&it).Error
	return &it, err
}

// ListTriggerCandidates 列触发扫描的候选事项：状态命中 ∧ 来源命中 ∧ 从未跑过。
//
// 「从未跑过」用 NOT EXISTS 子查询判定（而不是 join 聚合）：候选集通常很小，
// 而 sop_runs 会随时间膨胀，NOT EXISTS 能直接吃 (item_id) 索引且不受历史行数影响。
// sources 含 "all" 或为空表示不限来源。
func (r *SopItemRepo) ListTriggerCandidates(
	ctx context.Context, tenantID uint64, projectID string, statuses, sources []string,
) ([]types.SopItem, error) {
	if len(statuses) == 0 {
		return nil, nil
	}
	var items []types.SopItem
	q := r.db.WithContext(ctx).Model(&types.SopItem{}).
		Where("tenant_id = ? AND project_id = ? AND status IN ?", tenantID, projectID, statuses).
		Where("NOT EXISTS (SELECT 1 FROM sop_runs r WHERE r.item_id = sop_items.id AND r.deleted_at IS NULL)")
	if len(sources) > 0 && sources[0] != "all" {
		q = q.Where("source IN ?", sources)
	}
	err := q.Order("created_at ASC").Find(&items).Error
	return items, err
}

// ListByProjectNo 按项目列出全部未软删事项（按创建时间升序），供统计/简报等聚合使用。
// 分页与派生字段请走 ListWithDerived。
func (r *SopItemRepo) ListByProjectNo(ctx context.Context, tenantID uint64, projectID string) ([]types.SopItem, error) {
	var list []types.SopItem
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND project_id = ?", tenantID, projectID).
		Order("created_at ASC, no ASC").
		Find(&list).Error
	return list, err
}

// sopItemEditableColumns 是 Update 允许写入的列白名单（用户可编辑的业务字段）。
//
// 其余列一律不由 Update 改动：
//   - status：唯一写入口是 UpdateStatus；
//   - project_id/no/is_big/parent_id/split_source：归属与两级拆分结构，部分 DTO 的零值
//     会把库里现值冲掉（跨项目重挂父项会绕过两级规则）；
//   - last_run_id：执行情况派生链路的键，被零值冲掉会让工单与运行失联；
//   - tenant_id/id/created_at/deleted_at/created_by：不可变列。
//
// updated_at 随每次更新刷新，见 sopItemUpdateColumns。
var sopItemEditableColumns = []string{
	"title", "description", "kind", "priority", "source", "proposer", "owner",
	"tags", "template_id", "template_mode", "kb_id", "knowledge_id", "outcome", "domain_data",
	"context_isolated",
}

// sopItemUpdateColumns 是 Update 实际下发的 SET 列：可编辑列 + updated_at。
var sopItemUpdateColumns = append(append([]string{}, sopItemEditableColumns...), "updated_at")

// Update 只写「可编辑字段」白名单（sopItemUpdateColumns）。
// 状态列不参与写入：UpdateStatus 是唯一状态写入口，这样即使并发迁移已提交，
// 本方法也不会把旧状态写回去；库中原状态只回填到入参，保证调用方拿回的对象与库一致。
// 条件强制拼接 tenant_id（与 pmUpdateByID 同构），未命中返回 gorm.ErrRecordNotFound。
func (r *SopItemRepo) Update(ctx context.Context, it *types.SopItem) error {
	if it.Tags == nil {
		it.Tags = []string{}
	}
	if it.Outcome == nil {
		it.Outcome = map[string]any{}
	}
	if it.DomainData == nil {
		it.DomainData = map[string]any{}
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var cur types.SopItem
		if err := tx.Where("tenant_id = ? AND id = ?", it.TenantID, it.ID).First(&cur).Error; err != nil {
			return err
		}
		it.Status = cur.Status
		it.UpdatedAt = time.Now()
		res := tx.Model(it).
			Where("id = ? AND tenant_id = ?", it.ID, it.TenantID).
			Select(sopItemUpdateColumns).
			Updates(it)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
}

// SetBig 只写 is_big 结构列：拆分入口用它把独立事项升级为大项。
//
// 单独成方法而不是走 Update：Update 的列白名单刻意不含结构列（会被零值 DTO 冲掉），
// 结构变化只能经由专门的入口发生。
func (r *SopItemRepo) SetBig(ctx context.Context, tenantID uint64, id string, isBig bool) error {
	res := r.db.WithContext(ctx).Model(&types.SopItem{}).
		Where("id = ? AND tenant_id = ?", id, tenantID).
		UpdateColumns(map[string]any{"is_big": isBig, "updated_at": time.Now()})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// SetParent 只写 parent_id/split_source 结构列：拆出子项与移出大项共用。
//
// 空 parentID 表示移出大项，此时 split_source 一并清空（独立事项没有拆分来源）。
func (r *SopItemRepo) SetParent(
	ctx context.Context, tenantID uint64, id, parentID, splitSource string,
) error {
	if parentID == "" {
		splitSource = ""
	}
	res := r.db.WithContext(ctx).Model(&types.SopItem{}).
		Where("id = ? AND tenant_id = ?", id, tenantID).
		UpdateColumns(map[string]any{
			"parent_id": parentID, "split_source": splitSource, "updated_at": time.Now(),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// SetLastRun 只写 last_run_id：运行创建时把事项与最近一次运行绑起来，
// 事项详情/「查看运行」才有入口（结构键，同样不走 Update 的白名单）。
func (r *SopItemRepo) SetLastRun(ctx context.Context, tenantID uint64, id, runID string) error {
	res := r.db.WithContext(ctx).Model(&types.SopItem{}).
		Where("id = ? AND tenant_id = ?", id, tenantID).
		UpdateColumns(map[string]any{"last_run_id": runID, "updated_at": time.Now()})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// UpdateSchedule 只写 12 个 schedule_* 调度列，不动事项本体字段。
//
// 单独开一个白名单方法而不是复用 Update：调度器每轮都要回写 last/next/success/fails，
// 整行回写会把用户同时在详情页改的标题、状态等用旧快照冲回去。
func (r *SopItemRepo) UpdateSchedule(ctx context.Context, it *types.SopItem) error {
	if it == nil || it.ID == "" {
		return gorm.ErrRecordNotFound
	}
	res := r.db.WithContext(ctx).Model(&types.SopItem{}).
		Where("tenant_id = ? AND id = ?", it.TenantID, it.ID).
		UpdateColumns(map[string]any{
			"schedule_status":            it.ScheduleStatus,
			"schedule_mode":              it.ScheduleMode,
			"schedule_interval_key":      it.ScheduleIntervalKey,
			"schedule_cron":              it.ScheduleCron,
			"schedule_timezone":          it.ScheduleTimezone,
			"schedule_once_at":           it.ScheduleOnceAt,
			"schedule_last_run_at":       it.ScheduleLastRunAt,
			"schedule_next_run_at":       it.ScheduleNextRunAt,
			"schedule_consecutive_fails": it.ScheduleConsecutiveFails,
			"schedule_success_count":     it.ScheduleSuccessCount,
			"schedule_owner":             it.ScheduleOwner,
			"schedule_added_at":          it.ScheduleAddedAt,
			"schedule_skip_at":           it.ScheduleSkipAt,
			"schedule_skip_reason":       it.ScheduleSkipReason,
			"schedule_pause_reason":      it.SchedulePauseReason,
			"updated_at":                 time.Now(),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// ListScheduleItems 跨租户列出所有已加入定时清单的事项（schedule_status 非空）。
//
// 调度器每 30s 只扫这一个集合，挑出 next_run_at 到点的行派发。
// 事项闭环不再是暂停条件，因此这里不再需要「扫全量以便顺带暂停终态行」的顾虑，
// 集合由项目规模决定，量级有限，且命中 ix_sop_items_schedule_due。
func (r *SopItemRepo) ListScheduleItems(ctx context.Context) ([]types.SopItem, error) {
	var list []types.SopItem
	err := r.db.WithContext(ctx).
		Where("schedule_status <> ''").
		Order("tenant_id, created_at, id").
		Find(&list).Error
	if err != nil {
		return nil, err
	}
	return list, nil
}

// ListRecentScheduleSkips 列出 since 之后被跳过的定时事项（按跳过时间倒序）。
// 只读最近一次留痕，给运行记录页顶部提示条用；被跳过的轮次不落 run 记录。
func (r *SopItemRepo) ListRecentScheduleSkips(
	ctx context.Context, tenantID uint64, since time.Time,
) ([]types.SopItem, error) {
	if tenantID == 0 {
		return nil, fmt.Errorf("sop item schedule skips: tenant id required")
	}
	var list []types.SopItem
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND schedule_skip_at IS NOT NULL AND schedule_skip_at >= ?", tenantID, since).
		Order("schedule_skip_at DESC, id").
		Find(&list).Error
	if err != nil {
		return nil, err
	}
	return list, nil
}

// CountByTemplate 统计引用某模板的事项总数与其中「未闭环」的数量。
// 未闭环 = 非 done/closed/cancelled：模板删除保护只放行全部闭环的情况。
func (r *SopItemRepo) CountByTemplate(
	ctx context.Context, tenantID uint64, templateID string,
) (int64, int64, error) {
	if tenantID == 0 || templateID == "" {
		return 0, 0, nil
	}
	base := r.db.WithContext(ctx).Model(&types.SopItem{}).
		Where("tenant_id = ? AND template_id = ?", tenantID, templateID)
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return 0, 0, err
	}
	var open int64
	err := base.Where("status NOT IN ?", []string{
		types.SopItemStatusDone, types.SopItemStatusClosed, types.SopItemStatusCancelled,
	}).Count(&open).Error
	if err != nil {
		return 0, 0, err
	}
	return total, open, nil
}

// Delete 软删事项（只按租户 + id 命中），未命中返回 gorm.ErrRecordNotFound。
func (r *SopItemRepo) Delete(ctx context.Context, tenantID uint64, id string) error {
	res := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).Delete(&types.SopItem{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// UpdateStatus 事项状态的唯一写入口：事务内做一次 CAS 迁移——读出当前状态、
// 过 CanTransitSopItem、再以 `WHERE status = <from>` 更新。先读后写之间若别人
// 改了状态，条件不再命中，返回 ErrSopItemStatusConflict，而不是把对方的迁移
// 当成自己成功。
func (r *SopItemRepo) UpdateStatus(ctx context.Context, tenantID uint64, id, to string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var it types.SopItem
		if err := tx.Where("tenant_id = ? AND id = ?", tenantID, id).First(&it).Error; err != nil {
			return err
		}
		return applySopItemStatus(tx, &it, to)
	})
}

// BulkUpdateStatus 批量迁移状态，返回实际更新与跳过的 id（顺序同入参）。
// 跳过原因：事项不存在 / 跨租户 / 非法迁移 / skipRunning 标记为运行中。
// 每个 id 独立判定，一条失败不影响其余（批量入口不整体回滚）。
func (r *SopItemRepo) BulkUpdateStatus(
	ctx context.Context, tenantID uint64, ids []string, to string, skipRunning map[string]bool,
) (updated, skipped []string) {
	updated = make([]string, 0, len(ids))
	skipped = make([]string, 0, len(ids))
	for _, id := range ids {
		if skipRunning[id] {
			skipped = append(skipped, id)
			continue
		}
		if err := r.UpdateStatus(ctx, tenantID, id, to); err != nil {
			skipped = append(skipped, id)
			continue
		}
		updated = append(updated, id)
	}
	return updated, skipped
}

// applySopItemStatus 在事务内落库一次状态迁移：同状态为幂等 no-op（仍刷新 updated_at）。
// 显式拼 tenant_id 条件；WHERE 额外带 status = it.Status 作 CAS——先读后写之间别人改走
// 状态行时条件不再命中，返回 ErrSopItemStatusConflict 而不是覆盖对方的迁移。
func applySopItemStatus(tx *gorm.DB, it *types.SopItem, to string) error {
	if !types.CanTransitSopItem(it.Status, to) {
		return fmt.Errorf("%w: %s -> %s", ErrSopItemIllegalTransition, it.Status, to)
	}
	from := it.Status
	now := time.Now()
	res := tx.Model(&types.SopItem{}).
		Where("tenant_id = ? AND id = ? AND status = ?", it.TenantID, it.ID, from).
		UpdateColumns(map[string]any{"status": to, "updated_at": now})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("%w: %s -> %s", ErrSopItemStatusConflict, from, to)
	}
	it.Status = to
	it.UpdatedAt = now
	return nil
}

// ListWithDerived 列表查询：基础过滤在 SQL 内完成，exec（执行情况五态）过滤在
// 组装派生字段之后进行，分页最后生效。
//
// runStatusByItem / nodeRunsByItem 由 service 层按「每个事项最近一次运行」聚合后注入
// （本 Task 尚无 sop_runs 表，故不做 JOIN）。nodeRunsByItem 的每个元素形如
// "<节点状态>|<节点名>"：状态用于 DeriveProgress，节点名用于 DeriveCurrentNode。
//
// TODO(T22/T5): sop_runs/sop_node_runs 就绪后改为由仓储内 LEFT JOIN + 子查询聚合，
// 并让 exec 过滤下推到 SQL，避免一次性把整项目事项拉进内存。
func (r *SopItemRepo) ListWithDerived(
	ctx context.Context, tenantID uint64, projectID string, f types.SopItemFilter,
	runStatusByItem map[string]string, nodeRunsByItem map[string][]string,
) ([]types.SopItemWithDerived, error) {
	q := r.db.WithContext(ctx).Where("tenant_id = ? AND project_id = ?", tenantID, projectID)
	if f.Q != "" {
		// LOWER + ESCAPE：PostgreSQL 与 SQLite 同为 LIKE，且用户输入的 % / _ 按字面量匹配。
		like := "%" + strings.ToLower(escapeLike(f.Q)) + "%"
		q = q.Where(
			"(LOWER(title) LIKE ? ESCAPE ? OR LOWER(no) LIKE ? ESCAPE ? OR LOWER(description) LIKE ? ESCAPE ?)",
			like, likeEscapeChar, like, likeEscapeChar, like, likeEscapeChar,
		)
	}
	// 精确过滤按固定顺序拼接，保证同一组条件总是生成同一条 SQL（便于计划缓存与排查）。
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.Owner != "" {
		q = q.Where("owner = ?", f.Owner)
	}
	if f.Source != "" {
		q = q.Where("source = ?", f.Source)
	}
	if f.Kind != "" {
		q = q.Where("kind = ?", f.Kind)
	}
	if f.TemplateMode != "" {
		q = q.Where("template_mode = ?", f.TemplateMode)
	}
	if f.ParentID != nil {
		q = q.Where("parent_id = ?", *f.ParentID)
	}
	// 「定时事项」tab 与「事项」tab 共用本方法：两视图互斥，靠 schedule_status 是否为空切分。
	if f.Scheduled != nil {
		if *f.Scheduled {
			q = q.Where("schedule_status <> ''")
		} else {
			q = q.Where("schedule_status = ''")
		}
	}

	var items []types.SopItem
	if err := q.Order("created_at DESC, no DESC").Find(&items).Error; err != nil {
		return nil, err
	}

	out := make([]types.SopItemWithDerived, 0, len(items))
	for _, it := range items {
		nodeRefs := nodeRunsByItem[it.ID]
		statuses := make([]string, 0, len(nodeRefs))
		var running, waiting, failed []string
		for _, ref := range nodeRefs {
			status, name := types.ParseSopNodeRef(ref)
			statuses = append(statuses, status)
			// 节点状态用 Task 5 的 sop_node_runs 常量比较，避免字面量漂移。
			switch status {
			case types.SopNodeRunning:
				running = append(running, name)
			case types.SopNodeWaitingApproval, types.SopNodePendingInput:
				waiting = append(waiting, name)
			case types.SopNodeFailed:
				failed = append(failed, name)
			}
		}
		runStatus, hasRun := runStatusByItem[it.ID]
		exec := types.DeriveExecState(it.Status, runStatus, hasRun)
		if f.Exec != "" && exec != f.Exec {
			continue
		}
		done, total := types.DeriveProgress(statuses)
		out = append(out, types.SopItemWithDerived{
			SopItem:       it,
			CurrentNode:   types.DeriveCurrentNode(it.Status, running, waiting, failed),
			ProgressDone:  done,
			ProgressTotal: total,
			ExecState:     exec,
		})
	}
	return paginateSopItems(out, f.Page, f.PageSize), nil
}

// paginateSopItems 按 1 起始的页码与页大小切片；PageSize<=0 表示不分页。
func paginateSopItems(list []types.SopItemWithDerived, page, pageSize int) []types.SopItemWithDerived {
	if pageSize <= 0 {
		return list
	}
	if page <= 0 {
		page = 1
	}
	start := (page - 1) * pageSize
	if start >= len(list) {
		return []types.SopItemWithDerived{}
	}
	end := start + pageSize
	if end > len(list) {
		end = len(list)
	}
	return list[start:end]
}

// AddAttachment 写入附件（文件字节 + 抽取文本）。
//
// 归属校验放在仓储内：这是唯一落地入口，信任调用方传的 ItemID 等于只要猜到 id
// 就能往别的租户事项上挂附件。TenantID 必须与事项真实归属一致。
func (r *SopItemRepo) AddAttachment(ctx context.Context, a *types.SopItemAttachment) error {
	if a == nil {
		return gorm.ErrRecordNotFound
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := requireSopItemInTenant(tx, a.TenantID, a.ItemID); err != nil {
			return err
		}
		return tx.Create(a).Error
	})
}

// ListAttachments 列附件：显式不取 data 列，避免把 BYTEA/BLOB 拉进内存。
func (r *SopItemRepo) ListAttachments(
	ctx context.Context, tenantID uint64, itemID string,
) ([]types.SopItemAttachment, error) {
	var list []types.SopItemAttachment
	err := r.db.WithContext(ctx).
		Select("id", "tenant_id", "item_id", "name", "media_type", "size",
			"text_content", "created_at", "deleted_at").
		Where("tenant_id = ? AND item_id = ?", tenantID, itemID).
		Order("created_at ASC").
		Find(&list).Error
	return list, err
}
