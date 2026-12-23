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

func setupWikiHybridService(t *testing.T) (context.Context, *wikiPageService, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&types.WikiFolder{}, &types.WikiPage{}, &types.WikiPageRevision{}))
	repo := repository.NewWikiPageRepository(db)
	kb := &types.KnowledgeBase{
		ID: "kb-1", TenantID: 1, EmbeddingModelID: "emb-1",
		IndexingStrategy: types.IndexingStrategy{WikiEnabled: true},
	}
	svc := NewWikiPageService(repo, nil, &wikiSearchKBService{byID: map[string]*types.KnowledgeBase{"kb-1": kb}}, nil, nil, nil).(*wikiPageService)
	svc.modelService = &wikiHybridFakeModels{embedder: wikiHybridFakeEmbedder{}}
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	ctx = types.WithCaller(ctx, types.Caller{TenantID: 1, UserID: "u1"})
	return ctx, svc, db
}

func TestWikiHybridSearchSemanticRecallAndFallback(t *testing.T) {
	ctx, svc, db := setupWikiHybridService(t)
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
	require.NoError(t, db.Create(&pages).Error)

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
