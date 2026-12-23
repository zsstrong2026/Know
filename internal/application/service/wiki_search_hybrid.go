package service

import (
	"context"
	"math"
	"strings"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/types"
)

const (
	wikiSemanticExcerptRunes  = 600
	wikiSemanticMinScore      = 0.32
	wikiSemanticKeywordWeight = 0.35
	wikiSemanticVectorWeight  = 0.65
)

type wikiScoredPage struct {
	page        *types.WikiPage
	score       float64
	keywordHit  bool
	semanticHit bool
}

// hybridSearchPages 合并关键字召回与持久化向量索引召回；索引或嵌入模型不可用时静默回退关键字。
func (s *wikiPageService) hybridSearchPages(
	ctx context.Context,
	kbs []*types.KnowledgeBase,
	kbIDs []string,
	query string,
	limit int,
	semantic bool,
) ([]*types.WikiPage, error) {
	if limit <= 0 {
		limit = 10
	}
	if limit > 50 {
		limit = 50
	}
	fetchLimit := limit * 3
	if fetchLimit < 30 {
		fetchLimit = 30
	}
	if fetchLimit > 50 {
		fetchLimit = 50
	}
	keywordPages, err := s.repo.SearchAcross(ctx, kbIDs, query, fetchLimit)
	if err != nil {
		if isInvalidWikiSearchQuery(err) {
			return nil, apperrors.NewBadRequestError("invalid search query")
		}
		return nil, err
	}
	if !semantic || s.modelService == nil || s.embeddingRepo == nil {
		return annotateKeywordOnlyPages(keywordPages, limit), nil
	}
	embedder := s.resolveWikiEmbedder(ctx, kbs)
	if embedder == nil {
		return annotateKeywordOnlyPages(keywordPages, limit), nil
	}
	if pages, ok := s.wikiSearchIndexedPages(ctx, embedder, kbIDs, query, keywordPages, limit); ok {
		return pages, nil
	}
	return annotateKeywordOnlyPages(keywordPages, limit), nil
}

func annotateKeywordOnlyPages(pages []*types.WikiPage, limit int) []*types.WikiPage {
	if len(pages) > limit {
		pages = pages[:limit]
	}
	out := make([]*types.WikiPage, 0, len(pages))
	for idx, page := range pages {
		if page == nil {
			continue
		}
		score := 1.0 - 0.5*float64(idx)/float64(max(len(pages), 1))
		page.SearchScore = math.Round(score*10000) / 10000
		page.SearchMatch = "keyword"
		out = append(out, page)
	}
	return out
}

func (s *wikiPageService) resolveWikiEmbedder(
	ctx context.Context, kbs []*types.KnowledgeBase,
) embedding.Embedder {
	if s.modelService == nil {
		return nil
	}
	for _, kb := range kbs {
		if kb == nil || strings.TrimSpace(kb.EmbeddingModelID) == "" {
			continue
		}
		embedder, err := s.modelService.GetEmbeddingModel(ctx, kb.EmbeddingModelID)
		if err == nil && embedder != nil {
			return embedder
		}
	}
	return nil
}

func truncateWikiRunes(text string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes])
}

func wikiCosineSimilarity(a, b []float32) float64 {
	return types.CosineSimilarity(a, b)
}
