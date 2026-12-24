package interfaces

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/hibiken/asynq"
)

// CompileService 是知识编译 P0 的业务入口。
type CompileService interface {
	// 空间
	ListSpaces(ctx context.Context) ([]*types.CompileSpace, error)
	CreateSpace(ctx context.Context, req *types.CreateCompileSpaceRequest) (*types.CompileSpace, error)
	GetSpace(ctx context.Context, id string) (*types.CompileSpace, error)
	UpdateSpace(ctx context.Context, id string, req *types.UpdateCompileSpaceRequest) (*types.CompileSpace, error)
	DeleteSpace(ctx context.Context, id string) error

	// 引用知识
	ListSources(ctx context.Context, spaceID string) ([]*types.CompileSource, error)
	AddSource(ctx context.Context, spaceID string, req *types.AddCompileSourceRequest) (*types.CompileSource, error)
	RemoveSource(ctx context.Context, sourceID string) error
	SyncSource(ctx context.Context, sourceID string, req *types.SyncCompileSourceRequest) (*types.CompileSourceSyncResponse, error)
	// ScanContinuousSources 扫描所有 continuous 来源并触发增量构建，供后台调度调用。
	ScanContinuousSources(ctx context.Context) (int, error)

	// 任务
	CreateRun(ctx context.Context, spaceID string, req *types.CreateCompileRunRequest) (*types.CompileRun, error)
	GetRun(ctx context.Context, runID string) (*types.CompileRun, error)
	CancelRun(ctx context.Context, runID string) error
	ProcessTask(ctx context.Context, task *asynq.Task) error

	// 资产
	ListAssets(ctx context.Context, spaceID string) ([]*types.CompileAsset, error)
	GetAsset(ctx context.Context, assetID string) (*types.CompileAssetDetailResponse, error)
	UpdateAssetDraft(ctx context.Context, assetID string, req *types.UpdateCompileDraftRequest) (*types.CompileAsset, error)
	DeleteAsset(ctx context.Context, assetID string) error
	PublishAsset(ctx context.Context, assetID string, req *types.PublishCompileAssetRequest) (*types.CompileAsset, error)
	OfflineAsset(ctx context.Context, assetID string) (*types.CompileAsset, error)
	ListRevisions(ctx context.Context, assetID string) ([]*types.CompileAssetRevision, error)
	RevertAsset(ctx context.Context, assetID string, req *types.RevertCompileAssetRequest) (*types.CompileAsset, error)

	// 实例
	ListEntities(ctx context.Context, assetID string, filter types.CompileInstanceFilter) (*types.CompileInstanceListResponse, error)
	ListRelations(ctx context.Context, assetID string, filter types.CompileInstanceFilter) (*types.CompileInstanceListResponse, error)
	UpdateEntityDraft(ctx context.Context, entityID string, req *types.UpdateCompileDraftRequest) (*types.CompileEntity, error)
	UpdateRelationDraft(ctx context.Context, relationID string, req *types.UpdateCompileDraftRequest) (*types.CompileRelation, error)
	ReviewInstances(ctx context.Context, assetID string, req *types.ReviewCompileInstancesRequest) (int, error)
	MergeEntities(ctx context.Context, assetID string, req *types.MergeCompileEntitiesRequest) (*types.MergeCompileEntitiesResponse, error)
	SplitEntity(ctx context.Context, assetID string, req *types.SplitCompileEntityRequest) (*types.SplitCompileEntityResponse, error)
	// GetAssetGraph 返回资产工作区图谱（节点、边、属性与度数），供图谱探索视图使用。
	GetAssetGraph(ctx context.Context, assetID string, filter types.CompileGraphQuery) (*types.CompileGraphResponse, error)

	// 导出
	ExportAsset(ctx context.Context, assetID, format string) (*types.CompileExportResult, error)

	// 资产查询（Agent / MCP / REST 共用，仅返回已发布快照）
	ListPublishedAssets(ctx context.Context, kind string) ([]*types.CompileAsset, error)
	QueryAsset(ctx context.Context, assetID string, req *types.CompileQueryRequest) (*types.CompileQueryResponse, error)

	// 轻量 Skill 指令包
	ListSkills(ctx context.Context, spaceID string) ([]*types.CompileSkill, error)
	GenerateSkill(ctx context.Context, spaceID string, req *types.GenerateCompileSkillRequest) (*types.CompileSkill, error)
	DownloadSkill(ctx context.Context, skillID string) (*types.CompileExportResult, error)

	// 质量报告（P2-A）
	GetQualityReport(ctx context.Context, assetID string, query types.CompileQualityReportQuery) (*types.CompileQualityReport, error)

	// 行业模板与一键创建空间（P2-A）
	ListTemplates(ctx context.Context) ([]*types.CompileTemplateInfo, error)
	CreateSpaceFromTemplate(ctx context.Context, req *types.CreateCompileSpaceFromTemplateRequest) (*types.CreateCompileSpaceFromTemplateResponse, error)
	// 官方 Skill（编译模板 + 行业模板的 Skill 化呈现与调用）
	ListOfficialSkills(ctx context.Context) ([]*types.CompileOfficialSkill, error)

	// 组织共享（P2-B）
	ListSpaceShares(ctx context.Context, spaceID string) ([]*types.CompileSpaceShareInfo, error)
	ShareSpace(ctx context.Context, spaceID string, req *types.ShareCompileSpaceRequest) (*types.CompileSpaceShareInfo, error)
	RemoveSpaceShare(ctx context.Context, spaceID, shareID string) error

	// Skill 自动安装到沙箱配置（P2-B）
	InstallSkill(ctx context.Context, skillID string, req *types.InstallCompileSkillRequest) (*types.CompileSkillInstallResponse, error)

	// 编译图谱同步到 Neo4j（P2-C）
	SyncAssetToNeo4j(ctx context.Context, assetID string) (*types.SyncCompileGraphResponse, error)

	// RenderReferenceContext 把引用的已发布编译资产按查询词渲染成可注入提示词的上下文文本。
	// 单个资产查询失败只跳过，不影响其余资产；全部不可用时返回空串。
	RenderReferenceContext(ctx context.Context, assetIDs []string, query string, limit int) (string, error)

	// P3 收尾：发布资产引用列表、文件解析、实例证据、Skill 安装状态
	ListPublishedAssetInfos(ctx context.Context, kind string) ([]*types.CompilePublishedAssetInfo, error)
	ParseCompileFiles(ctx context.Context, files []*types.CompileUploadFile) (*types.CompileFileParseResponse, error)
	GetInstanceEvidence(ctx context.Context, assetID, kind, instanceID string) (*types.CompileInstanceEvidenceResponse, error)
	GetSkillStatus(ctx context.Context, skillID string) (*types.CompileSkillStatusResponse, error)

	// P4-C 消费效果指标与 Agent 引用率
	GetCompileMetrics(ctx context.Context, query types.CompileMetricsQuery) (*types.CompileMetricsResponse, error)
	RecordAgentCompileTurn(ctx context.Context, sessionID string, hitCompile, hasCitation bool) error
}

// CompileGraphSyncRepository 是编译图谱写入 Neo4j 的适配器接口。
type CompileGraphSyncRepository interface {
	// SyncCompileGraph 用给定资产快照覆盖写入 Neo4j；kbIDs 用于挂载检索标签，
	// 使 GraphRAG 按知识库检索时能够命中编译图谱。
	SyncCompileGraph(
		ctx context.Context, assetID string, kbIDs []string,
		nodes []*types.CompileGraphSyncNode, relations []*types.CompileGraphSyncRelation,
	) error
	// DeleteCompileGraph 删除该资产已同步的编译图谱节点与关系。
	DeleteCompileGraph(ctx context.Context, assetID string) error
}

// CompileRepository 是知识编译的数据访问层。
type CompileRepository interface {
	// 空间
	CreateSpace(ctx context.Context, space *types.CompileSpace) error
	GetSpace(ctx context.Context, tenantID uint64, id string) (*types.CompileSpace, error)
	ListSpaces(ctx context.Context, tenantID uint64, callerUserID string) ([]*types.CompileSpace, error)
	UpdateSpace(ctx context.Context, space *types.CompileSpace) error
	DeleteSpaceCascade(ctx context.Context, tenantID uint64, spaceID string) error

	// 引用知识
	CreateSource(ctx context.Context, source *types.CompileSource) error
	GetSource(ctx context.Context, tenantID uint64, id string) (*types.CompileSource, error)
	ListSources(ctx context.Context, tenantID uint64, spaceID string) ([]*types.CompileSource, error)
	UpdateSource(ctx context.Context, source *types.CompileSource) error
	// ListContinuousSources 跨租户列出 continuous 模式来源，仅供后台水位扫描使用。
	ListContinuousSources(ctx context.Context) ([]*types.CompileSource, error)
	DeleteSource(ctx context.Context, tenantID uint64, id string) error
	DeleteSourcesBySpace(ctx context.Context, tenantID uint64, spaceID string) error

	// 任务
	CreateRun(ctx context.Context, run *types.CompileRun) error
	GetRun(ctx context.Context, tenantID uint64, id string) (*types.CompileRun, error)
	UpdateRun(ctx context.Context, run *types.CompileRun) error
	ListRunsBySpace(ctx context.Context, tenantID uint64, spaceID string) ([]*types.CompileRun, error)
	DeleteRunsBySpace(ctx context.Context, tenantID uint64, spaceID string) error

	// 资产
	CreateAsset(ctx context.Context, asset *types.CompileAsset) error
	GetAsset(ctx context.Context, tenantID uint64, id string) (*types.CompileAsset, error)
	ListAssets(ctx context.Context, tenantID uint64, spaceID string) ([]*types.CompileAsset, error)
	FindAssetBySchema(ctx context.Context, tenantID uint64, spaceID, kind, schemaAssetID string) (*types.CompileAsset, error)
	UpdateAsset(ctx context.Context, asset *types.CompileAsset) error
	UpdateAssetStats(ctx context.Context, tenantID uint64, assetID string, stats, sourceState types.JSON, updatedAt time.Time) error
	DeleteAsset(ctx context.Context, tenantID uint64, id string) error
	DeleteAssetsBySpace(ctx context.Context, tenantID uint64, spaceID string) error
	CreateAssetRevision(ctx context.Context, revision *types.CompileAssetRevision) error
	ListAssetRevisions(ctx context.Context, tenantID uint64, assetID string) ([]*types.CompileAssetRevision, error)
	GetAssetRevision(ctx context.Context, tenantID uint64, assetID string, version int) (*types.CompileAssetRevision, error)
	PublishAssetSnapshot(
		ctx context.Context,
		asset *types.CompileAsset,
		revision *types.CompileAssetRevision,
		entities []*types.CompileEntityRevision,
		relations []*types.CompileRelationRevision,
	) error

	// 实体工作区
	UpsertEntities(ctx context.Context, tenantID uint64, entities []*types.CompileEntity) error
	ListEntities(ctx context.Context, tenantID uint64, assetID string, filter types.CompileInstanceFilter) ([]*types.CompileEntity, int64, error)
	GetEntity(ctx context.Context, tenantID uint64, id string) (*types.CompileEntity, error)
	UpdateEntity(ctx context.Context, entity *types.CompileEntity) error
	UpdateEntities(ctx context.Context, entities []*types.CompileEntity) error
	ListEntitiesByStableKeys(ctx context.Context, tenantID uint64, assetID string, keys []string) ([]*types.CompileEntity, error)
	DeleteEntitiesByAsset(ctx context.Context, tenantID uint64, assetID string) error
	ListEntitySnapshots(ctx context.Context, tenantID uint64, assetID, revisionID string) ([]*types.CompileEntityRevision, error)
	DeleteEntitySnapshotsByAsset(ctx context.Context, tenantID uint64, assetID string) error

	// 关系工作区
	UpsertRelations(ctx context.Context, tenantID uint64, relations []*types.CompileRelation) error
	ListRelations(ctx context.Context, tenantID uint64, assetID string, filter types.CompileInstanceFilter) ([]*types.CompileRelation, int64, error)
	GetRelation(ctx context.Context, tenantID uint64, id string) (*types.CompileRelation, error)
	UpdateRelation(ctx context.Context, relation *types.CompileRelation) error
	UpdateRelations(ctx context.Context, relations []*types.CompileRelation) error
	ListRelationsByStableKeys(ctx context.Context, tenantID uint64, assetID string, keys []string) ([]*types.CompileRelation, error)
	DeleteRelationsByAsset(ctx context.Context, tenantID uint64, assetID string) error
	// MergeEntityWorkspace 在一个事务内保存合并后的目标实体、重连关系并删除被合并实体。
	MergeEntityWorkspace(
		ctx context.Context, tenantID uint64, target *types.CompileEntity, deleteEntityID string,
		relations []*types.CompileRelation, deleteRelationIDs []string,
	) error
	// SplitEntityWorkspace 在一个事务内创建拆分出的新实体并重连关系。
	SplitEntityWorkspace(
		ctx context.Context, tenantID uint64, entity *types.CompileEntity,
		relations []*types.CompileRelation, deleteRelationIDs []string,
	) error
	ListRelationSnapshots(ctx context.Context, tenantID uint64, assetID, revisionID string) ([]*types.CompileRelationRevision, error)
	DeleteRelationSnapshotsByAsset(ctx context.Context, tenantID uint64, assetID string) error

	// 轻量 Skill 指令包
	CreateSkill(ctx context.Context, skill *types.CompileSkill) error
	GetSkill(ctx context.Context, tenantID uint64, id string) (*types.CompileSkill, error)
	ListSkillsBySpace(ctx context.Context, tenantID uint64, spaceID string) ([]*types.CompileSkill, error)
	FindSkillByAsset(ctx context.Context, tenantID uint64, spaceID, assetID string) (*types.CompileSkill, error)
	UpdateSkill(ctx context.Context, skill *types.CompileSkill) error
	DeleteSkill(ctx context.Context, tenantID uint64, id string) error
	DeleteSkillsBySpace(ctx context.Context, tenantID uint64, spaceID string) error

	// 组织共享（P2-B）
	CreateSpaceShare(ctx context.Context, share *types.CompileSpaceShare) error
	GetSpaceShare(ctx context.Context, tenantID uint64, id string) (*types.CompileSpaceShare, error)
	GetSpaceShareBySpaceOrg(ctx context.Context, tenantID uint64, spaceID, orgID string) (*types.CompileSpaceShare, error)
	ListSpaceSharesBySpace(ctx context.Context, tenantID uint64, spaceID string) ([]*types.CompileSpaceShare, error)
	UpdateSpaceShare(ctx context.Context, share *types.CompileSpaceShare) error
	DeleteSpaceShare(ctx context.Context, tenantID uint64, id string) error
	// ListSharedSpaceAccess 列出调用者租户经组织成员关系可读的共享空间访问；spaceID 为空表示全部。
	ListSharedSpaceAccess(ctx context.Context, callerTenantID uint64, spaceID string) ([]*types.CompileSpaceShareAccess, error)
	// ListSharedSpaceAccessByAsset 按资产 ID 列出调用者租户可读的共享空间访问。
	ListSharedSpaceAccessByAsset(ctx context.Context, callerTenantID uint64, assetID string) ([]*types.CompileSpaceShareAccess, error)
}
