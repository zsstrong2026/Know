package mcpserver

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type stubWebSearchProviderRepo struct {
	interfaces.WebSearchProviderRepository
	provider *types.WebSearchProviderEntity
	err      error
}

func (r stubWebSearchProviderRepo) GetDefault(_ context.Context, _ uint64) (*types.WebSearchProviderEntity, error) {
	return r.provider, r.err
}

type stubWebClient struct {
	results []*types.WebSearchResult
	err     error
	req     types.WebSearchRequest
}

func (c *stubWebClient) Search(_ context.Context, req types.WebSearchRequest) ([]*types.WebSearchResult, error) {
	c.req = req
	return c.results, c.err
}

func (c *stubWebClient) Fetch(context.Context, string) (*types.WebPage, error) {
	return nil, errors.New("not implemented")
}

func (c *stubWebClient) Capabilities() types.WebSearchCapabilities { return types.WebSearchCapabilities{} }

type stubWebSearchService struct {
	client interfaces.WebClient
	err    error
}

func (s stubWebSearchService) Resolve(context.Context, string) (interfaces.WebClient, error) {
	return s.client, s.err
}

func TestWebSearchToolReturnsFormattedResults(t *testing.T) {
	published := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	client := &stubWebClient{results: []*types.WebSearchResult{{
		Title: "示例结果", URL: "https://example.com/a", Snippet: "一段摘要", PublishedAt: &published,
	}}}
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	srv.RegisterWebSearchTools(WebSearchToolDeps{
		Service:   stubWebSearchService{client: client},
		Providers: stubWebSearchProviderRepo{provider: &types.WebSearchProviderEntity{ID: "p1", Provider: "keenable"}},
	})
	ep := &types.MCPEndpoint{
		ID: "ep-1", TenantID: 1, Enabled: true, RateLimitPerMinute: 100,
		Tools: types.StringArray{types.MCPEndpointToolWebSearch},
	}
	res, err := srv.handleWebSearch(ctxWithEndpoint(ep), toolReq(map[string]any{"query": "人工智能", "count": 3}))
	require.NoError(t, err)
	require.False(t, res.IsError)
	text := textOf(res)
	require.Contains(t, text, "示例结果")
	require.Contains(t, text, "https://example.com/a")
	require.Contains(t, text, "一段摘要")
	require.Equal(t, "人工智能", client.req.Query)
	require.Equal(t, 3, client.req.MaxResults)
}

func TestWebSearchToolErrorsAreClear(t *testing.T) {
	srv := NewServer(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil)
	ep := &types.MCPEndpoint{ID: "ep-1", TenantID: 1, Enabled: true, Tools: types.StringArray{types.MCPEndpointToolWebSearch}}
	ctx := ctxWithEndpoint(ep)

	// 未注入依赖
	res, err := srv.handleWebSearch(ctx, toolReq(map[string]any{"query": "q"}))
	require.NoError(t, err)
	require.True(t, res.IsError)
	require.Contains(t, textOf(res), "not available")

	// 缺少必填 query
	srv.RegisterWebSearchTools(WebSearchToolDeps{
		Service:   stubWebSearchService{client: &stubWebClient{}},
		Providers: stubWebSearchProviderRepo{provider: &types.WebSearchProviderEntity{ID: "p1"}},
	})
	res, err = srv.handleWebSearch(ctx, toolReq(map[string]any{}))
	require.NoError(t, err)
	require.True(t, res.IsError)
	require.Contains(t, strings.ToLower(textOf(res)), "query is required")

	// 未配置默认服务商
	srv.RegisterWebSearchTools(WebSearchToolDeps{
		Service:   stubWebSearchService{client: &stubWebClient{}},
		Providers: stubWebSearchProviderRepo{},
	})
	res, err = srv.handleWebSearch(ctx, toolReq(map[string]any{"query": "q"}))
	require.NoError(t, err)
	require.True(t, res.IsError)
	require.Contains(t, textOf(res), "no default web search provider")

	// 搜索调用失败
	srv.RegisterWebSearchTools(WebSearchToolDeps{
		Service:   stubWebSearchService{client: &stubWebClient{err: errors.New("upstream down")}},
		Providers: stubWebSearchProviderRepo{provider: &types.WebSearchProviderEntity{ID: "p1"}},
	})
	res, err = srv.handleWebSearch(ctx, toolReq(map[string]any{"query": "q"}))
	require.NoError(t, err)
	require.True(t, res.IsError)
	require.Contains(t, textOf(res), "upstream down")
}
