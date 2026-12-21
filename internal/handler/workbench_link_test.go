package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/service/workbench"
	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// resolveWorkbenchRepo 为解析接口测试提供最小仓储替身：只实现列表摘要与标题索引。
type resolveWorkbenchRepo struct {
	interfaces.WorkbenchRepository
	items    []*types.WorkbenchItem
	indexes  map[string]string
	listCall int
}

func (r *resolveWorkbenchRepo) ListActiveItemSummaries(
	_ context.Context, _ uint64, _ string, ids []string,
) ([]*types.WorkbenchItem, error) {
	r.listCall++
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	out := make([]*types.WorkbenchItem, 0, len(r.items))
	for _, item := range r.items {
		if want[item.ID] {
			out = append(out, item)
		}
	}
	return out, nil
}

func (r *resolveWorkbenchRepo) ListItemHeadingIndexes(
	_ context.Context, _ uint64, _ string, ids []string,
) (map[string]string, error) {
	out := make(map[string]string)
	for _, id := range ids {
		if raw, ok := r.indexes[id]; ok {
			out[id] = raw
		}
	}
	return out, nil
}

func newWorkbenchLinkHandlerEngine(repo interfaces.WorkbenchRepository) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		ctx := types.WithCaller(c.Request.Context(), types.Caller{
			TenantID: 1, UserID: "user-a", Role: types.TenantRoleOwner,
		})
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	h := NewWorkbenchItemHandler(workbench.NewService(repo))
	r.POST("/api/v1/workbench/links/resolve", h.ResolveLinks)
	return r
}

func TestWorkbenchResolveLinksHandler_ReturnsItemsAndAnchors(t *testing.T) {
	repo := &resolveWorkbenchRepo{
		items: []*types.WorkbenchItem{
			{ID: "item-a", Title: "设备规范", Kind: types.WorkbenchKindCanvas},
			{ID: "item-b", Title: "拓扑图", Kind: types.WorkbenchKindCanvas},
		},
		indexes: map[string]string{
			"item-b": `[{"id":"h-1","text":"告警阈值"}]`,
		},
	}
	engine := newWorkbenchLinkHandlerEngine(repo)

	body := `{"item_ids":["item-a","missing"],"anchors":[{"item_id":"item-b","anchor_id":"h-1"}],"include_headings_for":["item-b"]}`
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workbench/links/resolve", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	engine.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code, "body=%s", rec.Body.String())
	var resp struct {
		Success bool `json:"success"`
		Data    struct {
			Items   []types.ResolvedWorkbenchLinkItem `json:"items"`
			Anchors []types.ResolvedWorkbenchAnchor   `json:"anchors"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	assert.True(t, resp.Success)
	require.Len(t, resp.Data.Items, 3)
	assert.True(t, resp.Data.Items[0].Exists)
	assert.Equal(t, "设备规范", resp.Data.Items[0].Title)
	assert.False(t, resp.Data.Items[1].Exists)
	assert.Equal(t, "拓扑图", resp.Data.Items[2].Title)
	require.Len(t, resp.Data.Items[2].Headings, 1)
	require.Len(t, resp.Data.Anchors, 1)
	assert.True(t, resp.Data.Anchors[0].Exists)
	assert.Equal(t, "告警阈值", resp.Data.Anchors[0].Title)
}

func TestWorkbenchResolveLinksHandler_InvalidJSONReturns400(t *testing.T) {
	engine := newWorkbenchLinkHandlerEngine(&resolveWorkbenchRepo{})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/workbench/links/resolve", bytes.NewBufferString(`{bad`))
	req.Header.Set("Content-Type", "application/json")
	engine.ServeHTTP(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code, "body=%s", rec.Body.String())
}
