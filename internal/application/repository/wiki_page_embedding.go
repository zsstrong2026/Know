package repository

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

type wikiPageEmbeddingRepository struct {
	db          *gorm.DB
	vectorOnce  sync.Once
	vectorReady bool
}

// NewWikiPageEmbeddingRepository 创建 Wiki 页面向量索引仓储。
func NewWikiPageEmbeddingRepository(db *gorm.DB) interfaces.WikiPageEmbeddingRepository {
	return &wikiPageEmbeddingRepository{db: db}
}

func (r *wikiPageEmbeddingRepository) supportsVectorColumn() bool {
	r.vectorOnce.Do(func() {
		if r.db == nil || r.db.Dialector == nil || r.db.Dialector.Name() != "postgres" {
			return
		}
		r.vectorReady = r.db.Migrator().HasColumn(&types.WikiPageEmbedding{}, "embedding")
	})
	return r.vectorReady
}

// ReplacePageEmbeddings 事务内删除旧切片并写入新切片，保持页面索引原子替换。
func (r *wikiPageEmbeddingRepository) ReplacePageEmbeddings(
	ctx context.Context, pageID string, rows []*types.WikiPageEmbedding,
) error {
	if pageID == "" {
		return nil
	}
	now := time.Now()
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("page_id = ?", pageID).Delete(&types.WikiPageEmbedding{}).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		for _, row := range rows {
			if row.ID == "" {
				continue
			}
			if row.CreatedAt.IsZero() {
				row.CreatedAt = now
			}
			row.UpdatedAt = now
		}
		if err := tx.CreateInBatches(rows, 100).Error; err != nil {
			return err
		}
		if !r.supportsVectorColumn() {
			return nil
		}
		for _, row := range rows {
			if row.Status != types.WikiEmbeddingStatusReady || len(row.Vector) == 0 {
				continue
			}
			literal := types.FormatEmbeddingLiteral(types.DecodeEmbedding(row.Vector))
			if literal == "" {
				continue
			}
			if err := tx.Exec(
				`UPDATE wiki_page_embeddings SET embedding = ?::halfvec WHERE id = ?`,
				literal, row.ID,
			).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *wikiPageEmbeddingRepository) DeleteByPageID(
	ctx context.Context, tenantID uint64, pageID string,
) error {
	if pageID == "" {
		return nil
	}
	return r.db.WithContext(ctx).
		Where("tenant_id = ? AND page_id = ?", tenantID, pageID).
		Delete(&types.WikiPageEmbedding{}).Error
}

func (r *wikiPageEmbeddingRepository) DeleteByKnowledgeBaseID(
	ctx context.Context, tenantID uint64, kbID string,
) error {
	if kbID == "" {
		return nil
	}
	return r.db.WithContext(ctx).
		Where("tenant_id = ? AND knowledge_base_id = ?", tenantID, kbID).
		Delete(&types.WikiPageEmbedding{}).Error
}

// RankPagesByVector 在授权知识库范围内召回语义最相近的页面（同页多切片取最高分）。
func (r *wikiPageEmbeddingRepository) RankPagesByVector(
	ctx context.Context,
	kbIDs []string, queryVector []float32, modelID string, minScore float64, limit int,
) ([]*types.WikiPageEmbeddingHit, error) {
	if len(kbIDs) == 0 || len(queryVector) == 0 || modelID == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	if r.supportsVectorColumn() {
		return r.rankInDatabase(ctx, kbIDs, queryVector, modelID, minScore, limit)
	}
	return r.rankInProcess(ctx, kbIDs, queryVector, modelID, minScore, limit)
}

func (r *wikiPageEmbeddingRepository) rankInDatabase(
	ctx context.Context,
	kbIDs []string, queryVector []float32, modelID string, minScore float64, limit int,
) ([]*types.WikiPageEmbeddingHit, error) {
	literal := types.FormatEmbeddingLiteral(queryVector)
	if literal == "" {
		return nil, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(kbIDs)), ",")
	sql := `
		SELECT page_id, knowledge_base_id, MAX(slug) AS slug,
		       MAX(1 - (embedding::halfvec <=> ?::halfvec)) AS score
		FROM wiki_page_embeddings
		WHERE knowledge_base_id IN (` + placeholders + `) AND model_id = ? AND dims = ? AND status = ?
		  AND embedding IS NOT NULL
		GROUP BY page_id, knowledge_base_id
		HAVING MAX(1 - (embedding::halfvec <=> ?::halfvec)) >= ?
		ORDER BY score DESC
		LIMIT ?`
	args := make([]interface{}, 0, len(kbIDs)+8)
	args = append(args, literal)
	for _, kbID := range kbIDs {
		args = append(args, kbID)
	}
	args = append(args, modelID, len(queryVector), types.WikiEmbeddingStatusReady, literal, minScore, limit)
	var hits []*types.WikiPageEmbeddingHit
	err := r.db.WithContext(ctx).Raw(sql, args...).Scan(&hits).Error
	if err != nil {
		return nil, err
	}
	return hits, nil
}

func (r *wikiPageEmbeddingRepository) rankInProcess(
	ctx context.Context,
	kbIDs []string, queryVector []float32, modelID string, minScore float64, limit int,
) ([]*types.WikiPageEmbeddingHit, error) {
	type storedRow struct {
		PageID          string
		KnowledgeBaseID string
		Slug            string
		Vector          []byte
	}
	var rows []storedRow
	err := r.db.WithContext(ctx).
		Model(&types.WikiPageEmbedding{}).
		Select("page_id, knowledge_base_id, slug, vector").
		Where("knowledge_base_id IN ? AND model_id = ? AND dims = ? AND status = ? AND vector IS NOT NULL",
			kbIDs, modelID, len(queryVector), types.WikiEmbeddingStatusReady).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	best := make(map[string]*types.WikiPageEmbeddingHit)
	for _, row := range rows {
		vec := types.DecodeEmbedding(row.Vector)
		if len(vec) == 0 {
			continue
		}
		score := types.CosineSimilarity(queryVector, vec)
		if score < minScore {
			continue
		}
		if prev, ok := best[row.PageID]; ok {
			if score > prev.Score {
				prev.Score = score
			}
			continue
		}
		best[row.PageID] = &types.WikiPageEmbeddingHit{
			PageID: row.PageID, KnowledgeBaseID: row.KnowledgeBaseID, Slug: row.Slug, Score: score,
		}
	}
	hits := make([]*types.WikiPageEmbeddingHit, 0, len(best))
	for _, hit := range best {
		hits = append(hits, hit)
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].PageID < hits[j].PageID
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}
