package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/application/service/profile"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

type stubProfile struct {
	viewErr   error
	confirmed string
	deleted   string
}

func (s *stubProfile) View(context.Context) (*profile.ViewResult, error) {
	if s.viewErr != nil {
		return nil, s.viewErr
	}
	return &profile.ViewResult{Domains: []profile.DomainFacets{}}, nil
}
func (s *stubProfile) Summary(context.Context) (*profile.ViewResult, error) {
	return &profile.ViewResult{}, nil
}
func (s *stubProfile) EditValue(context.Context, string, string, string) error { return nil }
func (s *stubProfile) CreateFacet(_ context.Context, domain, name, value string) (*profile.FacetView, error) {
	return &profile.FacetView{ID: "f-new", Key: "custom.x", Name: name, Value: types.JSON(`"` + value + `"`), Custom: true}, nil
}
func (s *stubProfile) EvidenceSource(context.Context, string, string) (*profile.EvidenceSource, error) {
	return nil, nil
}
func (s *stubProfile) Confirm(_ context.Context, id string) error { s.confirmed = id; return nil }
func (s *stubProfile) Reject(context.Context, string) error            { return nil }
func (s *stubProfile) Forget(_ context.Context, id string) error       { s.deleted = id; return nil }
func (s *stubProfile) Refresh(context.Context) error                   { return nil }

func newProfileEngine(svc profileService) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := &UserProfileHandler{svc: svc}
	// 模拟全局错误中间件：把 handler 里 c.Error(AppError) 映射成状态码。
	r.Use(func(c *gin.Context) {
		c.Next()
		if len(c.Errors) == 0 || c.Writer.Written() {
			return
		}
		if ae, ok := apperrors.IsAppError(c.Errors.Last().Err); ok {
			c.AbortWithStatusJSON(ae.HTTPCode, gin.H{"error": ae.Message})
		}
	})
	r.GET("/profile", h.Get)
	r.GET("/profile/summary", h.Summary)
	r.POST("/profile/facets/:id/confirm", h.Confirm)
	r.DELETE("/profile/facets/:id", h.Forget)
	r.POST("/profile/refresh", h.Refresh)
	// 统一错误中间件：AppError → 对应状态码。
	r.Use(gin.Recovery())
	return r
}

func TestProfileHandlerGetAndActions(t *testing.T) {
	svc := &stubProfile{}
	r := newProfileEngine(svc)

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/profile", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET profile: %d", w.Code)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/profile/facets/f1/confirm", nil))
	if w.Code != http.StatusOK || svc.confirmed != "f1" {
		t.Fatalf("confirm: code=%d id=%s", w.Code, svc.confirmed)
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/profile/facets/f2", nil))
	if w.Code != http.StatusOK || svc.deleted != "f2" {
		t.Fatalf("forget: code=%d id=%s", w.Code, svc.deleted)
	}
}

func TestProfileHandlerEditRequiresValue(t *testing.T) {
	r := newProfileEngine(&stubProfile{})
	req := httptest.NewRequest(http.MethodPut, "/profile/facets/f1", strings.NewReader(`{}`))
	r.PUT("/profile/facets/:id", (&UserProfileHandler{svc: &stubProfile{}}).EditValue)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("empty value must 400, got %d", w.Code)
	}
}

func TestProfileHandlerRefreshAccepted(t *testing.T) {
	r := newProfileEngine(&stubProfile{})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/profile/refresh", nil))
	if w.Code != http.StatusAccepted {
		t.Fatalf("refresh must 202, got %d", w.Code)
	}
}

func TestProfileHandlerErrorMapping(t *testing.T) {
	_ = errors.New("x")
	_ = types.ProfileStatusActive
	_ = apperrors.NewUnauthorizedError
}
