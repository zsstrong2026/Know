package compile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

// requireAssetEntity 读取资产下的工作区实体；跨资产或不存在返回 404。
func (s *Service) requireAssetEntity(
	ctx context.Context, asset *types.CompileAsset, entityID string,
) (*types.CompileEntity, error) {
	entity, err := s.repo.GetEntity(ctx, asset.TenantID, strings.TrimSpace(entityID))
	if err != nil {
		if errors.Is(err, repository.ErrCompileNotFound) {
			return nil, compileNotFound("compile entity not found")
		}
		return nil, err
	}
	if entity.AssetID != asset.ID {
		return nil, compileNotFound("compile entity not found")
	}
	return entity, nil
}

// mergeRelationEvidence 把被合并关系的证据 / 属性 / 质量提示并入保留关系。
func mergeRelationEvidence(kept, incoming *types.CompileRelation, now time.Time) {
	props := decodeStringMap(kept.Properties)
	conflicts := decodeConflicts(kept.Conflicts)
	mergeProperties(props, &conflicts, decodeStringMap(incoming.Properties), incoming.Confidence,
		[]string(incoming.SourceRefs), []string(incoming.ChunkRefs))
	kept.Properties = mapToJSON(props)
	kept.Conflicts = mustJSON(conflicts)
	kept.QualityFlags = mergeStringArray(kept.QualityFlags, incoming.QualityFlags)
	kept.SourceRefs = mergeStringArray(kept.SourceRefs, incoming.SourceRefs)
	kept.ChunkRefs = mergeStringArray(kept.ChunkRefs, incoming.ChunkRefs)
	if incoming.Confidence > kept.Confidence {
		kept.Confidence = incoming.Confidence
	}
	// 仅当两条关系都已通过时保留 approved，否则回到待审。
	if kept.ReviewStatus != types.CompileReviewStatusApproved ||
		incoming.ReviewStatus != types.CompileReviewStatusApproved {
		kept.ReviewStatus = types.CompileReviewStatusPending
	}
	kept.UpdatedAt = now
}

// MergeEntities 把 source_entity_id 合并进 target_entity_id：重连关系端点、合并属性 / 证据 / 别名并写入审计。
func (s *Service) MergeEntities(
	ctx context.Context, assetID string, req *types.MergeCompileEntitiesRequest,
) (*types.MergeCompileEntitiesResponse, error) {
	asset, err := s.requireAsset(ctx, assetID)
	if err != nil {
		return nil, err
	}
	if asset.Kind != types.CompileAssetKindOntology {
		return nil, compileBadRequest("merge requires an ontology instance asset")
	}
	if req == nil {
		return nil, compileBadRequest("request is required")
	}
	sourceID := strings.TrimSpace(req.SourceEntityID)
	targetID := strings.TrimSpace(req.TargetEntityID)
	if sourceID == "" || targetID == "" {
		return nil, compileBadRequest("source_entity_id and target_entity_id are required")
	}
	if sourceID == targetID {
		return nil, compileBadRequest("source and target entities must differ")
	}
	source, err := s.requireAssetEntity(ctx, asset, sourceID)
	if err != nil {
		return nil, err
	}
	target, err := s.requireAssetEntity(ctx, asset, targetID)
	if err != nil {
		return nil, err
	}
	if source.EntityType != target.EntityType {
		return nil, compileBadRequest("entities must have the same entity_type")
	}

	allEntities, err := s.listAllEntities(ctx, asset.TenantID, asset.ID, types.CompileInstanceFilter{})
	if err != nil {
		return nil, err
	}
	keyByID := make(map[string]string, len(allEntities)+1)
	for _, e := range allEntities {
		if e != nil {
			keyByID[e.ID] = e.StableKey
		}
	}
	relations, err := s.listAllRelations(ctx, asset.TenantID, asset.ID, types.CompileInstanceFilter{})
	if err != nil {
		return nil, err
	}

	now := time.Now()
	upsertByID := map[string]*types.CompileRelation{}
	var upsertOrder []string
	addUpsert := func(rel *types.CompileRelation) {
		if _, ok := upsertByID[rel.ID]; !ok {
			upsertOrder = append(upsertOrder, rel.ID)
		}
		upsertByID[rel.ID] = rel
	}
	existingByKey := map[string]*types.CompileRelation{}
	moved := map[string]bool{}
	for _, rel := range relations {
		if rel == nil {
			continue
		}
		if rel.SourceEntityID == source.ID || rel.TargetEntityID == source.ID {
			moved[rel.ID] = true
			continue
		}
		existingByKey[rel.StableKey] = rel
	}

	var deleteRelIDs []string
	movedCount, mergedCount := 0, 0
	for _, rel := range relations {
		if rel == nil || !moved[rel.ID] {
			continue
		}
		newSourceID, newTargetID := rel.SourceEntityID, rel.TargetEntityID
		if newSourceID == source.ID {
			newSourceID = target.ID
		}
		if newTargetID == source.ID {
			newTargetID = target.ID
		}
		newKey := CompileRelationStableKey(rel.RelationType, keyByID[newSourceID], keyByID[newTargetID])
		if kept, ok := existingByKey[newKey]; ok && kept.ID != rel.ID {
			// 合并后与已有关系重复：证据并入已有关系，删除被移动的关系。
			mergeRelationEvidence(kept, rel, now)
			addUpsert(kept)
			deleteRelIDs = append(deleteRelIDs, rel.ID)
			mergedCount++
			continue
		}
		rel.SourceEntityID, rel.TargetEntityID = newSourceID, newTargetID
		rel.StableKey = newKey
		rel.UpdatedAt = now
		existingByKey[newKey] = rel
		addUpsert(rel)
		movedCount++
	}

	// 目标保留名称与稳定键；来源名称与别名并入目标别名，使后续重建归并到目标实体。
	sourceAliases := append([]string{source.Name, source.Label}, []string(source.Aliases)...)
	target.Aliases = mergeAliases(target.Name, target.Aliases, sourceAliases)
	targetProps := decodeStringMap(target.Properties)
	for k, v := range decodeStringMap(source.Properties) {
		if _, exists := targetProps[k]; !exists {
			targetProps[k] = v
		}
	}
	target.Properties = mapToJSON(targetProps)
	target.Conflicts = mustJSON(append(decodeConflicts(target.Conflicts), decodeConflicts(source.Conflicts)...))
	target.QualityFlags = mergeStringArray(target.QualityFlags, source.QualityFlags)
	target.SourceRefs = mergeStringArray(target.SourceRefs, source.SourceRefs)
	target.ChunkRefs = mergeStringArray(target.ChunkRefs, source.ChunkRefs)
	if source.Confidence > target.Confidence {
		target.Confidence = source.Confidence
	}
	target.ReviewStatus = types.CompileReviewStatusPending
	target.ReviewNote = fmt.Sprintf("合并自 %s", source.Name)
	target.UpdatedAt = now

	upsertRelations := make([]*types.CompileRelation, 0, len(upsertOrder))
	for _, id := range upsertOrder {
		upsertRelations = append(upsertRelations, upsertByID[id])
	}
	if err := s.repo.MergeEntityWorkspace(ctx, asset.TenantID, target, source.ID, upsertRelations, deleteRelIDs); err != nil {
		return nil, err
	}
	s.logAudit(ctx, types.AuditActionCompileEntityMerged, asset.SpaceID, asset.ID, map[string]interface{}{
		"source_entity_id": source.ID,
		"target_entity_id": target.ID,
		"source_name":      source.Name,
		"target_name":      target.Name,
		"moved_relations":  movedCount,
		"merged_relations": mergedCount,
	})
	return &types.MergeCompileEntitiesResponse{
		Entity:          target,
		MovedRelations:  movedCount,
		MergedRelations: mergedCount,
	}, nil
}

// SplitEntity 从原实体拆分出新实体，可把指定关系端点迁移到新实体并写入审计。
func (s *Service) SplitEntity(
	ctx context.Context, assetID string, req *types.SplitCompileEntityRequest,
) (*types.SplitCompileEntityResponse, error) {
	asset, err := s.requireAsset(ctx, assetID)
	if err != nil {
		return nil, err
	}
	if asset.Kind != types.CompileAssetKindOntology {
		return nil, compileBadRequest("split requires an ontology instance asset")
	}
	if req == nil {
		return nil, compileBadRequest("request is required")
	}
	orig, err := s.requireAssetEntity(ctx, asset, req.EntityID)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return nil, compileBadRequest("name is required")
	}
	entityType := strings.TrimSpace(req.EntityType)
	if entityType == "" {
		entityType = orig.EntityType
	}
	props := map[string]interface{}{}
	if len(req.Properties) > 0 {
		if err := json.Unmarshal(req.Properties, &props); err != nil {
			return nil, compileBadRequest("properties must be a json object")
		}
	}

	newKey := CompileEntityStableKey(entityType, name)
	dupes, err := s.repo.ListEntitiesByStableKeys(ctx, asset.TenantID, asset.ID, []string{newKey})
	if err != nil {
		return nil, err
	}
	if len(dupes) > 0 {
		return nil, compileConflict("an entity with the same name already exists")
	}
	now := time.Now()
	newEntity := &types.CompileEntity{
		ID:           uuid.NewString(),
		TenantID:     asset.TenantID,
		AssetID:      asset.ID,
		StableKey:    newKey,
		EntityType:   entityType,
		Name:         name,
		Label:        name,
		Aliases:      types.StringArray(NormalizeCompileAliases(name, nil)),
		Properties:   mapToJSON(props),
		Conflicts:    mustJSON([]types.CompileConflict{}),
		SourceRefs:   append(types.StringArray{}, orig.SourceRefs...),
		ChunkRefs:    append(types.StringArray{}, orig.ChunkRefs...),
		Confidence:   orig.Confidence,
		ReviewStatus: types.CompileReviewStatusPending,
		ReviewNote:   fmt.Sprintf("拆分自 %s", orig.Name),
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	allEntities, err := s.listAllEntities(ctx, asset.TenantID, asset.ID, types.CompileInstanceFilter{})
	if err != nil {
		return nil, err
	}
	keyByID := make(map[string]string, len(allEntities)+1)
	for _, e := range allEntities {
		if e != nil {
			keyByID[e.ID] = e.StableKey
		}
	}
	keyByID[newEntity.ID] = newEntity.StableKey

	relations, err := s.listAllRelations(ctx, asset.TenantID, asset.ID, types.CompileInstanceFilter{})
	if err != nil {
		return nil, err
	}
	relByID := make(map[string]*types.CompileRelation, len(relations))
	for _, rel := range relations {
		if rel != nil {
			relByID[rel.ID] = rel
		}
	}
	requested := map[string]bool{}
	var requestedIDs []string
	for _, id := range req.RelationIDs {
		id = strings.TrimSpace(id)
		if id == "" || requested[id] {
			continue
		}
		rel := relByID[id]
		if rel == nil {
			return nil, compileBadRequest("relation not found: " + id)
		}
		if rel.SourceEntityID != orig.ID && rel.TargetEntityID != orig.ID {
			return nil, compileBadRequest("relation does not touch the source entity: " + id)
		}
		requested[id] = true
		requestedIDs = append(requestedIDs, id)
	}
	sort.Strings(requestedIDs)

	existingByKey := map[string]*types.CompileRelation{}
	for _, rel := range relations {
		if rel == nil || requested[rel.ID] {
			continue
		}
		existingByKey[rel.StableKey] = rel
	}
	upsertByID := map[string]*types.CompileRelation{}
	var upsertOrder []string
	addUpsert := func(rel *types.CompileRelation) {
		if _, ok := upsertByID[rel.ID]; !ok {
			upsertOrder = append(upsertOrder, rel.ID)
		}
		upsertByID[rel.ID] = rel
	}
	var deleteRelIDs []string
	for _, id := range requestedIDs {
		rel := relByID[id]
		newSourceID, newTargetID := rel.SourceEntityID, rel.TargetEntityID
		if newSourceID == orig.ID {
			newSourceID = newEntity.ID
		}
		if newTargetID == orig.ID {
			newTargetID = newEntity.ID
		}
		newRelKey := CompileRelationStableKey(rel.RelationType, keyByID[newSourceID], keyByID[newTargetID])
		if kept, ok := existingByKey[newRelKey]; ok && kept.ID != rel.ID {
			mergeRelationEvidence(kept, rel, now)
			addUpsert(kept)
			deleteRelIDs = append(deleteRelIDs, rel.ID)
			continue
		}
		rel.SourceEntityID, rel.TargetEntityID = newSourceID, newTargetID
		rel.StableKey = newRelKey
		rel.UpdatedAt = now
		existingByKey[newRelKey] = rel
		addUpsert(rel)
	}
	upsertRelations := make([]*types.CompileRelation, 0, len(upsertOrder))
	for _, id := range upsertOrder {
		upsertRelations = append(upsertRelations, upsertByID[id])
	}
	if err := s.repo.SplitEntityWorkspace(ctx, asset.TenantID, newEntity, upsertRelations, deleteRelIDs); err != nil {
		return nil, err
	}
	s.logAudit(ctx, types.AuditActionCompileEntitySplit, asset.SpaceID, asset.ID, map[string]interface{}{
		"entity_id":       orig.ID,
		"new_entity_id":   newEntity.ID,
		"new_name":        name,
		"moved_relations": len(upsertRelations),
	})
	return &types.SplitCompileEntityResponse{Entity: newEntity, Relations: upsertRelations}, nil
}
