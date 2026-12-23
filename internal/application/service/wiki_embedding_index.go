package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const (
	wikiEmbeddingChunkRunes = 800
	wikiEmbeddingMaxChunks  = 40
	wikiEmbeddingEmbedBatch = 32
)

// SetWikiPageEmbeddingRepository 在容器装配阶段注入 Wiki 向量索引仓储，避免调整服务构造签名。
func SetWikiPageEmbeddingRepository(
	svc interfaces.WikiPageService, repo interfaces.WikiPageEmbeddingRepository,
) {
	if s, ok := svc.(*wikiPageService); ok {
		s.embeddingRepo = repo
	}
}

// syncWikiPageEmbeddingBestEffort 在页面生命周期写入后尽力同步向量索引，失败不回滚页面写入。
func (s *wikiPageService) syncWikiPageEmbeddingBestEffort(ctx context.Context, page *types.WikiPage) {
	if s == nil || s.embeddingRepo == nil || page == nil {
		return
	}
	if _, err := s.syncWikiPageEmbedding(ctx, page); err != nil {
		logger.Warnf(ctx, "wiki embedding index sync failed for page %s (%s): %v",
			page.ID, page.Slug, err)
	}
}

func (s *wikiPageService) deleteWikiPageEmbedding(ctx context.Context, page *types.WikiPage) {
	if s == nil || s.embeddingRepo == nil || page == nil || page.ID == "" {
		return
	}
	if err := s.embeddingRepo.DeleteByPageID(ctx, page.TenantID, page.ID); err != nil {
		logger.Warnf(ctx, "wiki embedding index delete failed for page %s (%s): %v",
			page.ID, page.Slug, err)
	}
}

// resolveWikiEmbedderForKB 根据知识库绑定的嵌入模型解析 embedder；缺失返回 nil（索引降级）。
func (s *wikiPageService) resolveWikiEmbedderForKB(ctx context.Context, kbID string) embedding.Embedder {
	if s.modelService == nil || s.kbService == nil || strings.TrimSpace(kbID) == "" {
		return nil
	}
	kb, err := s.kbService.GetKnowledgeBaseByIDOnly(ctx, kbID)
	if err != nil || kb == nil {
		return nil
	}
	return s.resolveWikiEmbedder(ctx, []*types.KnowledgeBase{kb})
}

// splitWikiEmbeddingChunks 把页面正文按段落/行切成确定性片段，控制单片段长度与总量。
func splitWikiEmbeddingChunks(content string) []string {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil
	}
	var out []string
	var current strings.Builder
	currentRunes := 0
	flush := func() {
		text := strings.TrimSpace(current.String())
		if text != "" {
			out = append(out, text)
		}
		current.Reset()
		currentRunes = 0
	}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		lineRunes := len([]rune(line))
		if currentRunes > 0 && currentRunes+lineRunes+1 > wikiEmbeddingChunkRunes {
			flush()
		}
		if currentRunes > 0 {
			current.WriteString("\n")
			currentRunes++
		}
		current.WriteString(line)
		currentRunes += lineRunes
	}
	flush()
	if len(out) > wikiEmbeddingMaxChunks {
		out = out[:wikiEmbeddingMaxChunks]
	}
	return out
}

func wikiEmbeddingHeader(page *types.WikiPage) string {
	if page == nil {
		return ""
	}
	parts := make([]string, 0, 3)
	if title := strings.TrimSpace(page.Title); title != "" {
		parts = append(parts, title)
	}
	if len(page.Aliases) > 0 {
		parts = append(parts, strings.Join(page.Aliases, " "))
	}
	if summary := strings.TrimSpace(page.Summary); summary != "" {
		parts = append(parts, summary)
	}
	return strings.Join(parts, "\n")
}

func wikiEmbeddingContentHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// buildWikiPageEmbeddingRows 生成页面切片索引记录（初始为 pending，嵌入成功后置 ready）。
func buildWikiPageEmbeddingRows(page *types.WikiPage) []*types.WikiPageEmbedding {
	if page == nil || page.ID == "" {
		return nil
	}
	content := strings.TrimSpace(page.Content)
	if content == "" {
		content = strings.TrimSpace(page.Summary)
	}
	if content == "" {
		content = strings.TrimSpace(page.Title)
	}
	chunks := splitWikiEmbeddingChunks(content)
	header := wikiEmbeddingHeader(page)
	rows := make([]*types.WikiPageEmbedding, 0, len(chunks))
	for i, chunk := range chunks {
		embedText := chunk
		if header != "" {
			embedText = header + "\n\n" + chunk
		}
		rows = append(rows, &types.WikiPageEmbedding{
			ID:              fmt.Sprintf("wpe-%s-%d", page.ID, i),
			TenantID:        page.TenantID,
			KnowledgeBaseID: page.KnowledgeBaseID,
			PageID:          page.ID,
			Slug:            page.Slug,
			PageVersion:     page.Version,
			ChunkIndex:      i,
			Content:         chunk,
			ContentHash:     wikiEmbeddingContentHash(embedText),
			Status:          types.WikiEmbeddingStatusPending,
		})
	}
	return rows
}

// syncWikiPageEmbedding 重建单页向量索引：归档页面直接清理；嵌入不可用时保留 pending/failed 状态。
func (s *wikiPageService) syncWikiPageEmbedding(ctx context.Context, page *types.WikiPage) (int, error) {
	if s == nil || s.embeddingRepo == nil || page == nil || page.ID == "" {
		return 0, nil
	}
	if page.Status == types.WikiPageStatusArchived {
		if err := s.embeddingRepo.DeleteByPageID(ctx, page.TenantID, page.ID); err != nil {
			return 0, err
		}
		return 0, nil
	}
	rows := buildWikiPageEmbeddingRows(page)
	embedder := s.resolveWikiEmbedderForKB(ctx, page.KnowledgeBaseID)
	if embedder == nil {
		// 知识库未配置嵌入模型或模型暂不可用：保留现有索引不动，检索自动回退关键字；
		// 后续可通过重建索引任务补齐。
		return 0, nil
	}

	texts := make([]string, len(rows))
	for i, row := range rows {
		header := wikiEmbeddingHeader(page)
		if header != "" {
			texts[i] = header + "\n\n" + row.Content
		} else {
			texts[i] = row.Content
		}
	}
	vectors := make([][]float32, len(rows))
	for start := 0; start < len(texts); start += wikiEmbeddingEmbedBatch {
		end := start + wikiEmbeddingEmbedBatch
		if end > len(texts) {
			end = len(texts)
		}
		batch, err := embedder.BatchEmbed(ctx, texts[start:end])
		if err != nil {
			s.markWikiEmbeddingFailed(ctx, rows, err)
			return 0, err
		}
		if len(batch) != end-start {
			err := fmt.Errorf("wiki embedding batch size mismatch: got %d want %d", len(batch), end-start)
			s.markWikiEmbeddingFailed(ctx, rows, err)
			return 0, err
		}
		for offset, vec := range batch {
			vectors[start+offset] = vec
		}
	}
	modelID := strings.TrimSpace(embedder.GetModelID())
	if modelID == "" {
		modelID = strings.TrimSpace(embedder.GetModelName())
	}
	for i, row := range rows {
		if len(vectors[i]) == 0 {
			row.Status = types.WikiEmbeddingStatusFailed
			row.Error = "empty embedding vector"
			continue
		}
		row.ModelID = modelID
		row.Dims = len(vectors[i])
		row.Vector = types.EncodeEmbedding(vectors[i])
		row.Status = types.WikiEmbeddingStatusReady
		row.Error = ""
	}
	if err := s.embeddingRepo.ReplacePageEmbeddings(ctx, page.ID, rows); err != nil {
		return 0, err
	}
	return len(rows), nil
}

func (s *wikiPageService) markWikiEmbeddingFailed(
	ctx context.Context, rows []*types.WikiPageEmbedding, cause error,
) {
	if s.embeddingRepo == nil || len(rows) == 0 {
		return
	}
	for _, row := range rows {
		row.Status = types.WikiEmbeddingStatusFailed
		row.Error = cause.Error()
	}
	if err := s.embeddingRepo.ReplacePageEmbeddings(ctx, rows[0].PageID, rows); err != nil {
		logger.Warnf(ctx, "wiki embedding index write failed state: %v", err)
	}
}

// RebuildWikiEmbeddingIndex 重建单个页面或整个知识库的向量索引，支持 ctx 取消与失败重试一次。
func (s *wikiPageService) RebuildWikiEmbeddingIndex(
	ctx context.Context, kbID, slug string,
) (*types.WikiEmbeddingRebuildResult, error) {
	kbID = strings.TrimSpace(kbID)
	slug = strings.TrimSpace(slug)
	if kbID == "" {
		return nil, fmt.Errorf("knowledge_base_id is required")
	}
	if s.embeddingRepo == nil {
		return nil, fmt.Errorf("wiki embedding index is not configured")
	}
	res := &types.WikiEmbeddingRebuildResult{KnowledgeBaseID: kbID, Slug: slug}
	indexOne := func(page *types.WikiPage) {
		if page == nil {
			return
		}
		res.Pages++
		var lastErr error
		for attempt := 0; attempt < 2; attempt++ {
			if err := ctx.Err(); err != nil {
				lastErr = err
				break
			}
			chunks, err := s.syncWikiPageEmbedding(ctx, page)
			if err == nil {
				res.Chunks += chunks
				return
			}
			lastErr = err
		}
		res.Failed++
		res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", page.Slug, lastErr))
	}

	if slug != "" {
		page, err := s.repo.GetBySlug(ctx, kbID, slug)
		if err != nil {
			return nil, err
		}
		indexOne(page)
		return res, ctx.Err()
	}

	const pageSize = 100
	for pageNo := 1; ; pageNo++ {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		pages, total, err := s.repo.List(ctx, &types.WikiPageListRequest{
			KnowledgeBaseID: kbID,
			Page:            pageNo,
			PageSize:        pageSize,
		})
		if err != nil {
			return res, err
		}
		if len(pages) == 0 {
			break
		}
		for _, page := range pages {
			if err := ctx.Err(); err != nil {
				return res, err
			}
			indexOne(page)
		}
		if len(pages) < pageSize || int64(pageNo*pageSize) >= total {
			break
		}
	}
	return res, nil
}

// wikiSearchIndexedPages 走持久化向量索引召回页面并结合关键字结果融合打分。
func (s *wikiPageService) wikiSearchIndexedPages(
	ctx context.Context,
	embedder embedding.Embedder,
	kbIDs []string,
	query string,
	keywordPages []*types.WikiPage,
	limit int,
) ([]*types.WikiPage, bool) {
	if s.embeddingRepo == nil || embedder == nil {
		return nil, false
	}
	queryVec, err := embedder.Embed(types.WithEmbedQuery(ctx), query)
	if err != nil || len(queryVec) == 0 {
		logger.Warnf(ctx, "wiki hybrid search: embed query failed: %v", err)
		return nil, false
	}
	modelID := strings.TrimSpace(embedder.GetModelID())
	if modelID == "" {
		modelID = strings.TrimSpace(embedder.GetModelName())
	}
	hits, err := s.embeddingRepo.RankPagesByVector(
		ctx, kbIDs, queryVec, modelID, wikiSemanticMinScore, wikiSemanticHitLimit(limit),
	)
	if err != nil {
		logger.Warnf(ctx, "wiki hybrid search: rank vector index failed: %v", err)
		return nil, false
	}
	if len(hits) == 0 && len(keywordPages) == 0 {
		return nil, false
	}
	scored := map[string]*wikiScoredPage{}
	for idx, page := range keywordPages {
		if page == nil || page.ID == "" {
			continue
		}
		keywordScore := 1.0 - 0.5*float64(idx)/float64(max(len(keywordPages), 1))
		scored[page.ID] = &wikiScoredPage{
			page: page, score: wikiSemanticKeywordWeight * keywordScore, keywordHit: true,
		}
	}
	for _, hit := range hits {
		if hit == nil || hit.PageID == "" {
			continue
		}
		similarity := hit.Score
		if similarity < 0 {
			similarity = 0
		}
		entry := scored[hit.PageID]
		if entry == nil {
			page, getErr := s.repo.GetByID(ctx, hit.PageID)
			if getErr != nil || page == nil || page.Status == types.WikiPageStatusArchived {
				continue
			}
			entry = &wikiScoredPage{page: page}
			scored[hit.PageID] = entry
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
		entry.page.SearchScore = roundWikiScore(entry.score)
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
	sortWikiScoredPages(list)
	if len(list) > limit {
		list = list[:limit]
	}
	out := make([]*types.WikiPage, 0, len(list))
	for _, entry := range list {
		out = append(out, entry.page)
	}
	return out, true
}

func wikiSemanticHitLimit(limit int) int {
	hits := limit * 3
	if hits < 20 {
		hits = 20
	}
	if hits > 100 {
		hits = 100
	}
	return hits
}

func roundWikiScore(score float64) float64 {
	return float64(int(score*10000+0.5)) / 10000
}

func sortWikiScoredPages(list []*wikiScoredPage) {
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		if !list[i].page.UpdatedAt.Equal(list[j].page.UpdatedAt) {
			return list[i].page.UpdatedAt.After(list[j].page.UpdatedAt)
		}
		return list[i].page.Slug < list[j].page.Slug
	})
}
