package repository

import (
	"context"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ListKnowledgeFolderPaths lists explicitly created folders. They keep the
// folder visible in the tree even when no document is filed into it.
func (r *knowledgeRepository) ListKnowledgeFolderPaths(
	ctx context.Context, tenantID uint64, kbID string,
) ([]string, error) {
	paths := make([]string, 0)
	err := r.db.WithContext(ctx).
		Model(&types.KnowledgeFolder{}).
		Where("tenant_id = ? AND knowledge_base_id = ?", tenantID, kbID).
		Order("path ASC").
		Pluck("path", &paths).Error
	return paths, err
}

// CreateKnowledgeFolder registers an explicitly created folder path.
func (r *knowledgeRepository) CreateKnowledgeFolder(
	ctx context.Context, tenantID uint64, kbID string, path string,
) error {
	now := time.Now()
	return r.db.WithContext(ctx).Create(&types.KnowledgeFolder{
		ID:              uuid.New().String(),
		TenantID:        tenantID,
		KnowledgeBaseID: kbID,
		Path:            path,
		CreatedAt:       now,
		UpdatedAt:       now,
	}).Error
}

// KnowledgeFolderPathTaken reports whether path already exists in the knowledge
// base. A path also exists implicitly when a document lives in it or below it,
// which is how derived folders are materialized in the tree.
func (r *knowledgeRepository) KnowledgeFolderPathTaken(
	ctx context.Context, tenantID uint64, kbID string, path string,
) (bool, error) {
	var documentCount int64
	if err := r.db.WithContext(ctx).
		Model(&types.Knowledge{}).
		Where("tenant_id = ? AND knowledge_base_id = ? AND parse_status <> ?",
			tenantID, kbID, types.ParseStatusDeleting).
		Where("folder_path = ? OR folder_path LIKE ? ESCAPE ?",
			path, escapeLikeKeyword(path)+"/%", likeEscapeChar).
		Count(&documentCount).Error; err != nil {
		return false, err
	}
	if documentCount > 0 {
		return true, nil
	}

	var folderCount int64
	err := r.db.WithContext(ctx).
		Model(&types.KnowledgeFolder{}).
		Where("tenant_id = ? AND knowledge_base_id = ? AND (path = ? OR path LIKE ? ESCAPE ?)",
			tenantID, kbID, path, escapeLikeKeyword(path)+"/%", likeEscapeChar).
		Count(&folderCount).Error
	return folderCount > 0, err
}

// ListKnowledgeIDsInFolderSubtree lists documents stored in path and in every
// folder below it.
func (r *knowledgeRepository) ListKnowledgeIDsInFolderSubtree(
	ctx context.Context, tenantID uint64, kbID string, path string,
) ([]string, error) {
	ids := make([]string, 0)
	err := r.db.WithContext(ctx).
		Model(&types.Knowledge{}).
		Where("tenant_id = ? AND knowledge_base_id = ? AND parse_status <> ?",
			tenantID, kbID, types.ParseStatusDeleting).
		Where("folder_path = ? OR folder_path LIKE ? ESCAPE ?",
			path, escapeLikeKeyword(path)+"/%", likeEscapeChar).
		Pluck("id", &ids).Error
	return ids, err
}

// FlattenKnowledgeFolderSubtree dissolves a folder: documents in it and below it
// move up to the parent folder (the knowledge base root for a top-level folder),
// and every explicit record of the branch is removed. Unlike a rename this does
// not materialize a record for the parent, so deleting a folder never leaves an
// extra empty folder behind.
func (r *knowledgeRepository) FlattenKnowledgeFolderSubtree(
	ctx context.Context, tenantID uint64, kbID string, path string,
) (int64, error) {
	parent := types.KnowledgeFolderParent(path)

	var rows []*types.Knowledge
	if err := r.db.WithContext(ctx).
		Select("id", "folder_path").
		Where("tenant_id = ? AND knowledge_base_id = ? AND (folder_path = ? OR folder_path LIKE ? ESCAPE ?)",
			tenantID, kbID, path, escapeLikeKeyword(path)+"/%", likeEscapeChar).
		Find(&rows).Error; err != nil {
		return 0, err
	}

	// Group rewrites by destination so each distinct path is one UPDATE.
	byTarget := map[string][]string{}
	for _, row := range rows {
		suffix := strings.TrimPrefix(row.FolderPath, path)
		target := types.NormalizeKnowledgeFolderPath(parent + suffix)
		byTarget[target] = append(byTarget[target], row.ID)
	}

	var affected int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for target, ids := range byTarget {
			result := tx.Model(&types.Knowledge{}).
				Where("tenant_id = ? AND knowledge_base_id = ? AND id IN (?)", tenantID, kbID, ids).
				Updates(map[string]interface{}{"folder_path": target, "updated_at": time.Now()})
			if result.Error != nil {
				return result.Error
			}
			affected += result.RowsAffected
		}
		return tx.Where("tenant_id = ? AND knowledge_base_id = ? AND (path = ? OR path LIKE ? ESCAPE ?)",
			tenantID, kbID, path, escapeLikeKeyword(path)+"/%", likeEscapeChar).
			Delete(&types.KnowledgeFolder{}).Error
	})
	if err != nil {
		return 0, err
	}
	return affected, nil
}

// DeleteKnowledgeFolderSubtree removes the explicit folder records of path and
// everything below it.
func (r *knowledgeRepository) DeleteKnowledgeFolderSubtree(
	ctx context.Context, tenantID uint64, kbID string, path string,
) error {
	return r.db.WithContext(ctx).
		Where("tenant_id = ? AND knowledge_base_id = ? AND (path = ? OR path LIKE ? ESCAPE ?)",
			tenantID, kbID, path, escapeLikeKeyword(path)+"/%", likeEscapeChar).
		Delete(&types.KnowledgeFolder{}).Error
}

// renameKnowledgeFolderRecords rewrites explicit folder paths alongside the
// document rewrite. A record whose destination already exists is dropped so a
// merge keeps exactly one row per path, matching the document behaviour.
func renameKnowledgeFolderRecords(
	tx *gorm.DB, tenantID uint64, kbID string, from string, to string,
) error {
	var records []*types.KnowledgeFolder
	if err := tx.Where("tenant_id = ? AND knowledge_base_id = ? AND (path = ? OR path LIKE ? ESCAPE ?)",
		tenantID, kbID, from, escapeLikeKeyword(from)+"/%", likeEscapeChar).
		Find(&records).Error; err != nil {
		return err
	}

	for _, record := range records {
		suffix := strings.TrimPrefix(record.Path, from)
		target := types.NormalizeKnowledgeFolderPath(to + suffix)
		if target == record.Path {
			continue
		}
		if target == "" {
			// 重命名到根目录等于取消该文件夹，记录没有意义。
			if err := tx.Where("id = ?", record.ID).Delete(&types.KnowledgeFolder{}).Error; err != nil {
				return err
			}
			continue
		}

		var conflict int64
		if err := tx.Model(&types.KnowledgeFolder{}).
			Where("tenant_id = ? AND knowledge_base_id = ? AND path = ? AND id <> ?",
				tenantID, kbID, target, record.ID).
			Count(&conflict).Error; err != nil {
			return err
		}
		if conflict > 0 {
			if err := tx.Where("id = ?", record.ID).Delete(&types.KnowledgeFolder{}).Error; err != nil {
				return err
			}
			continue
		}

		if err := tx.Model(&types.KnowledgeFolder{}).
			Where("id = ?", record.ID).
			Updates(map[string]interface{}{"path": target, "updated_at": time.Now()}).Error; err != nil {
			return err
		}
	}
	return nil
}
