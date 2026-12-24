package compile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

func (s *Service) ListAssets(ctx context.Context, spaceID string) ([]*types.CompileAsset, error) {
	space, shared, err := s.resolveSpaceRead(ctx, spaceID)
	if err != nil {
		return nil, err
	}
	assets, err := s.repo.ListAssets(ctx, space.TenantID, space.ID)
	if err != nil {
		return nil, err
	}
	visible := make([]*types.CompileAsset, 0, len(assets))
	for _, asset := range assets {
		if shared && (asset == nil || asset.Status != types.CompileAssetStatusPublished) {
			continue
		}
		// 资产列表同样继承源知识库读权限，避免通过列表泄露私有知识库资产元数据。
		if err := s.checkAssetSourceAccess(ctx, asset, space.TenantID, shared); err != nil {
			continue
		}
		if !shared {
			_ = s.refreshSourceState(ctx, asset)
		}
		visible = append(visible, asset)
	}
	return visible, nil
}

func (s *Service) GetAsset(ctx context.Context, assetID string) (*types.CompileAssetDetailResponse, error) {
	asset, shared, err := s.requireAssetRead(ctx, assetID)
	if err != nil {
		return nil, err
	}
	if !shared {
		_ = s.refreshSourceState(ctx, asset)
	}
	revisions, err := s.repo.ListAssetRevisions(ctx, asset.TenantID, asset.ID)
	if err != nil {
		return nil, err
	}
	resp := &types.CompileAssetDetailResponse{Asset: asset, Revisions: revisions}
	schemaAssetID := asset.ID
	if asset.Kind == types.CompileAssetKindOntology {
		schemaAssetID = asset.SchemaAssetID
	} else if asset.Kind != types.CompileAssetKindOntologySchema {
		// 知识图谱资产没有独立 Schema。
		schemaAssetID = ""
	}
	if schemaAssetID != "" {
		if schemaAsset, err := s.repo.GetAsset(ctx, asset.TenantID, schemaAssetID); err == nil && schemaAsset != nil {
			if schema, err := decodeSchema(schemaAsset.Content); err == nil {
				resp.Schema = schema
			}
		}
	}
	return resp, nil
}

func (s *Service) UpdateAssetDraft(
	ctx context.Context, assetID string, req *types.UpdateCompileDraftRequest,
) (*types.CompileAsset, error) {
	asset, err := s.requireAsset(ctx, assetID)
	if err != nil {
		return nil, err
	}
	if asset.Status == types.CompileAssetStatusPublished {
		return nil, compileConflict("offline the asset before editing")
	}
	if asset.Kind != types.CompileAssetKindOntologySchema {
		return nil, compileBadRequest("only ontology schema draft can be edited")
	}
	schema, err := decodeSchema(req.Properties)
	if err != nil {
		return nil, compileBadRequest("invalid schema json")
	}
	clean := sanitizeCompileSchema(schema)
	if len(clean.Objects) == 0 {
		return nil, compileBadRequest("schema must contain at least one valid object")
	}
	asset.Content = mustJSON(clean)
	asset.Stats = mustJSON(map[string]interface{}{
		"objects":   len(clean.Objects),
		"relations": len(clean.Relations),
	})
	asset.UpdatedAt = time.Now()
	if err := s.repo.UpdateAsset(ctx, asset); err != nil {
		return nil, err
	}
	return asset, nil
}

func (s *Service) DeleteAsset(ctx context.Context, assetID string) error {
	asset, err := s.requireAsset(ctx, assetID)
	if err != nil {
		return err
	}
	if asset.Kind == types.CompileAssetKindOntologySchema {
		if _, err := s.repo.FindAssetBySchema(ctx, asset.TenantID, asset.SpaceID,
			types.CompileAssetKindOntology, asset.ID); err == nil {
			return compileConflict("delete the ontology instance asset first")
		}
	}
	s.cleanupAssetNeo4jGraph(ctx, asset.ID)
	tenantID := asset.TenantID
	if err := s.repo.DeleteEntitySnapshotsByAsset(ctx, tenantID, asset.ID); err != nil {
		return err
	}
	if err := s.repo.DeleteRelationSnapshotsByAsset(ctx, tenantID, asset.ID); err != nil {
		return err
	}
	if err := s.repo.DeleteEntitiesByAsset(ctx, tenantID, asset.ID); err != nil {
		return err
	}
	if err := s.repo.DeleteRelationsByAsset(ctx, tenantID, asset.ID); err != nil {
		return err
	}
	return s.repo.DeleteAsset(ctx, tenantID, asset.ID)
}

func (s *Service) PublishAsset(
	ctx context.Context, assetID string, req *types.PublishCompileAssetRequest,
) (*types.CompileAsset, error) {
	asset, err := s.requireAsset(ctx, assetID)
	if err != nil {
		return nil, err
	}
	if req == nil {
		req = &types.PublishCompileAssetRequest{}
	}
	switch asset.Kind {
	case types.CompileAssetKindOntologySchema:
		return s.publishSchemaAsset(ctx, asset, req)
	case types.CompileAssetKindOntology, types.CompileAssetKindKnowledgeGraph:
		return s.publishOntologyAsset(ctx, asset, req)
	default:
		return nil, compileBadRequest("unsupported asset kind")
	}
}

func (s *Service) publishSchemaAsset(
	ctx context.Context, asset *types.CompileAsset, req *types.PublishCompileAssetRequest,
) (*types.CompileAsset, error) {
	schema, err := decodeSchema(asset.Content)
	if err != nil {
		return nil, compileBadRequest("invalid ontology schema")
	}
	clean := sanitizeCompileSchema(schema)
	if len(clean.Objects) == 0 {
		return nil, compileBadRequest("schema must contain at least one valid object")
	}
	asset.Content = mustJSON(clean)
	now := time.Now()
	version := asset.CurrentVersion + 1
	revision := &types.CompileAssetRevision{
		ID:            uuid.NewString(),
		TenantID:      asset.TenantID,
		AssetID:       asset.ID,
		Version:       version,
		Content:       asset.Content,
		ChangeSummary: strings.TrimSpace(req.ChangeSummary),
		CreatedBy:     compileCaller(ctx).UserID,
		CreatedAt:     now,
	}
	asset.Status = types.CompileAssetStatusPublished
	asset.CurrentVersion = version
	asset.PublishedAt = &now
	asset.UpdatedAt = now
	asset.Stats = mustJSON(map[string]interface{}{
		"objects":   len(clean.Objects),
		"relations": len(clean.Relations),
	})
	if err := s.repo.PublishAssetSnapshot(ctx, asset, revision, nil, nil); err != nil {
		return nil, err
	}
	s.logAudit(ctx, types.AuditActionCompileSchemaPublished, asset.SpaceID, asset.ID,
		map[string]interface{}{"version": version})

	instanceAsset, err := s.ensureOntologyAsset(ctx, asset, req)
	if err != nil {
		return nil, err
	}
	if _, err := s.CreateRun(ctx, asset.SpaceID, &types.CreateCompileRunRequest{
		Type:          types.CompileRunTypeBuild,
		Template:      types.CompileTemplateOntology,
		TargetAssetID: instanceAsset.ID,
	}); err != nil {
		return nil, err
	}
	return asset, nil
}

func (s *Service) ensureOntologyAsset(
	ctx context.Context, schemaAsset *types.CompileAsset, req *types.PublishCompileAssetRequest,
) (*types.CompileAsset, error) {
	if strings.TrimSpace(req.TargetAssetID) != "" {
		target, err := s.repo.GetAsset(ctx, schemaAsset.TenantID, req.TargetAssetID)
		if err != nil || target == nil {
			return nil, compileNotFound("target ontology asset not found")
		}
		if target.Kind != types.CompileAssetKindOntology || target.SchemaAssetID != schemaAsset.ID {
			return nil, compileBadRequest("target asset does not belong to this schema")
		}
		return target, nil
	}
	existing, err := s.repo.FindAssetBySchema(ctx, schemaAsset.TenantID, schemaAsset.SpaceID,
		types.CompileAssetKindOntology, schemaAsset.ID)
	if err == nil && existing != nil {
		return existing, nil
	}
	if err != nil && !errors.Is(err, repository.ErrCompileNotFound) {
		return nil, err
	}
	name := strings.TrimSpace(req.InstanceAssetName)
	if name == "" {
		name = schemaAsset.Name + " · 实例"
	}
	now := time.Now()
	asset := &types.CompileAsset{
		ID:            uuid.NewString(),
		TenantID:      schemaAsset.TenantID,
		SpaceID:       schemaAsset.SpaceID,
		Kind:          types.CompileAssetKindOntology,
		SchemaAssetID: schemaAsset.ID,
		Name:          name,
		Description:   "由本体 Schema 构建的对象 / 关系实例",
		Status:        types.CompileAssetStatusDraft,
		Content:       types.JSON(`{}`),
		Stats:         types.JSON(`{}`),
		SourceRefs:    schemaAsset.SourceRefs,
		SourceState:   mustJSON(types.CompileSourceState{CheckedAt: &now}),
		CreatedBy:     compileCaller(ctx).UserID,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := s.repo.CreateAsset(ctx, asset); err != nil {
		return nil, err
	}
	return asset, nil
}

func (s *Service) publishOntologyAsset(
	ctx context.Context, asset *types.CompileAsset, req *types.PublishCompileAssetRequest,
) (*types.CompileAsset, error) {
	entities, err := s.listAllEntities(ctx, asset.TenantID, asset.ID, types.CompileInstanceFilter{
		Status: types.CompileReviewStatusApproved,
	})
	if err != nil {
		return nil, err
	}
	relations, err := s.listAllRelations(ctx, asset.TenantID, asset.ID, types.CompileInstanceFilter{
		Status: types.CompileReviewStatusApproved,
	})
	if err != nil {
		return nil, err
	}
	now := time.Now()
	version := asset.CurrentVersion + 1
	revisionID := uuid.NewString()
	entitySnapshots := make([]*types.CompileEntityRevision, 0, len(entities))
	for _, e := range entities {
		entitySnapshots = append(entitySnapshots, &types.CompileEntityRevision{
			ID:         uuid.NewString(),
			TenantID:   asset.TenantID,
			AssetID:    asset.ID,
			RevisionID: revisionID,
			StableKey:  e.StableKey,
			EntityType: e.EntityType,
			Name:       e.Name,
			Label:      e.Label,
			Properties: e.Properties,
			SourceRefs: e.SourceRefs,
			ChunkRefs:  e.ChunkRefs,
			Confidence: e.Confidence,
			CreatedAt:  now,
		})
	}
	entityKeyByID := map[string]string{}
	for _, e := range entities {
		entityKeyByID[e.ID] = e.StableKey
	}
	relationSnapshots := make([]*types.CompileRelationRevision, 0, len(relations))
	for _, rel := range relations {
		relationSnapshots = append(relationSnapshots, &types.CompileRelationRevision{
			ID:              uuid.NewString(),
			TenantID:        asset.TenantID,
			AssetID:         asset.ID,
			RevisionID:      revisionID,
			StableKey:       rel.StableKey,
			RelationType:    rel.RelationType,
			Name:            rel.Name,
			Label:           rel.Label,
			SourceEntityKey: entityKeyByID[rel.SourceEntityID],
			TargetEntityKey: entityKeyByID[rel.TargetEntityID],
			Properties:      rel.Properties,
			SourceRefs:      rel.SourceRefs,
			ChunkRefs:       rel.ChunkRefs,
			Confidence:      rel.Confidence,
			CreatedAt:       now,
		})
	}
	revision := &types.CompileAssetRevision{
		ID:       revisionID,
		TenantID: asset.TenantID,
		AssetID:  asset.ID,
		Version:  version,
		Content: mustJSON(map[string]interface{}{
			"revision_id": revisionID,
			"entities":    len(entitySnapshots),
			"relations":   len(relationSnapshots),
		}),
		ChangeSummary: strings.TrimSpace(req.ChangeSummary),
		CreatedBy:     compileCaller(ctx).UserID,
		CreatedAt:     now,
	}
	sourceRefs, _, err := s.assetSourceRefs(ctx, asset.SpaceID)
	if err == nil && len(sourceRefs) > 0 {
		asset.SourceRefs = sourceRefs
	}
	asset.Stats = mustJSON(map[string]interface{}{
		"entities":  len(entitySnapshots),
		"relations": len(relationSnapshots),
	})
	asset.SourceState = mustJSON(types.CompileSourceState{CheckedAt: &now})
	asset.Status = types.CompileAssetStatusPublished
	asset.CurrentVersion = version
	asset.PublishedAt = &now
	asset.UpdatedAt = now
	if err := s.repo.PublishAssetSnapshot(ctx, asset, revision, entitySnapshots, relationSnapshots); err != nil {
		return nil, err
	}
	s.logAudit(ctx, types.AuditActionCompileAssetPublished, asset.SpaceID, asset.ID,
		map[string]interface{}{"version": version, "entities": len(entitySnapshots), "relations": len(relationSnapshots)})
	return asset, nil
}

func (s *Service) OfflineAsset(ctx context.Context, assetID string) (*types.CompileAsset, error) {
	asset, err := s.requireAsset(ctx, assetID)
	if err != nil {
		return nil, err
	}
	if asset.Status == types.CompileAssetStatusOffline {
		return asset, nil
	}
	asset.Status = types.CompileAssetStatusOffline
	asset.UpdatedAt = time.Now()
	if err := s.repo.UpdateAsset(ctx, asset); err != nil {
		return nil, err
	}
	s.cleanupAssetNeo4jGraph(ctx, asset.ID)
	s.logAudit(ctx, types.AuditActionCompileAssetOffline, asset.SpaceID, asset.ID, nil)
	return asset, nil
}

func (s *Service) ListRevisions(ctx context.Context, assetID string) ([]*types.CompileAssetRevision, error) {
	asset, _, err := s.requireAssetRead(ctx, assetID)
	if err != nil {
		return nil, err
	}
	return s.repo.ListAssetRevisions(ctx, asset.TenantID, asset.ID)
}

func (s *Service) RevertAsset(
	ctx context.Context, assetID string, req *types.RevertCompileAssetRequest,
) (*types.CompileAsset, error) {
	asset, err := s.requireAsset(ctx, assetID)
	if err != nil {
		return nil, err
	}
	if req == nil || req.Version <= 0 {
		return nil, compileBadRequest("version is required")
	}
	revision, err := s.repo.GetAssetRevision(ctx, asset.TenantID, asset.ID, req.Version)
	if err != nil {
		if errors.Is(err, repository.ErrCompileNotFound) {
			return nil, compileNotFound("asset revision not found")
		}
		return nil, err
	}
	now := time.Now()
	if asset.Kind == types.CompileAssetKindOntologySchema {
		asset.Content = revision.Content
		asset.Status = types.CompileAssetStatusDraft
		asset.UpdatedAt = now
		if err := s.repo.UpdateAsset(ctx, asset); err != nil {
			return nil, err
		}
		return asset, nil
	}
	if isCompileInstanceKind(asset.Kind) {
		entitySnaps, err := s.repo.ListEntitySnapshots(ctx, asset.TenantID, asset.ID, revision.ID)
		if err != nil {
			return nil, err
		}
		relSnaps, err := s.repo.ListRelationSnapshots(ctx, asset.TenantID, asset.ID, revision.ID)
		if err != nil {
			return nil, err
		}
		if err := s.repo.DeleteEntitiesByAsset(ctx, asset.TenantID, asset.ID); err != nil {
			return nil, err
		}
		if err := s.repo.DeleteRelationsByAsset(ctx, asset.TenantID, asset.ID); err != nil {
			return nil, err
		}
		entityIDByKey := map[string]string{}
		entities := make([]*types.CompileEntity, 0, len(entitySnaps))
		for _, snap := range entitySnaps {
			id := uuid.NewString()
			entityIDByKey[snap.StableKey] = id
			entities = append(entities, &types.CompileEntity{
				ID:           id,
				TenantID:     asset.TenantID,
				AssetID:      asset.ID,
				StableKey:    snap.StableKey,
				EntityType:   snap.EntityType,
				Name:         snap.Name,
				Label:        snap.Label,
				Properties:   snap.Properties,
				SourceRefs:   snap.SourceRefs,
				ChunkRefs:    snap.ChunkRefs,
				Confidence:   snap.Confidence,
				ReviewStatus: types.CompileReviewStatusApproved,
				CreatedAt:    now,
				UpdatedAt:    now,
			})
		}
		relations := make([]*types.CompileRelation, 0, len(relSnaps))
		for _, snap := range relSnaps {
			relations = append(relations, &types.CompileRelation{
				ID:             uuid.NewString(),
				TenantID:       asset.TenantID,
				AssetID:        asset.ID,
				StableKey:      snap.StableKey,
				RelationType:   snap.RelationType,
				Name:           snap.Name,
				Label:          snap.Label,
				SourceEntityID: entityIDByKey[snap.SourceEntityKey],
				TargetEntityID: entityIDByKey[snap.TargetEntityKey],
				Properties:     snap.Properties,
				SourceRefs:     snap.SourceRefs,
				ChunkRefs:      snap.ChunkRefs,
				Confidence:     snap.Confidence,
				ReviewStatus:   types.CompileReviewStatusApproved,
				CreatedAt:      now,
				UpdatedAt:      now,
			})
		}
		if len(entities) > 0 {
			if err := s.repo.UpsertEntities(ctx, asset.TenantID, entities); err != nil {
				return nil, err
			}
		}
		if len(relations) > 0 {
			if err := s.repo.UpsertRelations(ctx, asset.TenantID, relations); err != nil {
				return nil, err
			}
		}
		asset.Status = types.CompileAssetStatusDraft
		asset.UpdatedAt = now
		if err := s.repo.UpdateAsset(ctx, asset); err != nil {
			return nil, err
		}
		return asset, nil
	}
	return nil, compileBadRequest("unsupported asset kind")
}

func (s *Service) ListEntities(
	ctx context.Context, assetID string, filter types.CompileInstanceFilter,
) (*types.CompileInstanceListResponse, error) {
	asset, _, err := s.requireAssetRead(ctx, assetID)
	if err != nil {
		return nil, err
	}
	page, pageSize := normalizeCompilePage(filter)
	items, total, err := s.repo.ListEntities(ctx, asset.TenantID, asset.ID, filter)
	if err != nil {
		return nil, err
	}
	return &types.CompileInstanceListResponse{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

func (s *Service) ListRelations(
	ctx context.Context, assetID string, filter types.CompileInstanceFilter,
) (*types.CompileInstanceListResponse, error) {
	asset, _, err := s.requireAssetRead(ctx, assetID)
	if err != nil {
		return nil, err
	}
	page, pageSize := normalizeCompilePage(filter)
	items, total, err := s.repo.ListRelations(ctx, asset.TenantID, asset.ID, filter)
	if err != nil {
		return nil, err
	}
	return &types.CompileInstanceListResponse{Items: items, Total: total, Page: page, PageSize: pageSize}, nil
}

func normalizeCompilePage(filter types.CompileInstanceFilter) (int, int) {
	page := filter.Page
	if page < 1 {
		page = 1
	}
	size := filter.PageSize
	if size < 1 {
		size = 20
	}
	if size > 200 {
		size = 200
	}
	return page, size
}

func (s *Service) UpdateEntityDraft(
	ctx context.Context, entityID string, req *types.UpdateCompileDraftRequest,
) (*types.CompileEntity, error) {
	entity, err := s.repo.GetEntity(ctx, compileTenantID(ctx), entityID)
	if err != nil {
		if errors.Is(err, repository.ErrCompileNotFound) {
			return nil, compileNotFound("compile entity not found")
		}
		return nil, err
	}
	asset, err := s.requireAsset(ctx, entity.AssetID)
	if err != nil {
		return nil, err
	}
	if err := s.validateDraftProperties(ctx, asset, entity.EntityType, req.Properties); err != nil {
		return nil, err
	}
	entity.DraftProperties = req.Properties
	if err := s.repo.UpdateEntity(ctx, entity); err != nil {
		return nil, err
	}
	return entity, nil
}

func (s *Service) UpdateRelationDraft(
	ctx context.Context, relationID string, req *types.UpdateCompileDraftRequest,
) (*types.CompileRelation, error) {
	relation, err := s.repo.GetRelation(ctx, compileTenantID(ctx), relationID)
	if err != nil {
		if errors.Is(err, repository.ErrCompileNotFound) {
			return nil, compileNotFound("compile relation not found")
		}
		return nil, err
	}
	asset, err := s.requireAsset(ctx, relation.AssetID)
	if err != nil {
		return nil, err
	}
	if err := s.validateDraftProperties(ctx, asset, "", req.Properties); err != nil {
		return nil, err
	}
	relation.DraftProperties = req.Properties
	if err := s.repo.UpdateRelation(ctx, relation); err != nil {
		return nil, err
	}
	return relation, nil
}

func (s *Service) validateDraftProperties(
	ctx context.Context, asset *types.CompileAsset, entityType string, raw types.JSON,
) error {
	if len(raw) == 0 {
		return compileBadRequest("properties is required")
	}
	var props map[string]interface{}
	if err := json.Unmarshal(raw, &props); err != nil {
		return compileBadRequest("properties must be a json object")
	}
	if entityType == "" {
		return nil
	}
	schemaAsset, err := s.repo.GetAsset(ctx, asset.TenantID, asset.SchemaAssetID)
	if err != nil || schemaAsset == nil {
		return nil
	}
	schema, err := decodeSchema(schemaAsset.Content)
	if err != nil {
		return nil
	}
	allowed := map[string]struct{}{}
	for _, obj := range schema.Objects {
		if obj.Name != entityType {
			continue
		}
		for _, attr := range obj.Attributes {
			allowed[attr.Name] = struct{}{}
		}
		break
	}
	if len(allowed) == 0 {
		return nil
	}
	for key := range props {
		if _, ok := allowed[key]; !ok {
			return compileBadRequest(fmt.Sprintf("unknown attribute: %s", key))
		}
	}
	return nil
}

func (s *Service) ReviewInstances(
	ctx context.Context, assetID string, req *types.ReviewCompileInstancesRequest,
) (int, error) {
	asset, err := s.requireAsset(ctx, assetID)
	if err != nil {
		return 0, err
	}
	if req == nil {
		return 0, compileBadRequest("request is required")
	}
	decision := strings.TrimSpace(req.Decision)
	if decision != types.CompileReviewStatusApproved && decision != types.CompileReviewStatusRejected {
		return 0, compileBadRequest("invalid review decision")
	}
	if len(req.IDs) == 0 && !req.All {
		return 0, compileBadRequest("ids or all is required")
	}
	count := 0
	switch req.Kind {
	case "entity":
		entities, err := s.collectEntitiesForReview(ctx, asset, req)
		if err != nil {
			return 0, err
		}
		now := time.Now()
		for _, entity := range entities {
			applyEntityReview(entity, decision, now)
		}
		if len(entities) > 0 {
			if err := s.repo.UpdateEntities(ctx, entities); err != nil {
				return 0, err
			}
		}
		count = len(entities)
	case "relation":
		relations, err := s.collectRelationsForReview(ctx, asset, req)
		if err != nil {
			return 0, err
		}
		now := time.Now()
		for _, rel := range relations {
			applyRelationReview(rel, decision, now)
		}
		if len(relations) > 0 {
			if err := s.repo.UpdateRelations(ctx, relations); err != nil {
				return 0, err
			}
		}
		count = len(relations)
	default:
		return 0, compileBadRequest("kind must be entity or relation")
	}
	s.logAudit(ctx, types.AuditActionCompileReviewUpdated, asset.SpaceID, asset.ID,
		map[string]interface{}{"kind": req.Kind, "decision": decision, "count": count})
	return count, nil
}

func (s *Service) collectEntitiesForReview(
	ctx context.Context, asset *types.CompileAsset, req *types.ReviewCompileInstancesRequest,
) ([]*types.CompileEntity, error) {
	if len(req.IDs) > 0 {
		out := make([]*types.CompileEntity, 0, len(req.IDs))
		for _, id := range req.IDs {
			entity, err := s.repo.GetEntity(ctx, asset.TenantID, id)
			if err != nil {
				if errors.Is(err, repository.ErrCompileNotFound) {
					continue
				}
				return nil, err
			}
			// 显式指定实例 ID 时允许改判已审阅实例的状态（通过 ↔ 驳回）；仅校验归属资产。
			if entity.AssetID != asset.ID {
				continue
			}
			out = append(out, entity)
		}
		return out, nil
	}
	filter := req.Filter
	filter.Status = types.CompileReviewStatusPending
	return s.listAllEntities(ctx, asset.TenantID, asset.ID, filter)
}

func (s *Service) collectRelationsForReview(
	ctx context.Context, asset *types.CompileAsset, req *types.ReviewCompileInstancesRequest,
) ([]*types.CompileRelation, error) {
	if len(req.IDs) > 0 {
		out := make([]*types.CompileRelation, 0, len(req.IDs))
		for _, id := range req.IDs {
			rel, err := s.repo.GetRelation(ctx, asset.TenantID, id)
			if err != nil {
				if errors.Is(err, repository.ErrCompileNotFound) {
					continue
				}
				return nil, err
			}
			// 显式指定实例 ID 时允许改判已审阅实例的状态（通过 ↔ 驳回）；仅校验归属资产。
			if rel.AssetID != asset.ID {
				continue
			}
			out = append(out, rel)
		}
		return out, nil
	}
	filter := req.Filter
	filter.Status = types.CompileReviewStatusPending
	return s.listAllRelations(ctx, asset.TenantID, asset.ID, filter)
}

// autoApprovePendingInstances 回扫空间内已存在的待审实例：
// 与 Build 阶段同一判定口径（置信度达标、无质量提示、无冲突、无人工草稿）的 pending 实例直接通过。
// 返回本次自动通过的实体与关系总数；每个资产写一条审阅审计记录。
func (s *Service) autoApprovePendingInstances(ctx context.Context, space *types.CompileSpace) (int, error) {
	if space == nil || !space.AutoApproveEnabled {
		return 0, nil
	}
	assets, err := s.repo.ListAssets(ctx, space.TenantID, space.ID)
	if err != nil {
		return 0, err
	}
	now := time.Now()
	total := 0
	for _, asset := range assets {
		if asset == nil {
			continue
		}
		if asset.Kind != types.CompileAssetKindOntology && asset.Kind != types.CompileAssetKindKnowledgeGraph {
			continue
		}
		pendingFilter := types.CompileInstanceFilter{Status: types.CompileReviewStatusPending}
		entities, err := s.listAllEntities(ctx, asset.TenantID, asset.ID, pendingFilter)
		if err != nil {
			return total, err
		}
		approvedEntities := make([]*types.CompileEntity, 0)
		for _, entity := range entities {
			if entity == nil || len(entity.DraftProperties) > 0 {
				continue
			}
			if !shouldAutoApprove(space, entity.Confidence, entity.QualityFlags, entity.Conflicts) {
				continue
			}
			entity.ReviewStatus = types.CompileReviewStatusApproved
			entity.ReviewNote = types.CompileAutoApproveNote
			entity.UpdatedAt = now
			approvedEntities = append(approvedEntities, entity)
		}
		if len(approvedEntities) > 0 {
			if err := s.repo.UpdateEntities(ctx, approvedEntities); err != nil {
				return total, err
			}
		}
		relations, err := s.listAllRelations(ctx, asset.TenantID, asset.ID, pendingFilter)
		if err != nil {
			return total, err
		}
		approvedRelations := make([]*types.CompileRelation, 0)
		for _, rel := range relations {
			if rel == nil || len(rel.DraftProperties) > 0 {
				continue
			}
			if !shouldAutoApprove(space, rel.Confidence, rel.QualityFlags, rel.Conflicts) {
				continue
			}
			rel.ReviewStatus = types.CompileReviewStatusApproved
			rel.ReviewNote = types.CompileAutoApproveNote
			rel.UpdatedAt = now
			approvedRelations = append(approvedRelations, rel)
		}
		if len(approvedRelations) > 0 {
			if err := s.repo.UpdateRelations(ctx, approvedRelations); err != nil {
				return total, err
			}
		}
		count := len(approvedEntities) + len(approvedRelations)
		if count > 0 {
			total += count
			s.logAudit(ctx, types.AuditActionCompileReviewUpdated, asset.SpaceID, asset.ID,
				map[string]interface{}{
					"kind":     "auto",
					"decision": types.CompileReviewStatusApproved,
					"count":    count,
					"source":   "space_auto_approve",
				})
		}
	}
	return total, nil
}

func applyEntityReview(entity *types.CompileEntity, decision string, now time.Time) {
	if decision == types.CompileReviewStatusApproved && len(entity.DraftProperties) > 0 {
		base := decodeStringMap(entity.Properties)
		draft := decodeStringMap(entity.DraftProperties)
		for k, v := range draft {
			base[k] = v
		}
		entity.Properties = mapToJSON(base)
		entity.DraftProperties = nil
	}
	entity.ReviewStatus = decision
	entity.UpdatedAt = now
}

func applyRelationReview(rel *types.CompileRelation, decision string, now time.Time) {
	if decision == types.CompileReviewStatusApproved && len(rel.DraftProperties) > 0 {
		base := decodeStringMap(rel.Properties)
		draft := decodeStringMap(rel.DraftProperties)
		for k, v := range draft {
			base[k] = v
		}
		rel.Properties = mapToJSON(base)
		rel.DraftProperties = nil
	}
	rel.ReviewStatus = decision
	rel.UpdatedAt = now
}

func (s *Service) listAllEntities(
	ctx context.Context, tenantID uint64, assetID string, filter types.CompileInstanceFilter,
) ([]*types.CompileEntity, error) {
	filter.Page = 1
	filter.PageSize = 200
	var all []*types.CompileEntity
	for {
		items, total, err := s.repo.ListEntities(ctx, tenantID, assetID, filter)
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if len(all) >= int(total) || len(items) == 0 {
			break
		}
		filter.Page++
	}
	return all, nil
}

func (s *Service) listAllRelations(
	ctx context.Context, tenantID uint64, assetID string, filter types.CompileInstanceFilter,
) ([]*types.CompileRelation, error) {
	filter.Page = 1
	filter.PageSize = 200
	var all []*types.CompileRelation
	for {
		items, total, err := s.repo.ListRelations(ctx, tenantID, assetID, filter)
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if len(all) >= int(total) || len(items) == 0 {
			break
		}
		filter.Page++
	}
	return all, nil
}

func stringArrayEqual(a, b types.StringArray) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (s *Service) refreshSourceState(ctx context.Context, asset *types.CompileAsset) error {
	if asset == nil {
		return nil
	}
	docRefs := compileAssetDocRefs(asset.SourceRefs)
	if len(docRefs) == 0 {
		return nil
	}
	state := types.CompileSourceState{}
	missing := types.StringArray{}
	updated := types.StringArray{}
	for _, ref := range docRefs {
		if strings.HasPrefix(ref, "wiki:") {
			// Wiki 派生来源按页面 slug 与版本校验状态。
			if s.wikiRepo == nil {
				continue
			}
			kbID, slug, version, ok := parseCompileWikiRef(ref)
			if !ok {
				continue
			}
			page, pageErr := s.wikiRepo.GetPageBySlug(ctx, kbID, slug)
			if pageErr != nil || page == nil {
				missing = append(missing, ref)
				continue
			}
			if page.Version != version {
				updated = append(updated, ref)
			}
			continue
		}
		docID := compileDocIDFromRef(ref)
		if docID == "" {
			continue
		}
		knowledge, err := s.knowledgeService.GetKnowledgeByID(ctx, docID)
		if err != nil || knowledge == nil {
			missing = append(missing, ref)
			continue
		}
		if asset.PublishedAt != nil && knowledge.UpdatedAt.After(*asset.PublishedAt) {
			updated = append(updated, ref)
		}
	}
	now := time.Now()
	state.MissingDocs = missing
	state.UpdatedDocs = updated
	state.CheckedAt = &now
	var existing types.CompileSourceState
	if len(asset.SourceState) > 0 {
		_ = json.Unmarshal(asset.SourceState, &existing)
	}
	if stringArrayEqual(existing.MissingDocs, missing) && stringArrayEqual(existing.UpdatedDocs, updated) {
		return nil
	}
	asset.SourceState = mustJSON(state)
	asset.UpdatedAt = now
	return s.repo.UpdateAsset(ctx, asset)
}
