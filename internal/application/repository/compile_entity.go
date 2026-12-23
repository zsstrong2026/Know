package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func compilePage(filter types.CompileInstanceFilter) (page, pageSize int) {
	page = filter.Page
	if page < 1 {
		page = 1
	}
	pageSize = filter.PageSize
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}
	return page, pageSize
}

func (r *compileRepository) sourceDocLike(query *gorm.DB, docID string) *gorm.DB {
	if docID == "" {
		return query
	}
	pattern := "%" + docID + "%"
	if r.isSQLite() {
		return query.Where("CAST(source_refs AS TEXT) LIKE ?", pattern)
	}
	return query.Where("source_refs::text LIKE ?", pattern)
}

func (r *compileRepository) UpsertEntities(ctx context.Context, tenantID uint64, entities []*types.CompileEntity) error {
	if len(entities) == 0 {
		return nil
	}
	now := time.Now()
	for _, entity := range entities {
		entity.TenantID = tenantID
		if entity.CreatedAt.IsZero() {
			entity.CreatedAt = now
		}
		entity.UpdatedAt = now
	}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}, {Name: "asset_id"}, {Name: "stable_key"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"entity_type", "name", "label", "aliases", "properties", "draft_properties",
			"conflicts", "quality_flags", "source_refs", "chunk_refs", "confidence", "review_status",
			"review_note", "updated_at",
		}),
	}).CreateInBatches(entities, 200).Error
}

func (r *compileRepository) ListEntities(
	ctx context.Context, tenantID uint64, assetID string, filter types.CompileInstanceFilter,
) ([]*types.CompileEntity, int64, error) {
	q := r.db.WithContext(ctx).Model(&types.CompileEntity{}).
		Where("tenant_id = ? AND asset_id = ?", tenantID, assetID)
	if filter.EntityType != "" {
		q = q.Where("entity_type = ?", filter.EntityType)
	}
	if filter.Status != "" {
		q = q.Where("review_status = ?", filter.Status)
	}
	if filter.Query != "" {
		like := "%" + strings.ToLower(filter.Query) + "%"
		q = q.Where("LOWER(name) LIKE ? OR LOWER(label) LIKE ?", like, like)
	}
	q = r.sourceDocLike(q, filter.SourceDocID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page, pageSize := compilePage(filter)
	var entities []*types.CompileEntity
	err := q.Order("created_at ASC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&entities).Error
	if err != nil {
		return nil, 0, err
	}
	return entities, total, nil
}

func (r *compileRepository) GetEntity(ctx context.Context, tenantID uint64, id string) (*types.CompileEntity, error) {
	var entity types.CompileEntity
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&entity).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCompileNotFound
	}
	if err != nil {
		return nil, err
	}
	return &entity, nil
}

func (r *compileRepository) UpdateEntity(ctx context.Context, entity *types.CompileEntity) error {
	entity.UpdatedAt = time.Now()
	return r.db.WithContext(ctx).Save(entity).Error
}

func (r *compileRepository) UpdateEntities(ctx context.Context, entities []*types.CompileEntity) error {
	if len(entities) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, entity := range entities {
			entity.UpdatedAt = time.Now()
			if err := tx.Save(entity).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *compileRepository) ListEntitiesByStableKeys(
	ctx context.Context, tenantID uint64, assetID string, keys []string,
) ([]*types.CompileEntity, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	var entities []*types.CompileEntity
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND asset_id = ? AND stable_key IN ?", tenantID, assetID, keys).
		Find(&entities).Error
	if err != nil {
		return nil, err
	}
	return entities, nil
}

// MergeEntityWorkspace 在一个事务内保存合并后的目标实体、重连关系并删除被合并实体。
func (r *compileRepository) MergeEntityWorkspace(
	ctx context.Context, tenantID uint64, target *types.CompileEntity, deleteEntityID string,
	relations []*types.CompileRelation, deleteRelationIDs []string,
) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if target != nil {
			target.UpdatedAt = time.Now()
			if err := tx.Save(target).Error; err != nil {
				return err
			}
		}
		if len(deleteRelationIDs) > 0 {
			if err := tx.Where("tenant_id = ? AND id IN ?", tenantID, deleteRelationIDs).
				Delete(&types.CompileRelation{}).Error; err != nil {
				return err
			}
		}
		for _, rel := range relations {
			if rel == nil {
				continue
			}
			rel.UpdatedAt = time.Now()
			if err := tx.Save(rel).Error; err != nil {
				return err
			}
		}
		if deleteEntityID != "" {
			if err := tx.Where("tenant_id = ? AND id = ?", tenantID, deleteEntityID).
				Delete(&types.CompileEntity{}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// SplitEntityWorkspace 在一个事务内创建拆分出的新实体并重连关系。
func (r *compileRepository) SplitEntityWorkspace(
	ctx context.Context, tenantID uint64, entity *types.CompileEntity,
	relations []*types.CompileRelation, deleteRelationIDs []string,
) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if entity != nil {
			now := time.Now()
			if entity.CreatedAt.IsZero() {
				entity.CreatedAt = now
			}
			entity.UpdatedAt = now
			if err := tx.Create(entity).Error; err != nil {
				return err
			}
		}
		if len(deleteRelationIDs) > 0 {
			if err := tx.Where("tenant_id = ? AND id IN ?", tenantID, deleteRelationIDs).
				Delete(&types.CompileRelation{}).Error; err != nil {
				return err
			}
		}
		for _, rel := range relations {
			if rel == nil {
				continue
			}
			rel.UpdatedAt = time.Now()
			if err := tx.Save(rel).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *compileRepository) DeleteEntitiesByAsset(ctx context.Context, tenantID uint64, assetID string) error {
	return r.db.WithContext(ctx).Where("tenant_id = ? AND asset_id = ?", tenantID, assetID).
		Delete(&types.CompileEntity{}).Error
}

func (r *compileRepository) ListEntitySnapshots(
	ctx context.Context, tenantID uint64, assetID, revisionID string,
) ([]*types.CompileEntityRevision, error) {
	var rows []*types.CompileEntityRevision
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND asset_id = ? AND revision_id = ?", tenantID, assetID, revisionID).
		Order("stable_key ASC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *compileRepository) DeleteEntitySnapshotsByAsset(ctx context.Context, tenantID uint64, assetID string) error {
	return r.db.WithContext(ctx).Where("tenant_id = ? AND asset_id = ?", tenantID, assetID).
		Delete(&types.CompileEntityRevision{}).Error
}

func (r *compileRepository) UpsertRelations(ctx context.Context, tenantID uint64, relations []*types.CompileRelation) error {
	if len(relations) == 0 {
		return nil
	}
	now := time.Now()
	for _, rel := range relations {
		rel.TenantID = tenantID
		if rel.CreatedAt.IsZero() {
			rel.CreatedAt = now
		}
		rel.UpdatedAt = now
	}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}, {Name: "asset_id"}, {Name: "stable_key"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"relation_type", "name", "label", "source_entity_id", "target_entity_id",
			"properties", "draft_properties", "conflicts", "quality_flags", "source_refs", "chunk_refs",
			"confidence", "review_status", "review_note", "updated_at",
		}),
	}).CreateInBatches(relations, 200).Error
}

func (r *compileRepository) ListRelations(
	ctx context.Context, tenantID uint64, assetID string, filter types.CompileInstanceFilter,
) ([]*types.CompileRelation, int64, error) {
	q := r.db.WithContext(ctx).Model(&types.CompileRelation{}).
		Where("tenant_id = ? AND asset_id = ?", tenantID, assetID)
	if filter.RelationType != "" {
		q = q.Where("relation_type = ?", filter.RelationType)
	}
	if filter.Status != "" {
		q = q.Where("review_status = ?", filter.Status)
	}
	if filter.Query != "" {
		like := "%" + strings.ToLower(filter.Query) + "%"
		q = q.Where("LOWER(name) LIKE ? OR LOWER(label) LIKE ?", like, like)
	}
	q = r.sourceDocLike(q, filter.SourceDocID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page, pageSize := compilePage(filter)
	var relations []*types.CompileRelation
	err := q.Order("created_at ASC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&relations).Error
	if err != nil {
		return nil, 0, err
	}
	return relations, total, nil
}

func (r *compileRepository) GetRelation(ctx context.Context, tenantID uint64, id string) (*types.CompileRelation, error) {
	var relation types.CompileRelation
	err := r.db.WithContext(ctx).Where("tenant_id = ? AND id = ?", tenantID, id).First(&relation).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCompileNotFound
	}
	if err != nil {
		return nil, err
	}
	return &relation, nil
}

func (r *compileRepository) UpdateRelation(ctx context.Context, relation *types.CompileRelation) error {
	relation.UpdatedAt = time.Now()
	return r.db.WithContext(ctx).Save(relation).Error
}

func (r *compileRepository) UpdateRelations(ctx context.Context, relations []*types.CompileRelation) error {
	if len(relations) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, rel := range relations {
			rel.UpdatedAt = time.Now()
			if err := tx.Save(rel).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *compileRepository) ListRelationsByStableKeys(
	ctx context.Context, tenantID uint64, assetID string, keys []string,
) ([]*types.CompileRelation, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	var relations []*types.CompileRelation
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND asset_id = ? AND stable_key IN ?", tenantID, assetID, keys).
		Find(&relations).Error
	if err != nil {
		return nil, err
	}
	return relations, nil
}

func (r *compileRepository) DeleteRelationsByAsset(ctx context.Context, tenantID uint64, assetID string) error {
	return r.db.WithContext(ctx).Where("tenant_id = ? AND asset_id = ?", tenantID, assetID).
		Delete(&types.CompileRelation{}).Error
}

func (r *compileRepository) ListRelationSnapshots(
	ctx context.Context, tenantID uint64, assetID, revisionID string,
) ([]*types.CompileRelationRevision, error) {
	var rows []*types.CompileRelationRevision
	err := r.db.WithContext(ctx).
		Where("tenant_id = ? AND asset_id = ? AND revision_id = ?", tenantID, assetID, revisionID).
		Order("stable_key ASC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *compileRepository) DeleteRelationSnapshotsByAsset(ctx context.Context, tenantID uint64, assetID string) error {
	return r.db.WithContext(ctx).Where("tenant_id = ? AND asset_id = ?", tenantID, assetID).
		Delete(&types.CompileRelationRevision{}).Error
}
