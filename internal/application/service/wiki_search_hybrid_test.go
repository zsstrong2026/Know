package service

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type wikiHybridFakeEmbedder struct {
	embedding.Embedder
}

func (wikiHybridFakeEmbedder) Embed(_ context.Context, text string) ([]float32, error) {
	return wikiHybridVector(text), nil
}

func (wikiHybridFakeEmbedder) BatchEmbed(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, text := range texts {
		out[i] = wikiHybridVector(text)
	}
	return out, nil
}

func (wikiHybridFakeEmbedder) GetModelName() string { return "fake-embed" }
func (wikiHybridFakeEmbedder) GetModelID() string   { return "emb-1" }

// wikiHybridVector 构造确定性向量：定价 / 成本 / 价格 一类同向，售后 / 故障 一类同向。
func wikiHybridVector(text string) []float32 {
	switch {
	case strings.Contains(text, "成本"), strings.Contains(text, "定价"), strings.Contains(text, "价格"), strings.Contains(text, "套餐"):
		return []float32{1, 0, 0}
	case strings.Contains(text, "售后"), strings.Contains(text, "故障"), strings.Contains(text, "维修"):
		return []float32{0, 1, 0}
	default:
		return []float32{0, 0, 1}
	}
}

type wikiHybridFakeModels struct {
	interfaces.ModelService
	embedder embedding.Embedder
}

func (m *wikiHybridFakeModels) GetEmbeddingModel(context.Context, string) (embedding.Embedder, error) {
	return m.embedder, nil
}

type wikiHybridFailingEmbedder struct {
	embedding.Embedder
}

func (wikiHybridFailingEmbedder) Embed(context.Context, string) ([]float32, error) {
	return nil, fmt.Errorf("embed unavailable")
}

func (wikiHybridFailingEmbedder) BatchEmbed(context.Context, []string) ([][]float32, error) {
	return nil, fmt.Errorf("embed unavailable")
}

func (wikiHybridFailingEmbedder) GetModelName() string { return "failing-embed" }
func (wikiHybridFailingEmbedder) GetModelID() string   { return "emb-1" }

func setupWikiHybridService(t *testing.T) (context.Context, *wikiPageService, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&types.KnowledgeBase{}, &types.WikiFolder{}, &types.WikiPage{}, &types.WikiPageRevision{},
		&types.WikiPageIssue{}, &types.WikiPageEmbedding{},
	))
	repo := repository.NewWikiPageRepository(db)
	embeddingRepo := repository.NewWikiPageEmbeddingRepository(db)
	kb := &types.KnowledgeBase{
		ID: "kb-1", TenantID: 1, EmbeddingModelID: "emb-1",
		IndexingStrategy: types.IndexingStrategy{WikiEnabled: true},
	}
	require.NoError(t, db.Create(kb).Error)
	svc := NewWikiPageService(repo, nil, &wikiSearchKBService{byID: map[string]*types.KnowledgeBase{"kb-1": kb}}, nil, nil, nil).(*wikiPageService)
	svc.modelService = &wikiHybridFakeModels{embedder: wikiHybridFakeEmbedder{}}
	svc.embeddingRepo = embeddingRepo
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	ctx = types.WithCaller(ctx, types.Caller{TenantID: 1, UserID: "u1"})
	return ctx, svc, db
}

func TestWikiHybridSearchSemanticRecallAndFallback(t *testing.T) {
	ctx, svc, _ := setupWikiHybridService(t)
	now := time.Now()
	pages := []*types.WikiPage{
		{
			ID: "p-price", TenantID: 1, KnowledgeBaseID: "kb-1", Slug: "concept/pricing",
			Title: "产品定价", PageType: types.WikiPageTypeConcept, Status: types.WikiPageStatusPublished,
			Summary: "套餐与价格说明", Content: "基础版与专业版价格说明", Version: 1,
			CreatedAt: now, UpdatedAt: now.Add(-time.Hour),
		},
		{
			ID: "p-support", TenantID: 1, KnowledgeBaseID: "kb-1", Slug: "concept/support",
			Title: "售后服务", PageType: types.WikiPageTypeConcept, Status: types.WikiPageStatusPublished,
			Summary: "故障处理与维修", Content: "故障排查与维修流程", Version: 1,
			CreatedAt: now, UpdatedAt: now,
		},
	}
	for _, page := range pages {
		_, err := svc.CreatePage(ctx, page)
		require.NoError(t, err)
	}

	// “成本”在页面中无字面命中，但语义向量与定价页同向，混合检索应召回定价页。
	result, err := svc.SearchPagesAcrossHybrid(ctx, []string{"kb-1"}, "成本", 5, true)
	require.NoError(t, err)
	require.NotEmpty(t, result)
	require.Equal(t, "p-price", result[0].ID)
	require.Equal(t, "semantic", result[0].SearchMatch)
	require.Greater(t, result[0].SearchScore, 0.0)

	// 纯关键字模式不返回无字面命中的页面
	keywordOnly, err := svc.SearchPagesAcrossHybrid(ctx, []string{"kb-1"}, "成本", 5, false)
	require.NoError(t, err)
	require.Empty(t, keywordOnly)

	// 关键字命中同时保持语义融合（hit 类型为 hybrid）
	hybridHit, err := svc.SearchPagesAcrossHybrid(ctx, []string{"kb-1"}, "定价", 5, true)
	require.NoError(t, err)
	require.NotEmpty(t, hybridHit)
	require.Equal(t, "p-price", hybridHit[0].ID)
	require.Equal(t, "hybrid", hybridHit[0].SearchMatch)

	// 单库混合检索接口同样可用
	single, err := svc.SearchPagesHybrid(ctx, "kb-1", "成本", 5)
	require.NoError(t, err)
	require.NotEmpty(t, single)
	require.Equal(t, "p-price", single[0].ID)

	// 嵌入模型缺失时自动回退关键字检索
	svc.modelService = nil
	fallback, err := svc.SearchPagesAcrossHybrid(ctx, []string{"kb-1"}, "定价", 5, true)
	require.NoError(t, err)
	require.NotEmpty(t, fallback)
	require.Equal(t, "p-price", fallback[0].ID)
	require.Equal(t, "keyword", fallback[0].SearchMatch)
}

func TestWikiHybridPageScoreFromCosine(t *testing.T) {
	a := []float32{1, 0}
	b := []float32{1, 0}
	c := []float32{0, 1}
	require.InDelta(t, 1.0, wikiCosineSimilarity(a, b), 1e-6)
	require.InDelta(t, 0.0, wikiCosineSimilarity(a, c), 1e-6)
	require.InDelta(t, 0.0, wikiCosineSimilarity(a, []float32{1}), 1e-6)
}

func newHybridPage(kbID, id, slug, title, summary, content string, updatedAt time.Time) *types.WikiPage {
	return &types.WikiPage{
		ID: id, TenantID: 1, KnowledgeBaseID: kbID, Slug: slug, Title: title,
		PageType: types.WikiPageTypeConcept, Status: types.WikiPageStatusPublished,
		Summary: summary, Content: content, Version: 1, CreatedAt: updatedAt, UpdatedAt: updatedAt,
	}
}

// TestWikiVectorIndexRemovesCandidateWindow 验证超过旧 300 页候选上限的大库中，
// 语义相关但无字面命中的最旧页面仍可被持久化向量索引召回。
func TestWikiVectorIndexRemovesCandidateWindow(t *testing.T) {
	ctx, svc, db := setupWikiHybridService(t)
	base := time.Now().Add(-time.Hour)
	target := newHybridPage("kb-1", "p-target", "concept/pricing", "产品定价", "套餐与价格说明",
		"基础版与专业版价格说明", base)
	require.NoError(t, db.Create(target).Error)
	for i := 0; i < 320; i++ {
		noise := newHybridPage("kb-1", fmt.Sprintf("p-noise-%03d", i),
			fmt.Sprintf("concept/noise-%03d", i), fmt.Sprintf("噪声页面 %d", i), "其他主题",
			"与主题无关的普通内容", base.Add(time.Duration(i+1)*time.Second))
		require.NoError(t, db.Create(noise).Error)
	}
	res, err := svc.RebuildWikiEmbeddingIndex(ctx, "kb-1", "")
	require.NoError(t, err)
	require.Equal(t, 0, res.Failed)
	require.GreaterOrEqual(t, res.Pages, 321)

	pages, err := svc.SearchPagesAcrossHybrid(ctx, []string{"kb-1"}, "成本", 5, true)
	require.NoError(t, err)
	require.NotEmpty(t, pages)
	require.Equal(t, "p-target", pages[0].ID)
	require.Equal(t, "semantic", pages[0].SearchMatch)
	require.Greater(t, pages[0].SearchScore, 0.0)
}

// TestWikiVectorIndexLifecycleAndRebuild 验证更新/归档/删除后无幽灵结果，重建可恢复缺失索引。
func TestWikiVectorIndexLifecycleAndRebuild(t *testing.T) {
	ctx, svc, _ := setupWikiHybridService(t)
	now := time.Now()
	page := newHybridPage("kb-1", "p-life", "concept/pricing", "产品定价", "套餐与价格说明",
		"基础版与专业版价格说明", now)
	_, err := svc.CreatePage(ctx, page)
	require.NoError(t, err)

	found, err := svc.SearchPagesHybrid(ctx, "kb-1", "成本", 5)
	require.NoError(t, err)
	require.NotEmpty(t, found)
	require.Equal(t, "p-life", found[0].ID)

	// 标题与内容更新为售后主题后，原“成本”语义查询不应再命中。
	page.Title = "售后服务"
	page.Content = "售后服务与故障维修流程"
	page.Summary = "售后与维修"
	_, err = svc.UpdatePage(ctx, page)
	require.NoError(t, err)
	stale, err := svc.SearchPagesHybrid(ctx, "kb-1", "成本", 5)
	require.NoError(t, err)
	require.Empty(t, stale)

	// 重建索引恢复后，新语义“维修”可被召回；“成本”仍不命中。
	require.NoError(t, svc.embeddingRepo.DeleteByPageID(ctx, 1, page.ID))
	rebuilt, err := svc.RebuildWikiEmbeddingIndex(ctx, "kb-1", page.Slug)
	require.NoError(t, err)
	require.Equal(t, 1, rebuilt.Pages)
	require.Equal(t, 0, rebuilt.Failed)
	recovered, err := svc.SearchPagesAcrossHybrid(ctx, []string{"kb-1"}, "故障", 5, true)
	require.NoError(t, err)
	require.NotEmpty(t, recovered)
	require.Equal(t, "p-life", recovered[0].ID)

	// 归档后索引被清理，无幽灵结果。
	page.Status = types.WikiPageStatusArchived
	require.NoError(t, svc.UpdatePageMeta(ctx, page))
	archived, err := svc.SearchPagesAcrossHybrid(ctx, []string{"kb-1"}, "维修", 5, true)
	require.NoError(t, err)
	require.Empty(t, archived)

	// 删除页面同样清理索引。
	page2 := newHybridPage("kb-1", "p-del", "concept/del", "产品定价", "套餐与价格说明",
		"基础版与专业版价格说明", now)
	_, err = svc.CreatePage(ctx, page2)
	require.NoError(t, err)
	require.NoError(t, svc.DeletePage(ctx, "kb-1", page2.Slug))
	gone, err := svc.SearchPagesAcrossHybrid(ctx, []string{"kb-1"}, "成本", 5, true)
	require.NoError(t, err)
	require.Empty(t, gone)
}

// TestWikiHybridFallbackWhenEmbedUnavailable 验证嵌入模型不可用时回退关键字且不返回错误。
func TestWikiHybridFallbackWhenEmbedUnavailable(t *testing.T) {
	ctx, svc, _ := setupWikiHybridService(t)
	page := newHybridPage("kb-1", "p-fb", "concept/pricing", "产品定价", "套餐与价格说明",
		"基础版与专业版价格说明", time.Now())
	_, err := svc.CreatePage(ctx, page)
	require.NoError(t, err)

	svc.modelService = &wikiHybridFakeModels{embedder: wikiHybridFailingEmbedder{}}
	fallback, err := svc.SearchPagesAcrossHybrid(ctx, []string{"kb-1"}, "定价", 5, true)
	require.NoError(t, err)
	require.NotEmpty(t, fallback)
	require.Equal(t, "p-fb", fallback[0].ID)
	require.Equal(t, "keyword", fallback[0].SearchMatch)

	svc.modelService = nil
	semanticMiss, err := svc.SearchPagesAcrossHybrid(ctx, []string{"kb-1"}, "成本", 5, true)
	require.NoError(t, err)
	require.Empty(t, semanticMiss)
}

// TestWikiHybridSearchEvaluationSetRecall 记录关键字与混合检索在固定评测集上的召回对比。
func TestWikiHybridSearchEvaluationSetRecall(t *testing.T) {
	ctx, svc, _ := setupWikiHybridService(t)
	now := time.Now()
	fixtures := []*types.WikiPage{
		newHybridPage("kb-1", "p-eval-price", "concept/pricing", "产品定价", "套餐与价格说明",
			"基础版与专业版价格说明", now),
		newHybridPage("kb-1", "p-eval-support", "concept/support", "售后服务", "故障处理与维修",
			"故障排查与维修流程", now),
		newHybridPage("kb-1", "p-eval-other", "concept/other", "公司简介", "企业概况",
			"公司发展历程与愿景", now),
	}
	for _, page := range fixtures {
		_, err := svc.CreatePage(ctx, page)
		require.NoError(t, err)
	}
	cases := []struct {
		query    string
		expected string
	}{
		{"定价", "p-eval-price"},
		{"成本", "p-eval-price"},
		{"故障", "p-eval-support"},
		{"售后", "p-eval-support"},
	}
	keywordHits, hybridHits := 0, 0
	for _, tc := range cases {
		keyword, err := svc.SearchPagesAcrossHybrid(ctx, []string{"kb-1"}, tc.query, 5, false)
		require.NoError(t, err)
		if len(keyword) > 0 && keyword[0].ID == tc.expected {
			keywordHits++
		}
		hybrid, err := svc.SearchPagesAcrossHybrid(ctx, []string{"kb-1"}, tc.query, 5, true)
		require.NoError(t, err)
		if len(hybrid) > 0 && hybrid[0].ID == tc.expected {
			hybridHits++
		}
	}
	t.Logf("wiki search eval: keyword=%d/%d hybrid=%d/%d", keywordHits, len(cases), hybridHits, len(cases))
	require.GreaterOrEqual(t, hybridHits, keywordHits)
	require.Greater(t, hybridHits, 0)
}
