package service

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/types"
)

const (
	// wikiSemanticCandidateLimit 限制每次语义重排加载的候选页面数量（按最近更新排序）。
	wikiSemanticCandidateLimit = 300
	wikiSemanticEmbedBatch     = 32
	wikiSemanticExcerptRunes   = 600
	wikiSemanticMinScore       = 0.32
	wikiSemanticMaxCache       = 4000
	wikiSemanticKeywordWeight  = 0.35
	wikiSemanticVectorWeight   = 0.65
)

type wikiScoredPage struct {
	page          *types.WikiPage
	score         float64
	keywordHit    bool
	semanticHit   bool
	fromCandidate bool
}

// hybridSearchPages 合并关键字召回与嵌入语义重排；语义链路不可用时静默回退关键字结果。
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
	if !semantic || s.modelService == nil {
		return annotateKeywordOnlyPages(keywordPages, limit), nil
	}
	embedder := s.resolveWikiEmbedder(ctx, kbs)
	if embedder == nil {
		return annotateKeywordOnlyPages(keywordPages, limit), nil
	}
	candidates, err := s.repo.ListSearchCandidates(ctx, kbIDs, wikiSemanticCandidateLimit)
	if err != nil {
		logger.Warnf(ctx, "wiki hybrid search: list candidates failed: %v", err)
		return annotateKeywordOnlyPages(keywordPages, limit), nil
	}
	if len(candidates) == 0 {
		return annotateKeywordOnlyPages(keywordPages, limit), nil
	}
	queryVec, err := embedder.Embed(types.WithEmbedQuery(ctx), query)
	if err != nil || len(queryVec) == 0 {
		logger.Warnf(ctx, "wiki hybrid search: embed query failed: %v", err)
		return annotateKeywordOnlyPages(keywordPages, limit), nil
	}
	vectors, err := s.embeddingVectorsForCandidates(ctx, embedder, candidates)
	if err != nil {
		logger.Warnf(ctx, "wiki hybrid search: embed candidates failed: %v", err)
		return annotateKeywordOnlyPages(keywordPages, limit), nil
	}

	scored := map[string]*wikiScoredPage{}
	for idx, page := range keywordPages {
		if page == nil || page.ID == "" {
			continue
		}
		keywordScore := 1.0 - 0.5*float64(idx)/float64(max(len(keywordPages), 1))
		scored[page.ID] = &wikiScoredPage{
			page:       page,
			score:      wikiSemanticKeywordWeight * keywordScore,
			keywordHit: true,
		}
	}
	for i, candidate := range candidates {
		if candidate == nil || candidate.ID == "" || i >= len(vectors) || len(vectors[i]) == 0 {
			continue
		}
		similarity := wikiCosineSimilarity(queryVec, vectors[i])
		if similarity < 0 {
			similarity = 0
		}
		entry := scored[candidate.ID]
		if entry == nil {
			if similarity < wikiSemanticMinScore {
				continue
			}
			entry = &wikiScoredPage{
				page:          wikiPageFromCandidate(candidate),
				fromCandidate: true,
			}
			scored[candidate.ID] = entry
		}
		entry.score += wikiSemanticVectorWeight * similarity
		if similarity >= wikiSemanticMinScore {
			entry.semanticHit = true
		}
	}

	list := make([]*wikiScoredPage, 0, len(scored))
	for _, entry := range scored {
		if !entry.keywordHit && !entry.semanticHit {
			continue
		}
		entry.page.SearchScore = math.Round(entry.score*10000) / 10000
		switch {
		case entry.keywordHit && entry.semanticHit:
			entry.page.SearchMatch = "hybrid"
		case entry.semanticHit:
			entry.page.SearchMatch = "semantic"
		default:
			entry.page.SearchMatch = "keyword"
		}
		list = append(list, entry)
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		if !list[i].page.UpdatedAt.Equal(list[j].page.UpdatedAt) {
			return list[i].page.UpdatedAt.After(list[j].page.UpdatedAt)
		}
		return list[i].page.Slug < list[j].page.Slug
	})
	if len(list) > limit {
		list = list[:limit]
	}
	out := make([]*types.WikiPage, 0, len(list))
	for _, entry := range list {
		page := entry.page
		// 语义命中的候选只带轻量字段，返回前补齐完整页面（失败时降级为轻量字段）。
		if entry.fromCandidate {
			if full, getErr := s.repo.GetByID(ctx, page.ID); getErr == nil && full != nil {
				full.SearchScore = page.SearchScore
				full.SearchMatch = page.SearchMatch
				page = full
			}
		}
		out = append(out, page)
	}
	return out, nil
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

func wikiPageFromCandidate(candidate *types.WikiPageSearchCandidate) *types.WikiPage {
	return &types.WikiPage{
		ID:              candidate.ID,
		KnowledgeBaseID: candidate.KnowledgeBaseID,
		Slug:            candidate.Slug,
		Title:           candidate.Title,
		PageType:        candidate.PageType,
		Summary:         candidate.Summary,
		Aliases:         candidate.Aliases,
		Version:         candidate.Version,
		UpdatedAt:       candidate.UpdatedAt,
	}
}

func wikiCandidateEmbedText(candidate *types.WikiPageSearchCandidate) string {
	if candidate == nil {
		return ""
	}
	var b strings.Builder
	if title := strings.TrimSpace(candidate.Title); title != "" {
		b.WriteString(title)
		b.WriteString("\n")
	}
	if len(candidate.Aliases) > 0 {
		b.WriteString(strings.Join(candidate.Aliases, " "))
		b.WriteString("\n")
	}
	if summary := strings.TrimSpace(candidate.Summary); summary != "" {
		b.WriteString(summary)
		b.WriteString("\n")
	}
	b.WriteString(truncateWikiRunes(strings.TrimSpace(candidate.ContentExcerpt), wikiSemanticExcerptRunes))
	return strings.TrimSpace(b.String())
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

func wikiEmbeddingCacheKey(modelID string, candidate *types.WikiPageSearchCandidate) string {
	return fmt.Sprintf("%s|%s|%d|%d", modelID, candidate.ID, candidate.Version, candidate.UpdatedAt.Unix())
}

// embeddingVectorsForCandidates 优先命中页面向量缓存，缺失部分按批调用嵌入模型。
func (s *wikiPageService) embeddingVectorsForCandidates(
	ctx context.Context, embedder embedding.Embedder, candidates []*types.WikiPageSearchCandidate,
) ([][]float32, error) {
	vectors := make([][]float32, len(candidates))
	keys := make([]string, len(candidates))
	modelID := embedder.GetModelID()
	if modelID == "" {
		modelID = embedder.GetModelName()
	}
	missingIdx := make([]int, 0)
	missingTexts := make([]string, 0)
	s.embeddingCacheMu.Lock()
	if s.embeddingCache == nil {
		s.embeddingCache = map[string][]float32{}
	}
	for i, candidate := range candidates {
		key := wikiEmbeddingCacheKey(modelID, candidate)
		keys[i] = key
		if vec, ok := s.embeddingCache[key]; ok && len(vec) > 0 {
			vectors[i] = vec
			continue
		}
		text := wikiCandidateEmbedText(candidate)
		if text == "" {
			continue
		}
		missingIdx = append(missingIdx, i)
		missingTexts = append(missingTexts, text)
	}
	s.embeddingCacheMu.Unlock()

	for start := 0; start < len(missingTexts); start += wikiSemanticEmbedBatch {
		end := start + wikiSemanticEmbedBatch
		if end > len(missingTexts) {
			end = len(missingTexts)
		}
		batch, err := embedder.BatchEmbed(ctx, missingTexts[start:end])
		if err != nil {
			return nil, err
		}
		if len(batch) != end-start {
			return nil, fmt.Errorf("embedding batch size mismatch: got %d want %d", len(batch), end-start)
		}
		s.embeddingCacheMu.Lock()
		if len(s.embeddingCache) > wikiSemanticMaxCache {
			s.embeddingCache = map[string][]float32{}
		}
		for offset, vec := range batch {
			idx := missingIdx[start+offset]
			vectors[idx] = vec
			if len(vec) > 0 {
				s.embeddingCache[keys[idx]] = vec
			}
		}
		s.embeddingCacheMu.Unlock()
	}
	return vectors, nil
}

func wikiCosineSimilarity(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		x, y := float64(a[i]), float64(b[i])
		dot += x * y
		normA += x * x
		normB += y * y
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}
