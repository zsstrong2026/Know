package interfaces

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// ---- SOP 仓储接口：统一约定 ----
//  1. 所有方法首参为 ctx；
//  2. 读写一律带 tenant_id 条件，防跨租户越权（GetByID 同时带 id 与 tenant_id）；
//  3. 查不到时由调用方按 gorm.ErrRecordNotFound 映射 404。

// SopKBRefCleaner 知识库被删除后，清理 SOP 侧指向它的绑定。
// 不做这一步时：项目仍持有已删除库的 kb_id，简报同步会反复失败、
// 运行期检索会带上不存在的库 id。清理后项目回到「未绑定知识库」的既有降级路径。
type SopKBRefCleaner interface {
	// DetachKB 清空项目 / 事项对 kbID 的绑定，并把该库下已入库的产物退回「未入库」。
	DetachKB(ctx context.Context, kbID string) error
}

// SopProjectRepository 项目仓储（后续 SOP 任务在此文件追加事项/模板/运行等接口）。
type SopProjectRepository interface {
	Create(ctx context.Context, p *types.SopProject) error
	GetByID(ctx context.Context, tenantID uint64, id string) (*types.SopProject, error)
	ListByTenant(ctx context.Context, tenantID uint64) ([]types.SopProject, error)
	Update(ctx context.Context, p *types.SopProject) error
	Delete(ctx context.Context, tenantID uint64, id string) error
	// AllocItemNo 事务内自增编号游标，返回本次分配编号（首次=1）。
	AllocItemNo(ctx context.Context, tenantID uint64, projectID string) (int, error)
	// AddRepo 绑定仓库，返回入库后的绑定；URL 非法或重复返回错误。
	AddRepo(
		ctx context.Context, tenantID uint64, id string, repo types.SopProjectRepo,
	) (*types.SopProjectRepo, error)
	// RemoveRepo 解绑仓库，默认仓库顺延到剩余第一个。
	RemoveRepo(ctx context.Context, tenantID uint64, id, repoID string) error
	// SetDefaultRepo 指定默认仓库，并把它排到列表首位。
	SetDefaultRepo(ctx context.Context, tenantID uint64, id, repoID string) error
	// CountActiveRuns 统计 status ∈ queued/running/waiting/paused 的运行数
	// （types.SopRunActiveStatuses，"进行中运行"额度口径）。
	CountActiveRuns(ctx context.Context, tenantID uint64, projectID string) (int64, error)
}

// SopItemRepository 事项仓储（实现：repository.SopItemRepo）。
type SopItemRepository interface {
	Create(ctx context.Context, it *types.SopItem) error
	GetByID(ctx context.Context, tenantID uint64, id string) (*types.SopItem, error)
	// ListWithDerived 列表 + 派生字段（current_node/progress/exec_state）。
	// runStatusByItem 与 nodeRunsByItem 由 service 层按「每个事项最近一次运行」聚合后注入，
	// 元素形如 "<节点状态>|<节点名>"；exec 过滤在派生字段组装后进行。
	ListWithDerived(
		ctx context.Context, tenantID uint64, projectID string, f types.SopItemFilter,
		runStatusByItem map[string]string, nodeRunsByItem map[string][]string,
	) ([]types.SopItemWithDerived, error)
	// Update 全列保存可编辑字段；状态不随此方法落库（唯一写入口是 UpdateStatus）。
	Update(ctx context.Context, it *types.SopItem) error
	// SetBig 只写 is_big 结构列（独立事项被拆分时升级为大项）。
	SetBig(ctx context.Context, tenantID uint64, id string, isBig bool) error
	// SetParent 只写 parent_id/split_source 结构列（拆出子项 / 移出大项）。
	SetParent(ctx context.Context, tenantID uint64, id, parentID, splitSource string) error
	// SetLastRun 记录事项最近一次运行的 id（事项详情据此取运行详情/产物）。
	SetLastRun(ctx context.Context, tenantID uint64, id, runID string) error
	Delete(ctx context.Context, tenantID uint64, id string) error
	// UpdateStatus 唯一的状态写入口：内部过 CanTransitSopItem，非法迁移不落库。
	UpdateStatus(ctx context.Context, tenantID uint64, id, to string) error
	// BulkUpdateStatus 批量迁移状态；skipRunning 命中的 id 与非法/不存在的一并进 skipped。
	BulkUpdateStatus(
		ctx context.Context, tenantID uint64, ids []string, to string, skipRunning map[string]bool,
	) (updated, skipped []string)
	AddAttachment(ctx context.Context, a *types.SopItemAttachment) error
	ListAttachments(ctx context.Context, tenantID uint64, itemID string) ([]types.SopItemAttachment, error)
	// ListByProjectNo 按项目列出全部未软删事项（created_at, no 升序）。
	ListByProjectNo(ctx context.Context, tenantID uint64, projectID string) ([]types.SopItem, error)
	// ListTriggerCandidates 列触发扫描候选：状态命中 ∧ 来源命中 ∧ 从未跑过。
	ListTriggerCandidates(
		ctx context.Context, tenantID uint64, projectID string, statuses, sources []string,
	) ([]types.SopItem, error)
	// UpdateSchedule 只写 12 个 schedule_* 调度列（不动事项本体字段，避免整行回写互相覆盖）。
	UpdateSchedule(ctx context.Context, it *types.SopItem) error
	// ListScheduleItems 跨租户列出所有已加入定时清单的事项（schedule_status 非空）。
	// 调度器只扫这一个集合：终态自动暂停 + 到点派发。
	ListScheduleItems(ctx context.Context) ([]types.SopItem, error)
	// ListRecentScheduleSkips 列出 since 之后被跳过的定时事项（运行记录页提示条用）。
	ListRecentScheduleSkips(
		ctx context.Context, tenantID uint64, since time.Time,
	) ([]types.SopItem, error)
	// CountByTemplate 返回引用该模板的事项总数与未闭环数量（模板删除保护）。
	CountByTemplate(ctx context.Context, tenantID uint64, templateID string) (int64, int64, error)
}

// SopItemExtraRepository 事项澄清与活动日志仓储（实现：repository.SopItemExtraRepo）。
//
// 只增不改不删：本接口刻意不提供 Update / Delete，活动一旦写入不可变更；
// 澄清唯一的状态变化是 AnswerClarification 的 open → answered 单向迁移。
// 写入方法在事务内校验事项属于该租户，跨租户或不存在时返回 gorm.ErrRecordNotFound。
type SopItemExtraRepository interface {
	AddClarification(ctx context.Context, c *types.SopItemClarification) error
	// ListClarifications 列事项澄清，created_at 升序。
	ListClarifications(ctx context.Context, tenantID uint64, itemID string) ([]types.SopItemClarification, error)
	// AnswerClarification 仅当 status=open 时写答案并转 answered；
	// 已回答再答返回错误（ErrSopClarificationNotOpen，定义在 repository 包）。
	AnswerClarification(ctx context.Context, tenantID uint64, id, answer string) error
	// SeedAnswered 批量写入已答澄清（新建事项 AI 拆解问答 seeding）。
	SeedAnswered(ctx context.Context, tenantID uint64, itemID string, qas []types.SopItemClarification) error
	AddActivity(ctx context.Context, a *types.SopItemActivity) error
	// ListActivities 列事项活动，created_at 升序；kind 为空表示不过滤。
	ListActivities(ctx context.Context, tenantID uint64, itemID, kind string) ([]types.SopItemActivity, error)
}

// SopRunRepository 运行、节点运行与产物仓储（实现：repository.SopRunRepo）。
//
// 认领语义：ClaimDue 以 CAS 把一条 queued 运行转 running 并写租约，并发调度器下
// 只有一方拿得到；Heartbeat 续租；ExpireLeases 回收租约过期的运行（进程崩溃）。
// GetRun 的 tenantID==0 是引擎内部按 id 直通读取的分支，返回行仍带真实 TenantID。
// 全部读写方法带租户过滤；sop_node_runs 无软删（运行历史不可变）。
type SopRunRepository interface {
	CreateRun(ctx context.Context, run *types.SopRun) error
	// GetRun 按 (租户, id) 取运行；查不到返回 gorm.ErrRecordNotFound。
	//
	// tenantID == 0 保留给引擎内部（调度器/执行器无租户上下文）：只按 id 取行，
	// 返回的行仍带真实 TenantID，后续写路径照常按租户收口。与 ListRuns 的
	// tenantID==0 同为引擎内部的跨租户读入口，HTTP handler 绝不得转发未解析成功
	// （仍为 0）的租户 id —— 那等于绕过租户隔离；handler 必须在调用前校验租户缺失
	// 并直接返回 400。
	GetRun(ctx context.Context, tenantID uint64, id string) (*types.SopRun, error)
	// ListRuns 过滤 + 分页（created_at 倒序）；PageSize<=0 不分页。
	//
	// tenantID == 0 与 GetRun 同口径：保留给引擎内部按状态扫描全部租户的运行
	// （重启恢复 waiting、审批超时清扫），返回的行仍带真实 TenantID；HTTP handler
	// 不得转发未解析成功的租户 id。
	ListRuns(
		ctx context.Context, tenantID uint64, f types.SopRunFilter, page, pageSize int,
	) ([]types.SopRun, error)
	// CountRuns 返回与 ListRuns 同口径的命中总数（运行记录页「共 N 条」）。
	CountRuns(ctx context.Context, tenantID uint64, f types.SopRunFilter) (int64, error)
	// StatItemArtifacts 统计某事项产物的文件数/总大小/最近产出（事项产物总览）。
	// onlySucceeded=true 只算成功轮次，不区分触发方式。
	StatItemArtifacts(
		ctx context.Context, tenantID uint64, itemID string, onlySucceeded bool,
	) (*types.SopItemArtifactStat, error)
	// CountArtifactsByItem 按事项统计产物文件数，按来源拆成两套：
	// main 只算人工主线轮次（trigger_kind <> item_schedule），scheduled 只算定时轮次。
	CountArtifactsByItem(
		ctx context.Context, tenantID uint64, projectID string,
	) (main map[string]int64, scheduled map[string]int64, err error)
	// UpdateRun 只写运行态列白名单；未命中（含跨租户）返回 gorm.ErrRecordNotFound。
	UpdateRun(ctx context.Context, run *types.SopRun) error
	// AppendHumanContextOnce 幂等追加一条人工上下文：以条目的 (Source, NodeID) 为去重键，
	// 仅当库里还没有该键时写入并返回 true（调用方由此拿到「唯一一次」的动作权）；
	// 已存在或并发落败返回 (false, nil)，由下一轮调度重新读取后再判断。
	//
	// 只写 human_context 与 updated_at 两列，不能用整行 UpdateRun 代替：调用方手里的
	// 运行快照可能已落后，整行回写会把同时被改动的 status/lease 等列用旧值冲回去。
	AppendHumanContextOnce(
		ctx context.Context, tenantID uint64, runID string, entry types.SopHumanContextEntry,
	) (bool, error)
	// ClaimDue CAS 认领一条 queued 运行：成功返回转 running 的行，无候选返回 (nil,nil)。
	ClaimDue(ctx context.Context, leaseUntil time.Time) (*types.SopRun, error)
	Heartbeat(ctx context.Context, runID string, leaseUntil time.Time) error
	// ExpireLeases 把租约过期的 running/waiting 运行回收为 failed，返回条数。
	ExpireLeases(ctx context.Context, now time.Time) (int64, error)
	CreateNodeRun(ctx context.Context, nr *types.SopNodeRun) error
	GetNodeRun(ctx context.Context, tenantID uint64, runID, nodeID string) (*types.SopNodeRun, error)
	ListNodeRuns(ctx context.Context, tenantID uint64, runID string) ([]types.SopNodeRun, error)
	UpdateNodeRun(ctx context.Context, nr *types.SopNodeRun) error
	// TransitionNodeRun 以 CAS 迁移节点运行状态：仅当库里当前状态等于 from 时把状态
	// 改为 to 并同时写入 patch（只接受节点运行态白名单列，status 由 to 决定）。
	// 返回 true 表示本次迁移命中（rows affected == 1），false 表示状态已被别人改走。
	TransitionNodeRun(
		ctx context.Context, tenantID uint64, runID, nodeID, from, to string, patch map[string]any,
	) (bool, error)
	// ResetNodes 把指定节点重置为 pending 并清空执行痕迹（重跑/打回）：清计时与用量，
	// 会话按 carryOver 决定——节点在 carryOver 里（true=保留会话续跑）才留 session_id，
	// 否则一并清空。
	ResetNodes(ctx context.Context, runID string, nodeIDs []string, carryOver map[string]bool) error
	// ResetRunForRetry 在一个事务里把失败/取消的运行重置为可重试：运行回 queued、
	// 清空计时与错误（started_at 置 NULL 后由认领重新打点），指定节点回 pending、
	// Attempt 归零。拆成多次独立写入会在中途失败时留下「节点已重置、运行仍失败」。
	ResetRunForRetry(ctx context.Context, tenantID uint64, runID string, nodeIDs []string) error
	// DeleteRunsByItem 物理清理某事项关联的全部运行（含派生的子运行）及其节点运行与产物。
	//
	// 事项删除后运行记录失去归属（列表上「关联事项」为空），保留只会产生孤儿数据；
	// 删除放在同一个事务里，返回实际删除的运行条数。itemID 为空时直接返回 0，
	// 避免误删全表。
	DeleteRunsByItem(ctx context.Context, tenantID uint64, itemID string) (int64, error)
	// CountActiveRunsByItem 统计某事项下活跃四态（queued/running/waiting/paused）的运行数。
	// 事项级定时派发前用它判重叠：上一轮没结束时只跳过本次触发，不排补跑。
	CountActiveRunsByItem(ctx context.Context, tenantID uint64, itemID string) (int64, error)
	CreateArtifact(ctx context.Context, a *types.SopArtifact) error
	ListArtifacts(ctx context.Context, tenantID uint64, runID string) ([]types.SopArtifact, error)
	GetArtifact(ctx context.Context, tenantID uint64, id string) (*types.SopArtifact, error)
	// UpdateArtifact 保存产物的归档回填列（kb_id/knowledge_id/ingested_at）。
	UpdateArtifact(ctx context.Context, art *types.SopArtifact) error
	// DeleteArtifactsByNode 软删某运行某节点的全部产物行，返回删除条数。
	//
	// 用途：子流程节点重新拉起子运行后，父运行下该节点此前导入的产物属于旧子运行的
	// 事实，必须先整体作废再按新子运行的产物重建，否则同一路径会同时存在新旧内容。
	DeleteArtifactsByNode(
		ctx context.Context, tenantID uint64, runID, nodeID string,
	) (int64, error)
	// FindChildRun 查找某运行某子流程节点当前仍活跃（queued/running/waiting/paused）
	// 的子运行；找不到返回 (nil, nil)。
	//
	// 用途：子 run 的「CreateRun → 回写 ChildRunID」不是原子的，进程在两步之间崩溃会
	// 在下一轮留下一条孤儿子运行。拉起前先用它探测并复用，避免重复创建。
	FindChildRun(ctx context.Context, parentRunID, nodeID string) (*types.SopRun, error)
	// ListChildRuns 列某运行派生的全部子运行（created_at 升序）；取消向下传播用。
	ListChildRuns(ctx context.Context, parentRunID string) ([]types.SopRun, error)
	// StatsByStatus 按状态分组计数。
	StatsByStatus(ctx context.Context, tenantID uint64) (map[string]int64, error)
	// StatsSummary 统计摘要；projectID 空=全租户。
	StatsSummary(ctx context.Context, tenantID uint64, projectID string) (*types.SopRunStats, error)
}

// SopConnectionCredentialRepository 连接凭据仓储（实现：repository.SopConnectionCredentialRepo）。
type SopConnectionCredentialRepository interface {
	Create(ctx context.Context, c *types.SopConnectionCredential) error
	Update(ctx context.Context, c *types.SopConnectionCredential) error
	GetByID(ctx context.Context, tenantID uint64, id string) (*types.SopConnectionCredential, error)
	ListByTenant(ctx context.Context, tenantID uint64) ([]types.SopConnectionCredential, error)
	Delete(ctx context.Context, tenantID uint64, id string) error
}

// SopTemplateRepository 流程模板与发布 revision 仓储（实现：repository.SopTemplateRepo）。
//
// 不可变发布：Publish 把当前草稿冻成一条新 revision 并回写
// published_revision_id/status=published/version；已发布的 revision 永不修改，
// 之后改草稿只影响草稿本身。运行一律引用 revision，不读活模板。
//
// 内置模板（is_builtin）只读：Update / Delete 返回只读错误（定义在 repository 包），
// 修改路径是 Copy 出独立的自建草稿。内置行可按 is_builtin 跨租户只读可见（内置 seed）。
type SopTemplateRepository interface {
	Create(ctx context.Context, tpl *types.SopTemplate) error
	// GetByID 按 (租户, id) 取模板；内置模板跨租户只读可见。
	GetByID(ctx context.Context, tenantID uint64, id string) (*types.SopTemplate, error)
	// ListByTenant 返回本租户全局（project_id=''）+ 指定项目 + 内置模板。
	ListByTenant(ctx context.Context, tenantID uint64, projectID string) ([]types.SopTemplate, error)
	// Update 只写可编辑列（name/description/definition/metric_category/updated_at）；
	// 发布态归属列由 Publish 独占。内置模板返回只读错误。
	Update(ctx context.Context, tpl *types.SopTemplate) error
	Delete(ctx context.Context, tenantID uint64, id string) error
	// Publish 冻结当前草稿为 revision=max+1 的不可变快照并回写模板发布态。
	Publish(ctx context.Context, tenantID uint64, id, publishedBy string) (*types.SopTemplateRevision, error)
	// UpdateScope 只改模板归属（空=全局 / 非空=项目），供发布时切换范围使用。
	UpdateScope(ctx context.Context, tenantID uint64, id, projectID string) error
	GetRevision(ctx context.Context, tenantID uint64, id string) (*types.SopTemplateRevision, error)
	// ListRevisions 列某模板全部 revision，revision 降序。
	ListRevisions(ctx context.Context, tenantID uint64, templateID string) ([]types.SopTemplateRevision, error)
	// Copy 深拷贝定义生成独立自建草稿（新 id、is_builtin=false、status=draft、version=1）。
	// projectID 非空时副本归该项目（与新建模板口径一致），为空时沿用源模板归属。
	Copy(ctx context.Context, tenantID uint64, srcID, name, projectID string) (*types.SopTemplate, error)
}

// SopCredentialRepository CLI 凭据仓储（实现：repository.SopCredentialRepo）。
//
// 唯一性口径是 (owner_user_id, cli_kind) 且按租户隔离：同一用户同一 CLI 只有一份
// 密钥。APIKey 由模型 BeforeSave 加密落库、AfterFind 解密读出，仓储层不接触明文
// 之外的任何处理；Get 返回的行携带明文，仅供 executor 注入 env，绝不出网。
type SopCredentialRepository interface {
	// Upsert 按 (租户, owner, cli_kind) 更新或插入；APIKey 为空表示沿用旧密钥。
	Upsert(ctx context.Context, c *types.SopCLICredential) error
	// Get 按 (租户, owner, cli_kind) 取凭据；查不到返回 gorm.ErrRecordNotFound。
	Get(ctx context.Context, tenantID uint64, ownerUserID, cliKind string) (*types.SopCLICredential, error)
	// ListByOwner 列某用户在本租户的全部凭据（cli_kind 升序）。
	ListByOwner(ctx context.Context, tenantID uint64, ownerUserID string) ([]types.SopCLICredential, error)
	// Delete 软删某条凭据（(租户, id) 命中）；查不到返回 gorm.ErrRecordNotFound。
	Delete(ctx context.Context, tenantID uint64, id string) error
}

// SopTriggerRepository 触发配置、触发历史与派发预约仓储（实现：repository.SopTriggerRepo）。
//
// 触发配置每项目唯一且 Upsert 是唯一写入口：校验（ValidateSopTriggerConfig）
// 在落库前完成，非法配置不写库。
// ReserveDispatch 以唯一索引 ux_sop_dispatch_slot 判幂等：同 (config,item,slot)
// 只有第一次插入返回 true，后续一律 (false,nil)——冲突是正常竞态，不是错误。
type SopTriggerRepository interface {
	// UpsertConfig 按 (租户, 项目) 更新或插入；非法配置返回 ErrInvalidSopTrigger 包裹错误。
	UpsertConfig(ctx context.Context, c *types.SopTriggerConfig) error
	// GetConfig 按 (租户, 项目) 取配置；查不到返回 gorm.ErrRecordNotFound。
	GetConfig(ctx context.Context, tenantID uint64, projectID string) (*types.SopTriggerConfig, error)
	AddLog(ctx context.Context, l *types.SopTriggerLog) error
	// ListLogs 按 created_at 倒序分页；pageSize<=0 不分页。
	ListLogs(
		ctx context.Context, tenantID uint64, configID string, page, pageSize int,
	) ([]types.SopTriggerLog, error)
	// ReserveDispatch 预约一次派发；返回 false 表示该调度槽已被占用（幂等）。
	ReserveDispatch(ctx context.Context, configID, itemID string, slot time.Time) (bool, error)
	// ListEnabledConfigs 列全部启用中的触发配置（跨租户，调度器内部用）。
	ListEnabledConfigs(ctx context.Context) ([]types.SopTriggerConfig, error)
}

// SopProjectNoteRepository 项目黑板（共享上下文时间线）仓储（实现：repository.SopProjectNoteRepo）。
//
// seq 由仓储在项目内自增分配（软删行不占位），调用方不得依赖自己传的 seq；
// 每次写入（含编辑）推进 seq，简报渲染水位 brief_rendered_seq 与它比对判断是否过期。
type SopProjectNoteRepository interface {
	// Create 事务内取项目 max(seq)+1 写回入参；kind/source 非法返回 types.ErrInvalidSopNote。
	Create(ctx context.Context, n *types.SopProjectNote) error
	// GetByID 按 (租户, id) 取条目；查不到返回 gorm.ErrRecordNotFound。
	GetByID(ctx context.Context, tenantID uint64, id string) (*types.SopProjectNote, error)
	// List 列项目黑板：置顶优先、seq 倒序；kind 空=不过滤，pinned nil=不过滤，limit<=0 取默认上限。
	List(
		ctx context.Context, tenantID uint64, projectID, kind string, pinned *bool, limit int,
	) ([]types.SopProjectNote, error)
	// Update 只写 kind/title/body/pinned 并推进 seq；归属列取库内值，跨租户返回 gorm.ErrRecordNotFound。
	Update(ctx context.Context, tenantID uint64, n *types.SopProjectNote) error
	// SoftDelete 软删条目；跨租户或不存在返回 gorm.ErrRecordNotFound。
	SoftDelete(ctx context.Context, tenantID uint64, id string) error
	// MaxSeq 取项目当前最大 seq（只看活行；空项目返回 0）。
	MaxSeq(ctx context.Context, tenantID uint64, projectID string) (int64, error)
}
