package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/application/service"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
)

func TestSearchStorePassesQueryAndReturnsPage(t *testing.T) {
	catalog := &fakeSkillCatalog{storePage: &service.SkillStorePage{
		Items: []service.SkillStoreItem{{
			Slug: "pdf-tools", Namespace: "user_1", Name: "PDF 工具", Downloads: 12,
		}},
		Total: 1, Page: 2, PageSize: 10,
	}}
	router := newCatalogRouter(NewSkillHandler(&fakeUsableSkillLister{}, catalog, nil))

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet,
		"/skills/store/skills?keyword=pdf&category=office-efficiency&sort_by=downloads&order=asc&page=2&page_size=10", nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "pdf", catalog.storeQuery.Keyword)
	require.Equal(t, "office-efficiency", catalog.storeQuery.Category)
	require.Equal(t, "downloads", catalog.storeQuery.SortBy)
	require.Equal(t, "asc", catalog.storeQuery.Order)
	require.Equal(t, 2, catalog.storeQuery.Page)
	require.Equal(t, 10, catalog.storeQuery.PageSize)

	var body struct {
		Success bool
		Data    service.SkillStorePage
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.True(t, body.Success)
	require.Len(t, body.Data.Items, 1)
	require.Equal(t, "user_1", body.Data.Items[0].Namespace)
}

func TestSearchStoreFallsBackOnInvalidPageParams(t *testing.T) {
	catalog := &fakeSkillCatalog{storePage: &service.SkillStorePage{}}
	router := newCatalogRouter(NewSkillHandler(&fakeUsableSkillLister{}, catalog, nil))

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/skills/store/skills?page=abc&page_size=0", nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, 1, catalog.storeQuery.Page)
	require.Equal(t, 20, catalog.storeQuery.PageSize)
}

func TestListStoreCategories(t *testing.T) {
	catalog := &fakeSkillCatalog{storeCats: []service.SkillStoreCategory{
		{Key: "ai-agent", Name: "AI Agent"},
		{Key: "office-efficiency", Name: "办公效率"},
	}}
	router := newCatalogRouter(NewSkillHandler(&fakeUsableSkillLister{}, catalog, nil))

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/skills/store/categories", nil))
	require.Equal(t, http.StatusOK, w.Code)

	var body struct {
		Success bool
		Data    []service.SkillStoreCategory
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.True(t, body.Success)
	require.Len(t, body.Data, 2)
	require.Equal(t, "ai-agent", body.Data[0].Key)
}

func TestRegisterStoreSkill(t *testing.T) {
	catalog := &fakeSkillCatalog{registerID: "cat-store-1"}
	router := newCatalogRouter(NewSkillHandler(&fakeUsableSkillLister{}, catalog, nil))

	payload, err := json.Marshal(map[string]any{
		"slug": "find-skills", "namespace": "indiv-guipi", "overwrite": true,
	})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/skills/store/register", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusCreated, w.Code)
	require.Equal(t, "find-skills", catalog.storeSlug)
	require.Equal(t, "indiv-guipi", catalog.storeNS)
	require.True(t, catalog.storeOver)

	var body struct {
		Success bool
		Data    struct {
			ID string `json:"id"`
		}
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.True(t, body.Success)
	require.Equal(t, "cat-store-1", body.Data.ID)
}

func TestRegisterStoreSkillRejectsMissingSlug(t *testing.T) {
	catalog := &fakeSkillCatalog{registerID: "cat-store-1"}
	router := newCatalogRouter(NewSkillHandler(&fakeUsableSkillLister{}, catalog, nil))

	req := httptest.NewRequest(http.MethodPost, "/skills/store/register", bytes.NewReader([]byte(`{"namespace":"x"}`)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusBadRequest, w.Code)
	require.Empty(t, catalog.storeSlug)
}

func TestRegisterStoreSkillReturnsConflictForExistingName(t *testing.T) {
	catalog := &fakeSkillCatalog{storeErr: apperrors.NewConflictError("skill \"pdf\" already exists in the catalog")}
	router := newCatalogRouter(NewSkillHandler(&fakeUsableSkillLister{}, catalog, nil))

	req := httptest.NewRequest(http.MethodPost, "/skills/store/register",
		bytes.NewReader([]byte(`{"slug":"pdf-tools","namespace":"alice"}`)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, http.StatusConflict, w.Code)
	require.False(t, catalog.storeOver)
}

func TestStoreUnavailableReturnsServiceUnavailable(t *testing.T) {
	catalog := &fakeSkillCatalog{storeErr: apperrors.NewServiceUnavailableError("skill store is unavailable")}
	router := newCatalogRouter(NewSkillHandler(&fakeUsableSkillLister{}, catalog, nil))

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/skills/store/skills", nil))
	require.Equal(t, http.StatusServiceUnavailable, w.Code)
}
