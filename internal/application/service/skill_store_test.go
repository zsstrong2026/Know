package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	apperrors "github.com/Tencent/WeKnora/internal/errors"
)

func newSkillStoreTestService(t *testing.T, handler http.HandlerFunc) *TenantSkillService {
	t.Helper()
	allowLoopbackSkillFetch(t)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &TenantSkillService{sourceHTTP: server.Client(), skillStoreBase: server.URL}
}

func TestSearchSkillHubStoreMapsListingAndQuery(t *testing.T) {
	svc := newSkillStoreTestService(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/skills", r.URL.Path)
		q := r.URL.Query()
		require.Equal(t, "2", q.Get("page"))
		require.Equal(t, "10", q.Get("pageSize"))
		require.Equal(t, "downloads", q.Get("sortBy"))
		require.Equal(t, "asc", q.Get("order"))
		require.Equal(t, "pdf", q.Get("keyword"))
		require.Equal(t, "office-efficiency", q.Get("category"))
		require.Equal(t, skillSourceUserAgent, r.Header.Get("User-Agent"))
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{
				"total": 2,
				"skills": []map[string]any{
					{
						"slug": "pdf-tools", "name": "PDF 工具", "description": "PDF tools",
						"description_zh": "PDF 工具中文", "ownerName": "alice",
						"category": "office-efficiency", "version": "1.2.0",
						"iconUrl":   "https://example.com/icon.png",
						"downloads": 1200, "stars": 34,
						"namespace": map[string]any{"handle": "alice", "displayName": "Alice"},
					},
					{
						"slug": "no-owner", "name": "No Owner",
						"namespace": map[string]any{"handle": "bob", "displayName": "Bob"},
					},
				},
			},
		})
	})

	page, err := svc.SearchSkillHubStore(t.Context(), SkillStoreQuery{
		Keyword: "pdf", Category: "office-efficiency", SortBy: "downloads", Order: "asc", Page: 2, PageSize: 10,
	})
	require.NoError(t, err)
	require.Equal(t, int64(2), page.Total)
	require.Equal(t, 2, page.Page)
	require.Equal(t, 10, page.PageSize)
	require.Len(t, page.Items, 2)

	first := page.Items[0]
	require.Equal(t, "pdf-tools", first.Slug)
	require.Equal(t, "alice", first.Namespace)
	require.Equal(t, "PDF 工具", first.Name)
	require.Equal(t, "PDF 工具中文", first.Description)
	require.Equal(t, "alice", first.Owner)
	require.Equal(t, "office-efficiency", first.Category)
	require.Equal(t, "1.2.0", first.Version)
	require.Equal(t, "https://example.com/icon.png", first.IconURL)
	require.Equal(t, int64(1200), first.Downloads)
	require.Equal(t, int64(34), first.Stars)

	second := page.Items[1]
	require.Equal(t, "bob", second.Namespace)
	require.Equal(t, "Bob", second.Owner)
}

func TestSearchSkillHubStoreClampsPagingAndSort(t *testing.T) {
	svc := newSkillStoreTestService(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		require.Equal(t, "1", q.Get("page"))
		require.Equal(t, "50", q.Get("pageSize"))
		require.Equal(t, "stars", q.Get("sortBy"))
		require.Equal(t, "desc", q.Get("order"))
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": 0,
			"data": map[string]any{"skills": []any{}, "total": 0},
		})
	})

	page, err := svc.SearchSkillHubStore(t.Context(), SkillStoreQuery{
		Page: 0, PageSize: 500, SortBy: "weird", Order: "sideways",
	})
	require.NoError(t, err)
	require.Equal(t, 1, page.Page)
	require.Equal(t, 50, page.PageSize)
	require.Empty(t, page.Items)
}

func TestSearchSkillHubStoreRejectsUpstreamErrors(t *testing.T) {
	t.Run("http status", func(t *testing.T) {
		svc := newSkillStoreTestService(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		})
		_, err := svc.SearchSkillHubStore(t.Context(), SkillStoreQuery{})
		require.Error(t, err)
		appErr, ok := apperrors.IsAppError(err)
		require.True(t, ok)
		require.Equal(t, http.StatusServiceUnavailable, appErr.HTTPCode)
	})

	t.Run("non-zero code", func(t *testing.T) {
		svc := newSkillStoreTestService(t, func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"code": 500, "message": "boom"})
		})
		_, err := svc.SearchSkillHubStore(t.Context(), SkillStoreQuery{})
		require.Error(t, err)
		_, ok := apperrors.IsAppError(err)
		require.True(t, ok)
	})

	t.Run("invalid json", func(t *testing.T) {
		svc := newSkillStoreTestService(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("<html>not json</html>"))
		})
		_, err := svc.SearchSkillHubStore(t.Context(), SkillStoreQuery{})
		require.Error(t, err)
		_, ok := apperrors.IsAppError(err)
		require.True(t, ok)
	})
}

func TestListSkillHubStoreCategoriesFiltersInactive(t *testing.T) {
	svc := newSkillStoreTestService(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/v1/categories", r.URL.Path)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"count": 3,
			"items": []map[string]any{
				{"key": "ai-agent", "name": "AI Agent", "active": true},
				{"key": "retired", "name": "Retired", "active": false},
				{"key": "", "name": "No key", "active": true},
			},
		})
	})

	categories, err := svc.ListSkillHubStoreCategories(t.Context())
	require.NoError(t, err)
	require.Equal(t, []SkillStoreCategory{{Key: "ai-agent", Name: "AI Agent"}}, categories)
}

func TestSkillHubStoreDownloadURLPreservesNamespace(t *testing.T) {
	raw := skillHubStoreDownloadURL("find-skills", "indiv-guipi")
	src, err := parseSkillSource(raw)
	require.NoError(t, err)
	require.Equal(t, skillSourceDirect, src.Kind)
	require.Equal(t,
		"https://api.skillhub.cn/api/v1/download?namespace=indiv-guipi&slug=find-skills",
		src.DirectURL)
}
