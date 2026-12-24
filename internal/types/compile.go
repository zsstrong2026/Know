package types

import (
	"time"

	"gorm.io/gorm"
)

// 知识编译 P0 常量。
const (
	CompileSpaceVisibilityWorkspace = "workspace"
	CompileSpaceVisibilityPrivate   = "private"

	// CompileDefaultAutoApproveThreshold 是高置信度自动通过的默认阈值（开关默认关闭）。
	CompileDefaultAutoApproveThreshold = 0.85
	CompileAutoApproveNote             = "高置信度自动通过"

	CompileRunTypePlan  = "plan"
	CompileRunTypeBuild = "build"

	CompileRunStatusQueued    = "queued"
	CompileRunStatusRunning   = "running"
	CompileRunStatusSucceeded = "succeeded"
	CompileRunStatusFailed    = "failed"
	CompileRunStatusCancelled = "cancelled"

	CompileTemplateOntology = "ontology"
	// CompileTemplateGraph 是独立 PostgreSQL 知识图谱模板（不依赖 Neo4j）。
	CompileTemplateGraph = "graph"

	CompileAssetKindOntologySchema = "ontology_schema"
	CompileAssetKindOntology       = "ontology"
	// CompileAssetKindKnowledgeGraph 是知识图谱资产（工作区实例 + 发布快照，与本体共用表）。
	CompileAssetKindKnowledgeGraph = "knowledge_graph"

	CompileAssetStatusDraft     = "draft"
	CompileAssetStatusPublished = "published"
	CompileAssetStatusOffline   = "offline"

	CompileReviewStatusPending  = "pending"
	CompileReviewStatusApproved = "approved"
	CompileReviewStatusRejected = "rejected"

	CompileSourceModeOnce       = "once"
	CompileSourceModeContinuous = "continuous"

	CompileScopeTypeKB        = "kb"
	CompileScopeTypeFolder    = "folder"
	CompileScopeTypeKnowledge = "knowledge"
	// CompileScopeTypeWiki 表示以 Wiki 页面（slug 或分类目录）作为编译输入。
	CompileScopeTypeWiki = "wiki"
)

// CompileSpace 是按业务域划分的编译容器。
type CompileSpace struct {
	ID             string `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID       uint64 `json:"tenant_id" gorm:"index"`
	Name           string `json:"name" gorm:"type:varchar(255);not null"`
	Description    string `json:"description" gorm:"type:text;not null;default:''"`
	Visibility     string `json:"visibility" gorm:"type:varchar(16);not null;default:'workspace'"`
	DefaultModelID string `json:"default_model_id" gorm:"type:varchar(64);not null;default:''"`
	// AutoApproveEnabled 是高置信度自动通过开关，默认关闭。
	AutoApproveEnabled bool `json:"auto_approve_enabled" gorm:"not null;default:false"`
	// AutoApproveThreshold 是自动通过的置信度阈值，仅开关开启时生效。
	AutoApproveThreshold float64        `json:"auto_approve_threshold" gorm:"type:numeric(5,4);not null;default:0.85"`
	CreatedBy            string         `json:"created_by" gorm:"type:varchar(64);not null;default:''"`
	CreatedAt            time.Time      `json:"created_at"`
	UpdatedAt            time.Time      `json:"updated_at"`
	DeletedAt            gorm.DeletedAt `json:"deleted_at" gorm:"index"`

	// 以下字段仅用于返回组织共享空间的只读元信息与列表统计，不落库。
	Shared           bool   `json:"shared,omitempty" gorm:"-"`
	SourceTenantID   uint64 `json:"source_tenant_id,omitempty" gorm:"-"`
	Permission       string `json:"permission,omitempty" gorm:"-"`
	OrganizationID   string `json:"organization_id,omitempty" gorm:"-"`
	OrganizationName string `json:"organization_name,omitempty" gorm:"-"`
	SourceCount      int    `json:"source_count,omitempty" gorm:"-"`
	AssetCount       int    `json:"asset_count,omitempty" gorm:"-"`
	// AutoApprovedCount 仅用于 UpdateSpace 响应：本次自动通过回扫命中的实例数，不落库。
	AutoApprovedCount int `json:"auto_approved_count,omitempty" gorm:"-"`
}

func (CompileSpace) TableName() string { return "compile_spaces" }

// CompileSpaceShare 记录编译空间共享到协作组织的配置（只读查看已发布资产）。
type CompileSpaceShare struct {
	ID             string         `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID       uint64         `json:"tenant_id" gorm:"index"`
	SpaceID        string         `json:"space_id" gorm:"type:varchar(36);not null;index"`
	OrganizationID string         `json:"organization_id" gorm:"type:varchar(36);not null;index"`
	SharedByUserID string         `json:"shared_by_user_id" gorm:"type:varchar(64);not null;default:''"`
	Permission     OrgMemberRole  `json:"permission" gorm:"type:varchar(32);not null;default:'viewer'"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
	DeletedAt      gorm.DeletedAt `json:"deleted_at" gorm:"index"`
}

func (CompileSpaceShare) TableName() string { return "compile_space_shares" }

// CompileSpaceShareInfo 是共享配置的展示信息（含空间名与组织名）。
type CompileSpaceShareInfo struct {
	*CompileSpaceShare
	SpaceName        string `json:"space_name,omitempty"`
	OrganizationName string `json:"organization_name,omitempty"`
}

// CompileSpaceShareAccess 是仓储层解析出的「调用者租户经组织获得的共享访问」中间行。
type CompileSpaceShareAccess struct {
	ShareID          string        `json:"share_id" gorm:"column:share_id"`
	TenantID         uint64        `json:"tenant_id"`
	SpaceID          string        `json:"space_id"`
	OrganizationID   string        `json:"organization_id"`
	SharedByUserID   string        `json:"shared_by_user_id"`
	Permission       OrgMemberRole `json:"permission"`
	CreatedAt        time.Time     `json:"created_at"`
	UpdatedAt        time.Time     `json:"updated_at"`
	OrganizationName string        `json:"organization_name"`
	MemberRole       OrgMemberRole `json:"member_role"`
}

// CompileSource 是编译空间引用的知识范围。
type CompileSource struct {
	ID           string         `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID     uint64         `json:"tenant_id" gorm:"index"`
	SpaceID      string         `json:"space_id" gorm:"type:varchar(36);not null;index"`
	Mode         string         `json:"mode" gorm:"type:varchar(16);not null;default:'once'"`
	KBID         string         `json:"kb_id" gorm:"type:varchar(36);not null;index"`
	ScopeType    string         `json:"scope_type" gorm:"type:varchar(16);not null"`
	ScopeIDs     StringArray    `json:"scope_ids" gorm:"type:json"`
	LastSyncedAt *time.Time     `json:"last_synced_at,omitempty"`
	Watermark    JSON           `json:"watermark,omitempty" gorm:"type:json"`
	Status       string         `json:"status" gorm:"type:varchar(16);not null;default:'active'"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
	DeletedAt    gorm.DeletedAt `json:"deleted_at" gorm:"index"`
}

func (CompileSource) TableName() string { return "compile_sources" }

// CompileSourceWatermark 是持续导入的文档级水位：记录已处理文档的 updated_at。
type CompileSourceWatermark struct {
	Docs     map[string]string `json:"docs,omitempty"`
	SyncedAt *time.Time        `json:"synced_at,omitempty"`
}

// CompileRunScope 记录增量构建任务的处理范围（来源与变更文档）。
type CompileRunScope struct {
	Incremental bool        `json:"incremental,omitempty"`
	SourceID    string      `json:"source_id,omitempty"`
	DocIDs      StringArray `json:"doc_ids,omitempty"`
	// SourceIDs 是本次任务通过 @ 引用的编译来源 ID；为空表示使用空间全部来源。
	SourceIDs StringArray `json:"source_ids,omitempty"`
	// SkillIDs 是本次任务在会话中调用的 Skill（官方 Skill 或工作区技能目录 ID）。
	SkillIDs StringArray `json:"skill_ids,omitempty"`
	// Skills 是创建任务时固化的 Skill 指令快照，避免执行期工作区技能被修改导致结果漂移。
	Skills []CompileRunSkill `json:"skills,omitempty"`
}

// CompileRunSkill 是一次编译任务调用的 Skill 指令快照。
type CompileRunSkill struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Instructions string `json:"instructions"`
}

// CompileProgress 描述一次编译任务的阶段进度。
type CompileProgress struct {
	Stage         string      `json:"stage"`
	Total         int         `json:"total"`
	Done          int         `json:"done"`
	Failed        int         `json:"failed"`
	CurrentStep   string      `json:"current_step,omitempty"`
	CompletedDocs StringArray `json:"completed_docs,omitempty"`
}

// CompileRun 是一次编译动作。
type CompileRun struct {
	ID             string     `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID       uint64     `json:"tenant_id" gorm:"index"`
	SpaceID        string     `json:"space_id" gorm:"type:varchar(36);not null;index"`
	Type           string     `json:"type" gorm:"type:varchar(16);not null"`
	Template       string     `json:"template" gorm:"type:varchar(32);not null;default:'ontology'"`
	Prompt         string     `json:"prompt" gorm:"type:text;not null;default:''"`
	InputSchema    JSON       `json:"input_schema,omitempty" gorm:"type:json"`
	SourceSnapshot JSON       `json:"source_snapshot,omitempty" gorm:"type:json"`
	TargetAssetID  string     `json:"target_asset_id" gorm:"type:varchar(36);not null;default:''"`
	ModelID        string     `json:"model_id" gorm:"type:varchar(64);not null;default:''"`
	Status         string     `json:"status" gorm:"type:varchar(16);not null;default:'queued'"`
	Progress       JSON       `json:"progress,omitempty" gorm:"type:json"`
	Error          string     `json:"error" gorm:"type:text;not null;default:''"`
	CreatedBy      string     `json:"created_by" gorm:"type:varchar(64);not null;default:''"`
	StartedAt      *time.Time `json:"started_at,omitempty"`
	FinishedAt     *time.Time `json:"finished_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

func (CompileRun) TableName() string { return "compile_runs" }

// CompileSourceState 记录已发布资产与源文档的一致性状态。
type CompileSourceState struct {
	MissingDocs StringArray `json:"missing_docs,omitempty"`
	UpdatedDocs StringArray `json:"updated_docs,omitempty"`
	CheckedAt   *time.Time  `json:"checked_at,omitempty"`
}

// CompileAsset 是可发布的编译产物。
type CompileAsset struct {
	ID             string         `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID       uint64         `json:"tenant_id" gorm:"index"`
	SpaceID        string         `json:"space_id" gorm:"type:varchar(36);not null;index"`
	Kind           string         `json:"kind" gorm:"type:varchar(32);not null"`
	SchemaAssetID  string         `json:"schema_asset_id" gorm:"type:varchar(36);not null;default:''"`
	Name           string         `json:"name" gorm:"type:varchar(255);not null"`
	Description    string         `json:"description" gorm:"type:text;not null;default:''"`
	Status         string         `json:"status" gorm:"type:varchar(16);not null;default:'draft'"`
	CurrentVersion int            `json:"current_version" gorm:"not null;default:0"`
	Content        JSON           `json:"content,omitempty" gorm:"type:json"`
	Stats          JSON           `json:"stats,omitempty" gorm:"type:json"`
	SourceRefs     StringArray    `json:"source_refs" gorm:"type:json"`
	SourceState    JSON           `json:"source_state,omitempty" gorm:"type:json"`
	PublishedAt    *time.Time     `json:"published_at,omitempty"`
	CreatedBy      string         `json:"created_by" gorm:"type:varchar(64);not null;default:''"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
	DeletedAt      gorm.DeletedAt `json:"deleted_at" gorm:"index"`
}

func (CompileAsset) TableName() string { return "compile_assets" }

// CompileAssetRevision 是资产版本的元数据与统计快照。
type CompileAssetRevision struct {
	ID            string    `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID      uint64    `json:"tenant_id" gorm:"index"`
	AssetID       string    `json:"asset_id" gorm:"type:varchar(36);not null;index"`
	Version       int       `json:"version" gorm:"not null"`
	Content       JSON      `json:"content,omitempty" gorm:"type:json"`
	ChangeSummary string    `json:"change_summary" gorm:"type:text;not null;default:''"`
	CreatedBy     string    `json:"created_by" gorm:"type:varchar(64);not null;default:''"`
	CreatedAt     time.Time `json:"created_at"`
}

func (CompileAssetRevision) TableName() string { return "compile_asset_revisions" }

// CompileSkill 是空间生成的轻量 Skill 指令包记录：仅含 SKILL.md，说明如何调用编译 MCP / REST 工具。
type CompileSkill struct {
	ID          string    `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID    uint64    `json:"tenant_id" gorm:"index"`
	SpaceID     string    `json:"space_id" gorm:"type:varchar(36);not null;index"`
	AssetID     string    `json:"asset_id" gorm:"type:varchar(36);not null;default:''"`
	CatalogID   string    `json:"catalog_id" gorm:"type:varchar(64);not null;default:''"`
	Name        string    `json:"name" gorm:"type:varchar(255);not null"`
	Description string    `json:"description" gorm:"type:text;not null;default:''"`
	Archive     []byte    `json:"-" gorm:"type:bytea;not null"`
	CreatedBy   string    `json:"created_by" gorm:"type:varchar(64);not null;default:''"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (CompileSkill) TableName() string { return "compile_skills" }

// CompileConflictCandidate 是一个冲突候选值及其证据。
type CompileConflictCandidate struct {
	Value         interface{} `json:"value"`
	EvidenceCount int         `json:"evidence_count"`
	Confidence    float64     `json:"confidence"`
	SourceRefs    StringArray `json:"source_refs,omitempty"`
	ChunkRefs     StringArray `json:"chunk_refs,omitempty"`
}

// CompileConflict 记录同一属性在不同来源中的冲突。
type CompileConflict struct {
	Attribute  string                     `json:"attribute"`
	Chosen     interface{}                `json:"chosen,omitempty"`
	Candidates []CompileConflictCandidate `json:"candidates,omitempty"`
}

// CompileEntity 是工作区的对象实例，也是实例数据的唯一真源。
type CompileEntity struct {
	ID              string      `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID        uint64      `json:"tenant_id" gorm:"index"`
	AssetID         string      `json:"asset_id" gorm:"type:varchar(36);not null;index"`
	StableKey       string      `json:"stable_key" gorm:"type:varchar(512);not null"`
	EntityType      string      `json:"entity_type" gorm:"type:varchar(128);not null"`
	Name            string      `json:"name" gorm:"type:varchar(512);not null"`
	Label           string      `json:"label" gorm:"type:varchar(512);not null;default:''"`
	Aliases         StringArray `json:"aliases" gorm:"type:json"`
	Properties      JSON        `json:"properties" gorm:"type:json"`
	DraftProperties JSON        `json:"draft_properties,omitempty" gorm:"type:json"`
	Conflicts       JSON        `json:"conflicts,omitempty" gorm:"type:json"`
	QualityFlags    StringArray `json:"quality_flags,omitempty" gorm:"type:json"`
	SourceRefs      StringArray `json:"source_refs" gorm:"type:json"`
	ChunkRefs       StringArray `json:"chunk_refs" gorm:"type:json"`
	Confidence      float64     `json:"confidence" gorm:"type:numeric(5,4);not null;default:0"`
	ReviewStatus    string      `json:"review_status" gorm:"type:varchar(16);not null;default:'pending'"`
	ReviewNote      string      `json:"review_note" gorm:"type:text;not null;default:''"`
	CreatedAt       time.Time   `json:"created_at"`
	UpdatedAt       time.Time   `json:"updated_at"`
}

func (CompileEntity) TableName() string { return "compile_entities" }

// CompileRelation 是工作区的关系实例。
type CompileRelation struct {
	ID              string      `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID        uint64      `json:"tenant_id" gorm:"index"`
	AssetID         string      `json:"asset_id" gorm:"type:varchar(36);not null;index"`
	StableKey       string      `json:"stable_key" gorm:"type:varchar(512);not null"`
	RelationType    string      `json:"relation_type" gorm:"type:varchar(128);not null"`
	Name            string      `json:"name" gorm:"type:varchar(512);not null"`
	Label           string      `json:"label" gorm:"type:varchar(512);not null;default:''"`
	SourceEntityID  string      `json:"source_entity_id" gorm:"type:varchar(36);not null;default:''"`
	TargetEntityID  string      `json:"target_entity_id" gorm:"type:varchar(36);not null;default:''"`
	Properties      JSON        `json:"properties" gorm:"type:json"`
	DraftProperties JSON        `json:"draft_properties,omitempty" gorm:"type:json"`
	Conflicts       JSON        `json:"conflicts,omitempty" gorm:"type:json"`
	QualityFlags    StringArray `json:"quality_flags,omitempty" gorm:"type:json"`
	SourceRefs      StringArray `json:"source_refs" gorm:"type:json"`
	ChunkRefs       StringArray `json:"chunk_refs" gorm:"type:json"`
	Confidence      float64     `json:"confidence" gorm:"type:numeric(5,4);not null;default:0"`
	ReviewStatus    string      `json:"review_status" gorm:"type:varchar(16);not null;default:'pending'"`
	ReviewNote      string      `json:"review_note" gorm:"type:text;not null;default:''"`
	CreatedAt       time.Time   `json:"created_at"`
	UpdatedAt       time.Time   `json:"updated_at"`
}

func (CompileRelation) TableName() string { return "compile_relations" }

// CompileEntityRevision 是发布版本中的不可变对象实例快照。
type CompileEntityRevision struct {
	ID         string      `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID   uint64      `json:"tenant_id" gorm:"index"`
	AssetID    string      `json:"asset_id" gorm:"type:varchar(36);not null;index"`
	RevisionID string      `json:"revision_id" gorm:"type:varchar(36);not null;index"`
	StableKey  string      `json:"stable_key" gorm:"type:varchar(512);not null"`
	EntityType string      `json:"entity_type" gorm:"type:varchar(128);not null"`
	Name       string      `json:"name" gorm:"type:varchar(512);not null"`
	Label      string      `json:"label" gorm:"type:varchar(512);not null;default:''"`
	Properties JSON        `json:"properties" gorm:"type:json"`
	SourceRefs StringArray `json:"source_refs" gorm:"type:json"`
	ChunkRefs  StringArray `json:"chunk_refs" gorm:"type:json"`
	Confidence float64     `json:"confidence" gorm:"type:numeric(5,4);not null;default:0"`
	CreatedAt  time.Time   `json:"created_at"`
}

func (CompileEntityRevision) TableName() string { return "compile_entity_revisions" }

// CompileRelationRevision 是发布版本中的不可变关系实例快照。
type CompileRelationRevision struct {
	ID              string      `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID        uint64      `json:"tenant_id" gorm:"index"`
	AssetID         string      `json:"asset_id" gorm:"type:varchar(36);not null;index"`
	RevisionID      string      `json:"revision_id" gorm:"type:varchar(36);not null;index"`
	StableKey       string      `json:"stable_key" gorm:"type:varchar(512);not null"`
	RelationType    string      `json:"relation_type" gorm:"type:varchar(128);not null"`
	Name            string      `json:"name" gorm:"type:varchar(512);not null"`
	Label           string      `json:"label" gorm:"type:varchar(512);not null;default:''"`
	SourceEntityKey string      `json:"source_entity_key" gorm:"type:varchar(512);not null;default:''"`
	TargetEntityKey string      `json:"target_entity_key" gorm:"type:varchar(512);not null;default:''"`
	Properties      JSON        `json:"properties" gorm:"type:json"`
	SourceRefs      StringArray `json:"source_refs" gorm:"type:json"`
	ChunkRefs       StringArray `json:"chunk_refs" gorm:"type:json"`
	Confidence      float64     `json:"confidence" gorm:"type:numeric(5,4);not null;default:0"`
	CreatedAt       time.Time   `json:"created_at"`
}

func (CompileRelationRevision) TableName() string { return "compile_relation_revisions" }

// CompileSchema 是本体 Schema 提案与发布内容。
type CompileSchema struct {
	Objects   []CompileObjectSchema   `json:"objects"`
	Relations []CompileRelationSchema `json:"relations"`
}

type CompileObjectSchema struct {
	Name        string                   `json:"name"`
	Label       string                   `json:"label,omitempty"`
	Description string                   `json:"description,omitempty"`
	Attributes  []CompileAttributeSchema `json:"attributes,omitempty"`
}

type CompileAttributeSchema struct {
	Name        string   `json:"name"`
	Label       string   `json:"label,omitempty"`
	Type        string   `json:"type"`
	Required    bool     `json:"required,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Description string   `json:"description,omitempty"`
}

type CompileRelationSchema struct {
	Name        string `json:"name"`
	Label       string `json:"label,omitempty"`
	From        string `json:"from"`
	To          string `json:"to"`
	Cardinality string `json:"cardinality,omitempty"`
	Description string `json:"description,omitempty"`
}

// CompileInstanceFilter 是工作区实例列表筛选条件。
type CompileInstanceFilter struct {
	EntityType   string `json:"entity_type,omitempty"`
	RelationType string `json:"relation_type,omitempty"`
	Status       string `json:"status,omitempty"`
	Query        string `json:"query,omitempty"`
	SourceDocID  string `json:"source_doc_id,omitempty"`
	Page         int    `json:"page,omitempty"`
	PageSize     int    `json:"page_size,omitempty"`
}

// CompileInstanceListResponse 是实例列表响应。
type CompileInstanceListResponse struct {
	Items    interface{} `json:"items"`
	Total    int64       `json:"total"`
	Page     int         `json:"page"`
	PageSize int         `json:"page_size"`
}

// ---- 请求与响应 ----

type CreateCompileSpaceRequest struct {
	Name                 string  `json:"name" binding:"required"`
	Description          string  `json:"description"`
	Visibility           string  `json:"visibility"`
	DefaultModelID       string  `json:"default_model_id"`
	AutoApproveEnabled   bool    `json:"auto_approve_enabled"`
	AutoApproveThreshold float64 `json:"auto_approve_threshold"`
}

type UpdateCompileSpaceRequest struct {
	Name                 *string  `json:"name,omitempty"`
	Description          *string  `json:"description,omitempty"`
	Visibility           *string  `json:"visibility,omitempty"`
	DefaultModelID       *string  `json:"default_model_id,omitempty"`
	AutoApproveEnabled   *bool    `json:"auto_approve_enabled,omitempty"`
	AutoApproveThreshold *float64 `json:"auto_approve_threshold,omitempty"`
}

type CompileSpaceListResponse struct {
	Spaces []*CompileSpace `json:"spaces"`
}

type AddCompileSourceRequest struct {
	KBID      string   `json:"kb_id" binding:"required"`
	ScopeType string   `json:"scope_type" binding:"required"`
	ScopeIDs  []string `json:"scope_ids"`
	Mode      string   `json:"mode"`
}

type CompileSourceListResponse struct {
	Sources []*CompileSource `json:"sources"`
}

// SyncCompileSourceRequest 是触发来源增量同步的请求；asset_id 为空时使用空间内最新的本体实例资产。
type SyncCompileSourceRequest struct {
	AssetID string `json:"asset_id,omitempty"`
}

// CompileSourceSyncResponse 是来源增量同步的响应。
type CompileSourceSyncResponse struct {
	SourceID       string      `json:"source_id"`
	AssetID        string      `json:"asset_id"`
	Mode           string      `json:"mode"`
	Added          int         `json:"added"`
	Updated        int         `json:"updated"`
	Changed        int         `json:"changed"`
	DocIDs         StringArray `json:"doc_ids,omitempty"`
	Run            *CompileRun `json:"run,omitempty"`
	AlreadyRunning bool        `json:"already_running,omitempty"`
	Message        string      `json:"message,omitempty"`
}

// MergeCompileEntitiesRequest 是把 source_entity_id 合并进 target_entity_id 的请求。
type MergeCompileEntitiesRequest struct {
	SourceEntityID string `json:"source_entity_id" binding:"required"`
	TargetEntityID string `json:"target_entity_id" binding:"required"`
}

// MergeCompileEntitiesResponse 是实例合并结果。
type MergeCompileEntitiesResponse struct {
	Entity          *CompileEntity `json:"entity"`
	MovedRelations  int            `json:"moved_relations"`
	MergedRelations int            `json:"merged_relations"`
}

// SplitCompileEntityRequest 是从原实体拆分出新实体的请求。
type SplitCompileEntityRequest struct {
	EntityID    string   `json:"entity_id" binding:"required"`
	Name        string   `json:"name" binding:"required"`
	EntityType  string   `json:"entity_type,omitempty"`
	Properties  JSON     `json:"properties,omitempty"`
	RelationIDs []string `json:"relation_ids,omitempty"`
}

// SplitCompileEntityResponse 是实例拆分结果。
type SplitCompileEntityResponse struct {
	Entity    *CompileEntity     `json:"entity"`
	Relations []*CompileRelation `json:"relations,omitempty"`
}

type CreateCompileRunRequest struct {
	Type          string `json:"type" binding:"required"`
	Template      string `json:"template"`
	Prompt        string `json:"prompt"`
	InputSchema   JSON   `json:"input_schema,omitempty"`
	TargetAssetID string `json:"target_asset_id,omitempty"`
	ModelID       string `json:"model_id,omitempty"`
	// SourceIDs 仅使用指定引用来源编译；为空表示使用空间内全部引用知识。
	SourceIDs StringArray `json:"source_ids,omitempty"`
	// SkillIDs 调用官方 Skill 或工作区技能目录 Skill，指令注入本次编译提示词。
	SkillIDs StringArray `json:"skill_ids,omitempty"`
}

type PublishCompileAssetRequest struct {
	ChangeSummary     string `json:"change_summary"`
	TargetAssetID     string `json:"target_asset_id,omitempty"`
	InstanceAssetName string `json:"instance_asset_name,omitempty"`
}

type RevertCompileAssetRequest struct {
	Version int `json:"version" binding:"required"`
}

type UpdateCompileDraftRequest struct {
	Properties JSON `json:"properties" binding:"required"`
}

type ReviewCompileInstancesRequest struct {
	Kind     string                `json:"kind" binding:"required"` // entity / relation
	Decision string                `json:"decision" binding:"required"`
	IDs      []string              `json:"ids,omitempty"`
	All      bool                  `json:"all,omitempty"`
	Filter   CompileInstanceFilter `json:"filter,omitempty"`
}

type CompileAssetDetailResponse struct {
	Asset     *CompileAsset           `json:"asset"`
	Revisions []*CompileAssetRevision `json:"revisions,omitempty"`
	Schema    *CompileSchema          `json:"schema,omitempty"`
}

type CompileExportResult struct {
	Filename    string
	ContentType string
	Data        []byte
}

// CompileGraphQuery 是图谱探索视图查询条件。
type CompileGraphQuery struct {
	Status string `json:"status,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

// CompileGraphNode 是图谱视图中的节点（来自工作区实体）。
type CompileGraphNode struct {
	ID           string      `json:"id"`
	StableKey    string      `json:"stable_key"`
	EntityType   string      `json:"entity_type"`
	Name         string      `json:"name"`
	Label        string      `json:"label"`
	Properties   JSON        `json:"properties"`
	QualityFlags StringArray `json:"quality_flags,omitempty"`
	ReviewStatus string      `json:"review_status"`
	Confidence   float64     `json:"confidence"`
	Degree       int         `json:"degree"`
}

// CompileGraphEdge 是图谱视图中的边（来自工作区关系）。
type CompileGraphEdge struct {
	ID           string  `json:"id"`
	StableKey    string  `json:"stable_key"`
	RelationType string  `json:"relation_type"`
	Name         string  `json:"name"`
	Label        string  `json:"label"`
	Source       string  `json:"source"`
	Target       string  `json:"target"`
	Properties   JSON    `json:"properties"`
	ReviewStatus string  `json:"review_status"`
	Confidence   float64 `json:"confidence"`
}

// CompileGraphResponse 是图谱探索视图响应。
type CompileGraphResponse struct {
	AssetID    string              `json:"asset_id"`
	AssetName  string              `json:"asset_name"`
	AssetKind  string              `json:"asset_kind"`
	Nodes      []*CompileGraphNode `json:"nodes"`
	Edges      []*CompileGraphEdge `json:"edges"`
	TotalNodes int                 `json:"total_nodes"`
	TotalEdges int                 `json:"total_edges"`
}

// CompileQueryRequest 是已发布资产查询请求（Agent / MCP / REST 共用）。
type CompileQueryRequest struct {
	EntityType    string   `json:"entity_type,omitempty"`
	RelationType  string   `json:"relation_type,omitempty"`
	Query         string   `json:"query,omitempty"`
	EntityKeys    []string `json:"entity_keys,omitempty"`
	Limit         int      `json:"limit,omitempty"`
	IncludeSchema bool     `json:"include_schema,omitempty"`
}

// CompileQueryResponse 是已发布资产查询结果，仅包含当前发布版本的不可变快照。
type CompileQueryResponse struct {
	AssetID        string                     `json:"asset_id"`
	AssetName      string                     `json:"asset_name"`
	Version        int                        `json:"version"`
	Schema         *CompileSchema             `json:"schema,omitempty"`
	Entities       []*CompileEntityRevision   `json:"entities"`
	Relations      []*CompileRelationRevision `json:"relations"`
	TotalEntities  int                        `json:"total_entities"`
	TotalRelations int                        `json:"total_relations"`
}

// 编译 Skill 数据模式：embedded 为自包含数据包（SKILL.md + 实例快照），query_only 为仅指令包（在线查询）。
const (
	CompileSkillModeEmbedded  = "embedded"
	CompileSkillModeQueryOnly = "query_only"
)

// GenerateCompileSkillRequest 是生成轻量 Skill 指令包的请求。
type GenerateCompileSkillRequest struct {
	AssetID string `json:"asset_id" binding:"required"`
	Mode    string `json:"mode,omitempty"`
}

// CompileSkillListResponse 是空间 Skill 列表响应。
type CompileSkillListResponse struct {
	Skills []*CompileSkill `json:"skills"`
}

// ---- 质量报告（P2-A） ----

// CompileQualityReportQuery 是资产质量报告查询条件。
type CompileQualityReportQuery struct {
	LowConfidenceThreshold float64 `json:"low_confidence_threshold,omitempty"`
	Limit                  int     `json:"limit,omitempty"`
}

// CompileQualityIssue 是低质量实例条目（低置信度 / 冲突 / 缺少证据 / 带质量提示）。
type CompileQualityIssue struct {
	Kind         string      `json:"kind"` // entity / relation
	ID           string      `json:"id"`
	Type         string      `json:"type"`
	Name         string      `json:"name"`
	Confidence   float64     `json:"confidence"`
	ReviewStatus string      `json:"review_status"`
	QualityFlags StringArray `json:"quality_flags,omitempty"`
	Conflicts    int         `json:"conflicts"`
	HasEvidence  bool        `json:"has_evidence"`
	Reasons      StringArray `json:"reasons"`
}

// CompileQualityReport 是单个编译资产的质量报告。
type CompileQualityReport struct {
	AssetID        string    `json:"asset_id"`
	AssetName      string    `json:"asset_name"`
	AssetKind      string    `json:"asset_kind"`
	AssetStatus    string    `json:"asset_status"`
	CurrentVersion int       `json:"current_version"`
	GeneratedAt    time.Time `json:"generated_at"`

	EntityTotal      int `json:"entity_total"`
	EntityPending    int `json:"entity_pending"`
	EntityApproved   int `json:"entity_approved"`
	EntityRejected   int `json:"entity_rejected"`
	RelationTotal    int `json:"relation_total"`
	RelationPending  int `json:"relation_pending"`
	RelationApproved int `json:"relation_approved"`
	RelationRejected int `json:"relation_rejected"`

	ReviewProgress     float64        `json:"review_progress"`
	EvidenceCovered    int            `json:"evidence_covered"`
	EvidenceCoverage   float64        `json:"evidence_coverage"`
	AverageConfidence  float64        `json:"average_confidence"`
	LowConfidenceCount int            `json:"low_confidence_count"`
	ConflictCount      int            `json:"conflict_count"`
	FlaggedCount       int            `json:"flagged_count"`
	QualityFlagCounts  map[string]int `json:"quality_flag_counts,omitempty"`

	SchemaCoveredDocs int     `json:"schema_covered_docs"`
	SchemaTotalDocs   int     `json:"schema_total_docs"`
	SchemaCoverage    float64 `json:"schema_coverage"`
	SchemaObjects     int     `json:"schema_objects,omitempty"`
	SchemaRelations   int     `json:"schema_relations,omitempty"`

	MissingDocs int `json:"missing_docs"`
	UpdatedDocs int `json:"updated_docs"`

	LowConfidenceThreshold float64                `json:"low_confidence_threshold"`
	IssueTotal             int                    `json:"issue_total"`
	Issues                 []*CompileQualityIssue `json:"issues"`
}

// ---- 行业模板（P2-A） ----

// CompileTemplateInfo 是预置行业模板（含初始 Schema 与推荐编译目标）。
type CompileTemplateInfo struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Scenario    string         `json:"scenario"`
	Goal        string         `json:"goal"`
	Schema      *CompileSchema `json:"schema"`
}

// CompileTemplateListResponse 是行业模板列表响应。
type CompileTemplateListResponse struct {
	Templates []*CompileTemplateInfo `json:"templates"`
}

// CompileOfficialSkill 是知识编译内置的官方 Skill：既可展示调用说明，也可在会话中选择调用。
type CompileOfficialSkill struct {
	ID                string         `json:"id"`
	Name              string         `json:"name"`
	Template          string         `json:"template"` // ontology / graph
	Description       string         `json:"description"`
	Usage             string         `json:"usage"`
	RecommendedPrompt string         `json:"recommended_prompt,omitempty"`
	Instructions      string         `json:"instructions,omitempty"`
	Schema            *CompileSchema `json:"schema,omitempty"`
}

// CompileOfficialSkillListResponse 是官方 Skill 列表响应。
type CompileOfficialSkillListResponse struct {
	Skills []*CompileOfficialSkill `json:"skills"`
}

// CreateCompileSpaceFromTemplateRequest 是一键按行业模板创建空间的请求。
type CreateCompileSpaceFromTemplateRequest struct {
	TemplateID  string `json:"template_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Visibility  string `json:"visibility"`
}

// CreateCompileSpaceFromTemplateResponse 是一键按行业模板创建空间的结果。
type CreateCompileSpaceFromTemplateResponse struct {
	Space    *CompileSpace        `json:"space"`
	Asset    *CompileAsset        `json:"asset"`
	Template *CompileTemplateInfo `json:"template"`
}

// ---- 组织共享与 Skill 自动安装（P2-B） ----

// ShareCompileSpaceRequest 是把编译空间共享到组织的请求。
type ShareCompileSpaceRequest struct {
	OrganizationID string        `json:"organization_id" binding:"required"`
	Permission     OrgMemberRole `json:"permission"`
}

type CompileSpaceShareListResponse struct {
	Shares []*CompileSpaceShareInfo `json:"shares"`
}

type CompileSpaceShareResponse struct {
	Share *CompileSpaceShareInfo `json:"share"`
}

// InstallCompileSkillRequest 是把编译轻量 Skill 安装到沙箱配置的请求。
type InstallCompileSkillRequest struct {
	SandboxConfigIDs []string `json:"sandbox_config_ids" binding:"required"`
}

// CompileSkillInstallResponse 是 Skill 安装结果：installs 与 errors 按沙箱配置 ID 映射。
type CompileSkillInstallResponse struct {
	SkillID      string            `json:"skill_id"`
	CatalogID    string            `json:"catalog_id"`
	Success      bool              `json:"success"`
	Installs     map[string]string `json:"installs"`
	Errors       map[string]string `json:"errors,omitempty"`
	Started      []string          `json:"started"`
	Failed       []string          `json:"failed,omitempty"`
	RollbackNote string            `json:"rollback_note,omitempty"`
}

// CompileCatalogInstallResult 是技能目录适配器返回的逐沙箱安装结果。
type CompileCatalogInstallResult struct {
	Installs map[string]string
	Errors   map[string]string
}

// ---- Neo4j 图谱同步（P2-C） ----

// CompileGraphSourceKind 是编译同步写入 Neo4j 时的来源标记值（P4-B）。
const CompileGraphSourceKind = "compile"

// CompileGraphSyncNode 是同步到 Neo4j 的编译实体节点。
type CompileGraphSyncNode struct {
	Name        string   `json:"name"`
	EntityType  string   `json:"entity_type"`
	KnowledgeID string   `json:"knowledge_id"`
	Chunks      []string `json:"chunks,omitempty"`
	Attributes  []string `json:"attributes,omitempty"`
}

// CompileGraphSyncRelation 是同步到 Neo4j 的编译关系边。
type CompileGraphSyncRelation struct {
	SourceName        string `json:"source_name"`
	SourceEntityType  string `json:"source_entity_type"`
	SourceKnowledgeID string `json:"source_knowledge_id"`
	TargetName        string `json:"target_name"`
	TargetEntityType  string `json:"target_entity_type"`
	TargetKnowledgeID string `json:"target_knowledge_id"`
	RelationType      string `json:"relation_type"`
}

// SyncCompileGraphResponse 是编译图谱同步到 Neo4j 的结果。
type SyncCompileGraphResponse struct {
	AssetID        string    `json:"asset_id"`
	Synced         bool      `json:"synced"`
	Nodes          int       `json:"nodes"`
	Relations      int       `json:"relations"`
	KnowledgeBases []string  `json:"knowledge_bases"`
	SyncedAt       time.Time `json:"synced_at"`
}

// ---- P3 收尾：引用入口、文件解析、证据查看与 Skill 状态 ----

// CompilePublishedAssetInfo 是全局已发布资产引用列表的一项（带空间名）。
type CompilePublishedAssetInfo struct {
	Asset     *CompileAsset `json:"asset"`
	SpaceName string        `json:"space_name"`
}

type CompilePublishedAssetListResponse struct {
	Assets []*CompilePublishedAssetInfo `json:"assets"`
}

// CompileUploadFile 是待解析的上传文件（提示词 / Schema 辅助材料）。
type CompileUploadFile struct {
	Name    string
	Content []byte
}

// CompileParsedFile 是单个上传文件的解析结果；Kind 为 schema / text。
type CompileParsedFile struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Text  string `json:"text,omitempty"`
	Error string `json:"error,omitempty"`
}

type CompileFileParseResponse struct {
	Files []*CompileParsedFile `json:"files"`
}

// CompileEvidenceChunk 是实例证据切片的展示内容（真实切片或 Wiki 虚拟切片）。
type CompileEvidenceChunk struct {
	ChunkID        string `json:"chunk_id"`
	KnowledgeID    string `json:"knowledge_id,omitempty"`
	KnowledgeTitle string `json:"knowledge_title,omitempty"`
	Content        string `json:"content"`
	StartAt        int    `json:"start_at,omitempty"`
	EndAt          int    `json:"end_at,omitempty"`
	Source         string `json:"source"` // chunk / wiki
	WikiSlug       string `json:"wiki_slug,omitempty"`
	WikiVersion    int    `json:"wiki_version,omitempty"`
}

// CompileInstanceEvidenceResponse 是实例来源证据与冲突候选。
type CompileInstanceEvidenceResponse struct {
	AssetID       string                  `json:"asset_id"`
	Kind          string                  `json:"kind"` // entity / relation
	InstanceID    string                  `json:"instance_id"`
	Name          string                  `json:"name"`
	Type          string                  `json:"type"`
	Confidence    float64                 `json:"confidence"`
	ReviewStatus  string                  `json:"review_status"`
	SourceRefs    StringArray             `json:"source_refs"`
	ChunkRefs     StringArray             `json:"chunk_refs"`
	Conflicts     []CompileConflict       `json:"conflicts,omitempty"`
	Chunks        []*CompileEvidenceChunk `json:"chunks"`
	MissingChunks StringArray             `json:"missing_chunks,omitempty"`
}

// CompileSkillInstallation 是编译 Skill 在单个沙箱的安装状态。
type CompileSkillInstallation struct {
	SkillID           string    `json:"skill_id"`
	SandboxConfigID   string    `json:"sandbox_config_id"`
	SandboxConfigName string    `json:"sandbox_config_name,omitempty"`
	SandboxType       string    `json:"sandbox_type,omitempty"`
	Status            string    `json:"status"`
	Enabled           bool      `json:"enabled"`
	Error             string    `json:"error,omitempty"`
	Version           string    `json:"version,omitempty"`
	ServedVersion     string    `json:"served_version,omitempty"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// CompileSkillStatusResponse 是编译 Skill 的安装状态响应。
type CompileSkillStatusResponse struct {
	SkillID       string                      `json:"skill_id"`
	CatalogID     string                      `json:"catalog_id"`
	Installations []*CompileSkillInstallation `json:"installations"`
}
