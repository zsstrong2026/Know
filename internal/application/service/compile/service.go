package compile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/access"
	"github.com/Tencent/WeKnora/internal/application/repository"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
)

const (
	compilePlanTaskTimeout  = 30 * time.Minute
	compileBuildTaskTimeout = 60 * time.Minute
	compileMaxSourceDocs    = 500
)

// Service 实现知识编译 P0 的业务逻辑。
type Service struct {
	repo             interfaces.CompileRepository
	kbService        interfaces.KnowledgeBaseService
	knowledgeService interfaces.KnowledgeService
	chunkRepo        interfaces.ChunkRepository
	modelService     interfaces.ModelService
	taskEnqueuer     interfaces.TaskEnqueuer
	audit            interfaces.AuditLogService
	skillRegistrar   SkillRegistrar
	skillInstaller   SkillInstaller
	orgDirectory     OrgDirectory
	graphSyncer      interfaces.CompileGraphSyncRepository
	wikiRepo         WikiSourceProvider
	skillStatus      SkillStatusProvider
	metricsRepo      interfaces.CompileMetricsRepository
}

// WikiSourceProvider 是 Wiki 编译输入依赖的窄接口，由容器注入 Wiki 页面服务。
type WikiSourceProvider interface {
	GetPageBySlug(ctx context.Context, kbID, slug string) (*types.WikiPage, error)
	ListAllPages(ctx context.Context, kbID string) ([]*types.WikiPage, error)
}

// NewService 创建知识编译服务。
func NewService(
	repo interfaces.CompileRepository,
	kbService interfaces.KnowledgeBaseService,
	knowledgeService interfaces.KnowledgeService,
	chunkRepo interfaces.ChunkRepository,
	modelService interfaces.ModelService,
	taskEnqueuer interfaces.TaskEnqueuer,
	audit interfaces.AuditLogService,
) interfaces.CompileService {
	return &Service{
		repo:             repo,
		kbService:        kbService,
		knowledgeService: knowledgeService,
		chunkRepo:        chunkRepo,
		modelService:     modelService,
		taskEnqueuer:     taskEnqueuer,
		audit:            audit,
	}
}

// SetSkillRegistrar 在容器装配阶段注入技能目录注册器，避免编译服务与技能服务构造期循环依赖。
func (s *Service) SetSkillRegistrar(registrar SkillRegistrar) {
	s.skillRegistrar = registrar
}

// SetSkillInstaller 在容器装配阶段注入 Skill 自动安装器（复用现有技能安装链路）。
func (s *Service) SetSkillInstaller(installer SkillInstaller) {
	s.skillInstaller = installer
}

// SetOrgDirectory 在容器装配阶段注入组织目录（用于编译空间组织共享）。
func (s *Service) SetOrgDirectory(directory OrgDirectory) {
	s.orgDirectory = directory
}

// SetGraphSyncer 在容器装配阶段注入编译图谱 Neo4j 同步适配器。
func (s *Service) SetGraphSyncer(syncer interfaces.CompileGraphSyncRepository) {
	s.graphSyncer = syncer
}

// SetWikiSourceRepository 在容器装配阶段注入 Wiki 页面来源（用于 Wiki 编译输入）。
func (s *Service) SetWikiSourceRepository(provider WikiSourceProvider) {
	s.wikiRepo = provider
}

// SetSkillStatusProvider 在容器装配阶段注入 Skill 安装状态查询器。
func (s *Service) SetSkillStatusProvider(provider SkillStatusProvider) {
	s.skillStatus = provider
}

// ---- 通用辅助 ----

func compileCaller(ctx context.Context) types.Caller {
	return types.CallerFromContext(ctx).Normalize()
}

func compileTenantID(ctx context.Context) uint64 {
	tenantID, _ := types.TenantIDFromContext(ctx)
	return tenantID
}

func compileBadRequest(msg string) error { return apperrors.NewBadRequestError(msg) }

// validateAutoApproveThreshold 校验自动通过阈值必须落在 (0, 1] 区间。
func validateAutoApproveThreshold(threshold float64) error {
	if threshold <= 0 || threshold > 1 {
		return compileBadRequest("auto_approve_threshold must be within (0, 1]")
	}
	return nil
}
func compileNotFound(msg string) error  { return apperrors.NewNotFoundError(msg) }
func compileForbidden(msg string) error { return apperrors.NewForbiddenError(msg) }
func compileConflict(msg string) error  { return apperrors.NewConflictError(msg) }

func (s *Service) logAudit(ctx context.Context, action types.AuditAction, scopeID, targetID string, details map[string]interface{}) {
	if s.audit == nil {
		return
	}
	caller := compileCaller(ctx)
	var raw types.JSON
	if details != nil {
		if b, err := json.Marshal(details); err == nil {
			raw = types.JSON(b)
		}
	}
	_ = s.audit.Log(ctx, &types.AuditLog{
		TenantID:    compileTenantID(ctx),
		ActorUserID: caller.UserID,
		ActorRole:   string(caller.Role),
		Action:      action,
		ScopeType:   "compile",
		ScopeID:     scopeID,
		TargetType:  "compile",
		TargetID:    targetID,
		Outcome:     types.AuditOutcomeSuccess,
		Details:     raw,
	})
}

func (s *Service) requireSpace(ctx context.Context, spaceID string) (*types.CompileSpace, error) {
	tenantID := compileTenantID(ctx)
	if tenantID == 0 {
		return nil, compileForbidden("missing tenant context")
	}
	space, err := s.repo.GetSpace(ctx, tenantID, spaceID)
	if err != nil {
		if errors.Is(err, repository.ErrCompileNotFound) {
			return nil, compileNotFound("compile space not found")
		}
		return nil, err
	}
	caller := compileCaller(ctx)
	if space.Visibility == types.CompileSpaceVisibilityPrivate && space.CreatedBy != caller.UserID {
		return nil, compileNotFound("compile space not found")
	}
	return space, nil
}

func (s *Service) requireAsset(ctx context.Context, assetID string) (*types.CompileAsset, error) {
	tenantID := compileTenantID(ctx)
	asset, err := s.repo.GetAsset(ctx, tenantID, assetID)
	if err != nil {
		if errors.Is(err, repository.ErrCompileNotFound) {
			return nil, compileNotFound("compile asset not found")
		}
		return nil, err
	}
	if _, err := s.requireSpace(ctx, asset.SpaceID); err != nil {
		return nil, err
	}
	if err := s.checkAssetSourceAccess(ctx, asset, asset.TenantID, false); err != nil {
		return nil, err
	}
	return asset, nil
}

// checkAssetSourceAccess 校验调用者对资产全部源知识库的读权限。
// ownerTenantID 是资产所属工作区（共享访问时为用户所在空间来源租户）；
// shared 为 true 时额外要求资产已发布，避免共享空间泄露草稿。
func (s *Service) checkAssetSourceAccess(
	ctx context.Context, asset *types.CompileAsset, ownerTenantID uint64, shared bool,
) error {
	if ownerTenantID == 0 {
		ownerTenantID = compileTenantID(ctx)
	}
	if shared && asset.Status != types.CompileAssetStatusPublished {
		return compileNotFound("compile asset not found")
	}
	kbIDs := compileAssetKBIDs(asset.SourceRefs)
	for _, kbID := range kbIDs {
		kb, err := s.kbService.GetKnowledgeBaseByID(ctx, kbID)
		if err != nil || kb == nil {
			return compileNotFound("compile asset not found")
		}
		if kb.TenantID != ownerTenantID {
			return compileNotFound("compile asset not found")
		}
		if !access.CanSeeKB(ctx, kb) {
			return compileNotFound("compile asset not found")
		}
		if err := types.AuthorizeTenantAPIKeyKnowledgeBases(ctx, kb.ID); err != nil {
			return compileNotFound("compile asset not found")
		}
	}
	return nil
}

func compileAssetKBIDs(refs types.StringArray) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, ref := range refs {
		if strings.HasPrefix(ref, "kb:") {
			id := strings.TrimPrefix(ref, "kb:")
			if id != "" {
				if _, ok := seen[id]; !ok {
					seen[id] = struct{}{}
					out = append(out, id)
				}
			}
		}
	}
	return out
}

func compileAssetDocRefs(refs types.StringArray) []string {
	var out []string
	for _, ref := range refs {
		if strings.HasPrefix(ref, "doc:") {
			out = append(out, strings.TrimPrefix(ref, "doc:"))
		} else if strings.HasPrefix(ref, "wiki:") {
			// Wiki 派生来源保留完整 wiki 引用前缀，供来源状态按页面版本校验。
			out = append(out, ref)
		}
	}
	return out
}

func compileDocIDFromRef(ref string) string {
	ref = strings.TrimPrefix(ref, "doc:")
	if i := strings.IndexByte(ref, '|'); i >= 0 {
		return ref[:i]
	}
	return ref
}

func compileDocTitleFromRef(ref string) string {
	ref = strings.TrimPrefix(ref, "doc:")
	if i := strings.IndexByte(ref, '|'); i >= 0 {
		return ref[i+1:]
	}
	return ""
}

func compileSourceDocRef(knowledge *types.Knowledge) string {
	title := knowledge.Title
	if title == "" {
		title = knowledge.FileName
	}
	return "doc:" + knowledge.ID + "|" + title
}

type compileSourceDoc struct {
	Knowledge *types.Knowledge
	KB        *types.KnowledgeBase
	// WikiPage 非空表示来源为 Wiki 派生文档，证据引用指向页面 slug 与版本。
	WikiPage   *types.WikiPage
	WikiChunks []*types.Chunk
}

// resolveSourceDocs 把空间的引用知识解析为具体文档（仅文档型知识库）。
func (s *Service) resolveSourceDocs(ctx context.Context, spaceID string) ([]*compileSourceDoc, error) {
	tenantID := compileTenantID(ctx)
	sources, err := s.repo.ListSources(ctx, tenantID, spaceID)
	if err != nil {
		return nil, err
	}
	return s.resolveDocsForSources(ctx, sources)
}

// resolveDocsForSources 把给定来源列表解析为去重后的文档集合（仅文档型知识库）。
func (s *Service) resolveDocsForSources(ctx context.Context, sources []*types.CompileSource) ([]*compileSourceDoc, error) {
	tenantID := compileTenantID(ctx)
	seen := map[string]struct{}{}
	var docs []*compileSourceDoc
	for _, source := range sources {
		if source == nil {
			continue
		}
		kb, err := s.kbService.GetKnowledgeBaseByID(ctx, source.KBID)
		if err != nil || kb == nil {
			continue
		}
		if kb.TenantID != tenantID || kb.Type != types.KnowledgeBaseTypeDocument {
			continue
		}
		if !access.CanSeeKB(ctx, kb) {
			continue
		}
		if source.ScopeType == types.CompileScopeTypeWiki {
			wikiDocs, wikiErr := s.resolveWikiSourceDocs(ctx, kb, source, seen)
			if wikiErr != nil {
				return nil, wikiErr
			}
			for _, doc := range wikiDocs {
				docs = append(docs, doc)
				if len(docs) >= compileMaxSourceDocs {
					return docs, nil
				}
			}
			continue
		}
		all, err := s.knowledgeService.ListKnowledgeByKnowledgeBaseID(ctx, kb.ID)
		if err != nil {
			return nil, err
		}
		scopeSet := map[string]struct{}{}
		for _, id := range source.ScopeIDs {
			scopeSet[id] = struct{}{}
		}
		for _, knowledge := range all {
			if knowledge == nil || knowledge.ID == "" {
				continue
			}
			if !compileDocInScope(knowledge, source, scopeSet) {
				continue
			}
			if _, ok := seen[knowledge.ID]; ok {
				continue
			}
			seen[knowledge.ID] = struct{}{}
			docs = append(docs, &compileSourceDoc{Knowledge: knowledge, KB: kb})
			if len(docs) >= compileMaxSourceDocs {
				return docs, nil
			}
		}
	}
	return docs, nil
}

func compileDocInScope(knowledge *types.Knowledge, source *types.CompileSource, scopeSet map[string]struct{}) bool {
	switch source.ScopeType {
	case types.CompileScopeTypeKB:
		return true
	case types.CompileScopeTypeKnowledge:
		_, ok := scopeSet[knowledge.ID]
		return ok
	case types.CompileScopeTypeFolder:
		folder := strings.Trim(knowledge.FolderPath, "/")
		for scope := range scopeSet {
			s := strings.Trim(scope, "/")
			if s == "" {
				if folder == "" {
					return true
				}
				continue
			}
			if folder == s || strings.HasPrefix(folder, s+"/") {
				return true
			}
		}
		return false
	default:
		return false
	}
}

func (s *Service) loadDocChunks(ctx context.Context, knowledgeID string) ([]*types.Chunk, error) {
	tenantID := compileTenantID(ctx)
	chunks, err := s.chunkRepo.ListChunksByKnowledgeID(ctx, tenantID, knowledgeID)
	if err != nil {
		return nil, err
	}
	out := make([]*types.Chunk, 0, len(chunks))
	for _, c := range chunks {
		if c == nil || strings.TrimSpace(c.Content) == "" {
			continue
		}
		if c.ChunkType == types.ChunkTypeParentText {
			continue
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *Service) assetSourceRefs(ctx context.Context, spaceID string) (types.StringArray, []string, error) {
	docs, err := s.resolveSourceDocs(ctx, spaceID)
	if err != nil {
		return nil, nil, err
	}
	refs := types.StringArray{}
	seenKB := map[string]struct{}{}
	var docIDs []string
	for _, doc := range docs {
		if _, ok := seenKB[doc.KB.ID]; !ok {
			seenKB[doc.KB.ID] = struct{}{}
			refs = append(refs, "kb:"+doc.KB.ID)
		}
		refs = append(refs, compileSourceDocRefFor(doc))
		docIDs = append(docIDs, doc.Knowledge.ID)
	}
	return refs, docIDs, nil
}

// ---- 空间 ----

func (s *Service) ListSpaces(ctx context.Context) ([]*types.CompileSpace, error) {
	caller := compileCaller(ctx)
	tenantID := compileTenantID(ctx)
	if tenantID == 0 {
		return nil, compileForbidden("missing tenant context")
	}
	own, err := s.repo.ListSpaces(ctx, tenantID, caller.UserID)
	if err != nil {
		return nil, err
	}
	result := make([]*types.CompileSpace, 0, len(own))
	seen := map[string]struct{}{}
	for _, space := range own {
		if space == nil {
			continue
		}
		seen[space.ID] = struct{}{}
		result = append(result, space)
	}
	// 追加通过组织共享可读的空间（只读，带来源工作区与组织信息）。
	rows, err := s.repo.ListSharedSpaceAccess(ctx, tenantID, "")
	if err != nil {
		return nil, err
	}
	picked := map[string]*types.CompileSpaceShareAccess{}
	for _, row := range rows {
		if row == nil {
			continue
		}
		if _, ok := seen[row.SpaceID]; ok {
			continue
		}
		if _, ok := picked[row.SpaceID]; ok {
			continue
		}
		if access := pickSharedSpaceAccess([]*types.CompileSpaceShareAccess{row}); access != nil {
			picked[row.SpaceID] = access
		}
	}
	for _, access := range picked {
		space, spaceErr := s.repo.GetSpace(ctx, access.TenantID, access.SpaceID)
		if spaceErr != nil || space == nil {
			continue
		}
		applySharedSpaceMeta(space, access)
		result = append(result, space)
	}
	sort.SliceStable(result, func(i, j int) bool {
		return result[i].UpdatedAt.After(result[j].UpdatedAt)
	})
	// 填充引用知识数 / 资产数，供空间列表展示（统计失败不影响列表返回）。
	for _, space := range result {
		if sources, listErr := s.repo.ListSources(ctx, space.TenantID, space.ID); listErr == nil {
			space.SourceCount = len(sources)
		}
		if assets, listErr := s.repo.ListAssets(ctx, space.TenantID, space.ID); listErr == nil {
			space.AssetCount = len(assets)
		}
	}
	return result, nil
}

func (s *Service) CreateSpace(ctx context.Context, req *types.CreateCompileSpaceRequest) (*types.CompileSpace, error) {
	if req == nil || strings.TrimSpace(req.Name) == "" {
		return nil, compileBadRequest("space name is required")
	}
	visibility := strings.TrimSpace(req.Visibility)
	if visibility == "" {
		visibility = types.CompileSpaceVisibilityWorkspace
	}
	if visibility != types.CompileSpaceVisibilityWorkspace && visibility != types.CompileSpaceVisibilityPrivate {
		return nil, compileBadRequest("invalid visibility")
	}
	caller := compileCaller(ctx)
	threshold := req.AutoApproveThreshold
	if threshold == 0 {
		threshold = types.CompileDefaultAutoApproveThreshold
	}
	if err := validateAutoApproveThreshold(threshold); err != nil {
		return nil, err
	}
	now := time.Now()
	space := &types.CompileSpace{
		ID:                   uuid.NewString(),
		TenantID:             compileTenantID(ctx),
		Name:                 strings.TrimSpace(req.Name),
		Description:          req.Description,
		Visibility:           visibility,
		DefaultModelID:       strings.TrimSpace(req.DefaultModelID),
		AutoApproveEnabled:   req.AutoApproveEnabled,
		AutoApproveThreshold: threshold,
		CreatedBy:            caller.UserID,
		CreatedAt:            now,
		UpdatedAt:            now,
	}
	if err := s.repo.CreateSpace(ctx, space); err != nil {
		return nil, err
	}
	s.logAudit(ctx, types.AuditActionCompileSpaceCreated, space.ID, space.ID, map[string]interface{}{"name": space.Name})
	return space, nil
}

func (s *Service) GetSpace(ctx context.Context, id string) (*types.CompileSpace, error) {
	space, _, err := s.resolveSpaceRead(ctx, id)
	return space, err
}

func (s *Service) UpdateSpace(ctx context.Context, id string, req *types.UpdateCompileSpaceRequest) (*types.CompileSpace, error) {
	space, err := s.requireSpace(ctx, id)
	if err != nil {
		return nil, err
	}
	caller := compileCaller(ctx)
	if caller.Role != types.TenantRoleOwner && space.CreatedBy != caller.UserID {
		return nil, compileForbidden("only the owner or creator can update the compile space")
	}
	autoApproveChanged := false
	if req != nil {
		if req.Name != nil {
			name := strings.TrimSpace(*req.Name)
			if name == "" {
				return nil, compileBadRequest("space name is required")
			}
			space.Name = name
		}
		if req.Description != nil {
			space.Description = *req.Description
		}
		if req.Visibility != nil {
			v := strings.TrimSpace(*req.Visibility)
			if v != types.CompileSpaceVisibilityWorkspace && v != types.CompileSpaceVisibilityPrivate {
				return nil, compileBadRequest("invalid visibility")
			}
			space.Visibility = v
		}
		if req.DefaultModelID != nil {
			space.DefaultModelID = strings.TrimSpace(*req.DefaultModelID)
		}
		if req.AutoApproveEnabled != nil {
			if space.AutoApproveEnabled != *req.AutoApproveEnabled {
				autoApproveChanged = true
			}
			space.AutoApproveEnabled = *req.AutoApproveEnabled
		}
		if req.AutoApproveThreshold != nil {
			// 自动通过开启期间锁定阈值，需先关闭开关再调整，避免运行中口径漂移。
			if space.AutoApproveEnabled {
				return nil, compileBadRequest("disable auto approve before changing threshold")
			}
			if err := validateAutoApproveThreshold(*req.AutoApproveThreshold); err != nil {
				return nil, err
			}
			if space.AutoApproveThreshold != *req.AutoApproveThreshold {
				autoApproveChanged = true
			}
			space.AutoApproveThreshold = *req.AutoApproveThreshold
		}
	}
	space.UpdatedAt = time.Now()
	if err := s.repo.UpdateSpace(ctx, space); err != nil {
		return nil, err
	}
	s.logAudit(ctx, types.AuditActionCompileSpaceUpdated, space.ID, space.ID, nil)
	// 自动通过开关开启或阈值变化时，回扫空间内已存在的待审实例，让配置变更立即生效。
	if autoApproveChanged && space.AutoApproveEnabled {
		approved, err := s.autoApprovePendingInstances(ctx, space)
		if err != nil {
			return nil, err
		}
		space.AutoApprovedCount = approved
	}
	return space, nil
}

func (s *Service) DeleteSpace(ctx context.Context, id string) error {
	space, err := s.requireSpace(ctx, id)
	if err != nil {
		return err
	}
	caller := compileCaller(ctx)
	if caller.Role != types.TenantRoleOwner && space.CreatedBy != caller.UserID {
		return compileForbidden("only the owner or creator can delete the compile space")
	}
	// 先记录空间 Skill，级联删除后尽力清理技能目录中的对应定义。
	skills, _ := s.repo.ListSkillsBySpace(ctx, compileTenantID(ctx), space.ID)
	if err := s.repo.DeleteSpaceCascade(ctx, compileTenantID(ctx), space.ID); err != nil {
		return err
	}
	if s.skillRegistrar != nil {
		for _, skill := range skills {
			if skill != nil && skill.CatalogID != "" {
				_ = s.skillRegistrar.DeleteCatalog(ctx, compileTenantID(ctx), skill.CatalogID)
			}
		}
	}
	s.logAudit(ctx, types.AuditActionCompileSpaceDeleted, space.ID, space.ID, nil)
	return nil
}

// ---- 引用知识 ----

func (s *Service) ListSources(ctx context.Context, spaceID string) ([]*types.CompileSource, error) {
	space, _, err := s.resolveSpaceRead(ctx, spaceID)
	if err != nil {
		return nil, err
	}
	return s.repo.ListSources(ctx, space.TenantID, space.ID)
}

func (s *Service) AddSource(ctx context.Context, spaceID string, req *types.AddCompileSourceRequest) (*types.CompileSource, error) {
	space, err := s.requireSpace(ctx, spaceID)
	if err != nil {
		return nil, err
	}
	if req == nil || strings.TrimSpace(req.KBID) == "" {
		return nil, compileBadRequest("kb_id is required")
	}
	mode := strings.TrimSpace(req.Mode)
	if mode == "" {
		mode = types.CompileSourceModeOnce
	}
	if mode != types.CompileSourceModeOnce && mode != types.CompileSourceModeContinuous {
		return nil, compileBadRequest("invalid source mode")
	}
	scopeType := strings.TrimSpace(req.ScopeType)
	if scopeType != types.CompileScopeTypeKB && scopeType != types.CompileScopeTypeFolder &&
		scopeType != types.CompileScopeTypeKnowledge && scopeType != types.CompileScopeTypeWiki {
		return nil, compileBadRequest("invalid scope_type")
	}
	kb, err := s.kbService.GetKnowledgeBaseByID(ctx, req.KBID)
	if err != nil || kb == nil {
		return nil, compileNotFound("knowledge base not found")
	}
	if kb.TenantID != compileTenantID(ctx) {
		return nil, compileNotFound("knowledge base not found")
	}
	if kb.Type != types.KnowledgeBaseTypeDocument {
		return nil, compileBadRequest("only document knowledge bases can be compiled")
	}
	if !access.CanSeeKB(ctx, kb) {
		return nil, compileNotFound("knowledge base not found")
	}
	if err := types.AuthorizeTenantAPIKeyKnowledgeBases(ctx, kb.ID); err != nil {
		return nil, compileNotFound("knowledge base not found")
	}
	if kb.IsPrivate() && space.Visibility != types.CompileSpaceVisibilityPrivate {
		return nil, compileBadRequest("private knowledge base can only be referenced by a private compile space")
	}

	scopeIDs := cleanCompileScopeIDs(req.ScopeIDs)
	if scopeType != types.CompileScopeTypeKB && len(scopeIDs) == 0 {
		return nil, compileBadRequest("scope_ids is required for folder, knowledge, or wiki scope")
	}
	if scopeType == types.CompileScopeTypeKnowledge {
		docs, err := s.knowledgeService.ListKnowledgeByKnowledgeBaseID(ctx, kb.ID)
		if err != nil {
			return nil, err
		}
		existing := map[string]struct{}{}
		for _, doc := range docs {
			if doc != nil {
				existing[doc.ID] = struct{}{}
			}
		}
		for _, id := range scopeIDs {
			if _, ok := existing[id]; !ok {
				return nil, compileBadRequest("knowledge document does not belong to the knowledge base")
			}
		}
	}
	if scopeType == types.CompileScopeTypeFolder {
		docs, err := s.knowledgeService.ListKnowledgeByKnowledgeBaseID(ctx, kb.ID)
		if err != nil {
			return nil, err
		}
		matched := false
		for _, doc := range docs {
			if doc == nil {
				continue
			}
			folder := strings.Trim(doc.FolderPath, "/")
			for _, scope := range scopeIDs {
				s := strings.Trim(scope, "/")
				if s == "" && folder == "" || s != "" && (folder == s || strings.HasPrefix(folder, s+"/")) {
					matched = true
					break
				}
			}
			if matched {
				break
			}
		}
		if !matched {
			return nil, compileBadRequest("folder scope has no documents")
		}
	}
	if scopeType == types.CompileScopeTypeWiki {
		if s.wikiRepo == nil {
			return nil, compileBadRequest("wiki source is not configured")
		}
		if !kb.IsWikiEnabled() {
			return nil, compileBadRequest("wiki is not enabled for this knowledge base")
		}
		pages, err := s.wikiRepo.ListAllPages(ctx, kb.ID)
		if err != nil {
			return nil, err
		}
		for _, scopeID := range scopeIDs {
			matched := false
			for _, page := range pages {
				if page != nil && page.Status != types.WikiPageStatusArchived && wikiPageMatchesScope(page, scopeID) {
					matched = true
					break
				}
			}
			if !matched {
				return nil, compileBadRequest("wiki scope has no pages")
			}
		}
	}

	now := time.Now()
	source := &types.CompileSource{
		ID:        uuid.NewString(),
		TenantID:  compileTenantID(ctx),
		SpaceID:   spaceID,
		Mode:      mode,
		KBID:      kb.ID,
		ScopeType: scopeType,
		ScopeIDs:  scopeIDs,
		Watermark: types.JSON(`{}`),
		Status:    "active",
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.repo.CreateSource(ctx, source); err != nil {
		return nil, err
	}
	s.logAudit(ctx, types.AuditActionCompileSourceAdded, spaceID, source.ID, map[string]interface{}{"kb_id": kb.ID})
	return source, nil
}

func cleanCompileScopeIDs(ids []string) types.StringArray {
	seen := map[string]struct{}{}
	out := types.StringArray{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func (s *Service) RemoveSource(ctx context.Context, sourceID string) error {
	tenantID := compileTenantID(ctx)
	source, err := s.repo.GetSource(ctx, tenantID, sourceID)
	if err != nil {
		if errors.Is(err, repository.ErrCompileNotFound) {
			return compileNotFound("compile source not found")
		}
		return err
	}
	if _, err := s.requireSpace(ctx, source.SpaceID); err != nil {
		return err
	}
	if err := s.repo.DeleteSource(ctx, tenantID, sourceID); err != nil {
		return err
	}
	s.logAudit(ctx, types.AuditActionCompileSourceRemoved, source.SpaceID, sourceID, nil)
	return nil
}

// ---- 任务 ----

func (s *Service) CreateRun(ctx context.Context, spaceID string, req *types.CreateCompileRunRequest) (*types.CompileRun, error) {
	space, err := s.requireSpace(ctx, spaceID)
	if err != nil {
		return nil, err
	}
	if req == nil {
		return nil, compileBadRequest("request is required")
	}
	runType := strings.TrimSpace(req.Type)
	if runType != types.CompileRunTypePlan && runType != types.CompileRunTypeBuild {
		return nil, compileBadRequest("invalid run type")
	}
	template := strings.TrimSpace(req.Template)
	if template == "" {
		template = types.CompileTemplateOntology
	}
	targetAssetID := strings.TrimSpace(req.TargetAssetID)
	switch template {
	case types.CompileTemplateOntology:
		if runType == types.CompileRunTypePlan && strings.TrimSpace(req.Prompt) == "" {
			return nil, compileBadRequest("prompt is required for plan")
		}
		if runType == types.CompileRunTypeBuild && targetAssetID == "" {
			return nil, compileBadRequest("target_asset_id is required for build")
		}
	case types.CompileTemplateGraph:
		// 知识图谱模板直接构建图谱资产，不需要 Plan 生成 Schema。
		if runType != types.CompileRunTypeBuild {
			return nil, compileBadRequest("graph template only supports build runs")
		}
		asset, err := s.ensureGraphAsset(ctx, space, req)
		if err != nil {
			return nil, err
		}
		targetAssetID = asset.ID
	default:
		return nil, compileBadRequest("unsupported template")
	}
	caller := compileCaller(ctx)
	now := time.Now()
	// 校验 @ 引用的来源与调用的 Skill，并把 Skill 指令固化为任务快照。
	sourceIDs := cleanCompileScopeIDs(req.SourceIDs)
	if len(sourceIDs) > 0 {
		if _, err := s.resolveCompileSourcesForIDs(ctx, spaceID, sourceIDs); err != nil {
			return nil, err
		}
	}
	skillIDs := cleanCompileScopeIDs(req.SkillIDs)
	skillSnapshots, err := s.resolveSkillSnapshots(ctx, skillIDs)
	if err != nil {
		return nil, err
	}
	run := &types.CompileRun{
		ID:          uuid.NewString(),
		TenantID:    compileTenantID(ctx),
		SpaceID:     spaceID,
		Type:        runType,
		Template:    template,
		Prompt:      req.Prompt,
		InputSchema: req.InputSchema,
		SourceSnapshot: mustJSON(types.CompileRunScope{
			SourceIDs: sourceIDs,
			SkillIDs:  skillIDs,
			Skills:    skillSnapshots,
		}),
		TargetAssetID: targetAssetID,
		ModelID:       strings.TrimSpace(req.ModelID),
		Status:        types.CompileRunStatusQueued,
		Progress:      mustJSON(types.CompileProgress{Stage: "queued"}),
		CreatedBy:     caller.UserID,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := s.repo.CreateRun(ctx, run); err != nil {
		return nil, err
	}

	if err := s.enqueueRun(ctx, run); err != nil {
		return nil, err
	}
	return run, nil
}

// enqueueRun 把新建的 Plan / Build 任务投递到编译队列；投递失败时把任务标记为 failed。
func (s *Service) enqueueRun(ctx context.Context, run *types.CompileRun) error {
	if run == nil {
		return compileBadRequest("run is required")
	}
	taskType := types.TypeCompilePlan
	timeout := compilePlanTaskTimeout
	if run.Type == types.CompileRunTypeBuild {
		taskType = types.TypeCompileBuild
		timeout = compileBuildTaskTimeout
	}
	payload, err := json.Marshal(types.CompileTaskPayload{
		TenantID:  run.TenantID,
		RunID:     run.ID,
		SpaceID:   run.SpaceID,
		Initiator: types.TaskInitiatorFromContext(ctx),
	})
	if err != nil {
		return err
	}
	task := asynq.NewTask(taskType, payload,
		asynq.Queue(types.QueueCompile), asynq.MaxRetry(1), asynq.Timeout(timeout))
	if _, err := s.taskEnqueuer.Enqueue(task); err != nil {
		now := time.Now()
		run.Status = types.CompileRunStatusFailed
		run.Error = "enqueue task failed: " + err.Error()
		run.FinishedAt = &now
		run.UpdatedAt = now
		_ = s.repo.UpdateRun(ctx, run)
		return fmt.Errorf("enqueue compile task: %w", err)
	}
	return nil
}

func (s *Service) GetRun(ctx context.Context, runID string) (*types.CompileRun, error) {
	run, err := s.repo.GetRun(ctx, compileTenantID(ctx), runID)
	if err != nil {
		if errors.Is(err, repository.ErrCompileNotFound) {
			return nil, compileNotFound("compile run not found")
		}
		return nil, err
	}
	if _, err := s.requireSpace(ctx, run.SpaceID); err != nil {
		return nil, err
	}
	return run, nil
}

func (s *Service) CancelRun(ctx context.Context, runID string) error {
	run, err := s.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	if run.Status != types.CompileRunStatusQueued && run.Status != types.CompileRunStatusRunning {
		return nil
	}
	now := time.Now()
	run.Status = types.CompileRunStatusCancelled
	run.FinishedAt = &now
	run.UpdatedAt = now
	return s.repo.UpdateRun(ctx, run)
}

func (s *Service) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var payload types.CompileTaskPayload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil {
		logger.Errorf(ctx, "compile: unmarshal task payload: %v", err)
		return err
	}
	ctx = payload.Initiator.Apply(ctx)
	ctx = context.WithValue(ctx, types.TenantIDContextKey, payload.TenantID)
	run, err := s.repo.GetRun(ctx, payload.TenantID, payload.RunID)
	if err != nil {
		logger.Warnf(ctx, "compile: run %s not found: %v", payload.RunID, err)
		return nil
	}
	if run.Status == types.CompileRunStatusCancelled {
		return nil
	}
	now := time.Now()
	run.Status = types.CompileRunStatusRunning
	run.StartedAt = &now
	run.UpdatedAt = now
	run.Progress = mustJSON(types.CompileProgress{Stage: "running"})
	if err := s.repo.UpdateRun(ctx, run); err != nil {
		return err
	}
	switch task.Type() {
	case types.TypeCompilePlan:
		err = s.runPlan(ctx, run)
	case types.TypeCompileBuild:
		err = s.runBuild(ctx, run)
	default:
		err = fmt.Errorf("unsupported compile task type: %s", task.Type())
	}
	finished := time.Now()
	run.UpdatedAt = finished
	run.FinishedAt = &finished
	if err != nil {
		run.Status = types.CompileRunStatusFailed
		run.Error = err.Error()
		if saveErr := s.repo.UpdateRun(ctx, run); saveErr != nil {
			logger.Errorf(ctx, "compile: save failed run %s: %v", run.ID, saveErr)
		}
		return err
	}
	run.Status = types.CompileRunStatusSucceeded
	run.Error = ""
	return s.repo.UpdateRun(ctx, run)
}

func (s *Service) updateRunProgress(ctx context.Context, run *types.CompileRun, progress types.CompileProgress) {
	run.Progress = mustJSON(progress)
	run.UpdatedAt = time.Now()
	_ = s.repo.UpdateRun(ctx, run)
}

func (s *Service) runCancelled(ctx context.Context, run *types.CompileRun) bool {
	latest, err := s.repo.GetRun(ctx, run.TenantID, run.ID)
	if err != nil {
		return false
	}
	return latest.Status == types.CompileRunStatusCancelled
}

func mustJSON(v interface{}) types.JSON {
	b, err := json.Marshal(v)
	if err != nil {
		return types.JSON(`{}`)
	}
	return types.JSON(b)
}

func decodeSchema(raw types.JSON) (*types.CompileSchema, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("empty schema")
	}
	var schema types.CompileSchema
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil, err
	}
	return &schema, nil
}

func decodeStringMap(raw types.JSON) map[string]interface{} {
	out := map[string]interface{}{}
	if len(raw) == 0 {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	return out
}
