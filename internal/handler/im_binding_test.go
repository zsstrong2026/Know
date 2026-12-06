package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// fakeIMBindingService is a hand-rolled imBindingService: the handler only
// depends on the narrow interface, so no real BindingService (and no
// repository/member/user wiring) is needed here.
type fakeIMBindingService struct {
	genCode func(ctx context.Context, tenantID uint64, userID string) (string, time.Time, error)
	unbind  func(ctx context.Context, tenantID uint64, userID string) (int64, error)
	list    func(ctx context.Context, tenantID uint64, userID string) ([]*types.IMUserBinding, error)
}

func (f *fakeIMBindingService) GenerateCode(
	ctx context.Context, tenantID uint64, userID string,
) (string, time.Time, error) {
	if f.genCode == nil {
		return "", time.Time{}, errors.New("unexpected GenerateCode call")
	}
	return f.genCode(ctx, tenantID, userID)
}

func (f *fakeIMBindingService) UnbindByUser(
	ctx context.Context, tenantID uint64, userID string,
) (int64, error) {
	if f.unbind == nil {
		return 0, errors.New("unexpected UnbindByUser call")
	}
	return f.unbind(ctx, tenantID, userID)
}

func (f *fakeIMBindingService) ListActiveByUser(
	ctx context.Context, tenantID uint64, userID string,
) ([]*types.IMUserBinding, error) {
	if f.list == nil {
		return nil, errors.New("unexpected ListActiveByUser call")
	}
	return f.list(ctx, tenantID, userID)
}

// newIMBindingTestRouter mounts the handler behind a middleware that injects
// the caller identity the auth stack would normally provide. Unlike the real
// middleware it writes only the values the handler reads; passing
// tenantID == 0 / userID == "" simulates a missing identity.
func newIMBindingTestRouter(svc imBindingService, tenantID uint64, userID string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	// ErrorHandler turns c.Error(apperrors…) into the canonical envelope; the
	// handler relies on it for 500 responses (mirrors production wiring).
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		if tenantID != 0 {
			c.Set(types.TenantIDContextKey.String(), tenantID)
			c.Request = c.Request.WithContext(
				context.WithValue(c.Request.Context(), types.TenantIDContextKey, tenantID))
		}
		if userID != "" {
			c.Set(types.UserIDContextKey.String(), userID)
		}
		c.Next()
	})
	h := &IMBindingHandler{svc: svc}
	r.GET("/user/im-binding", h.List)
	r.POST("/user/im-binding/code", h.GenerateCode)
	r.DELETE("/user/im-binding", h.Unbind)
	return r
}

func TestIMBinding_GenerateCode_UnauthorizedWithoutTenant(t *testing.T) {
	called := false
	svc := &fakeIMBindingService{genCode: func(_ context.Context, _ uint64, _ string) (string, time.Time, error) {
		called = true
		return "123456", time.Now(), nil
	}}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/user/im-binding/code", nil)
	// tenant 0 => the middleware attaches nothing => handler must 401.
	newIMBindingTestRouter(svc, 0, "user-1").ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d body=%s", w.Code, w.Body.String())
	}
	if called {
		t.Fatal("service must not be called without a tenant")
	}
}

func TestIMBinding_GenerateCode_UnauthorizedWithoutUser(t *testing.T) {
	svc := &fakeIMBindingService{genCode: func(_ context.Context, _ uint64, _ string) (string, time.Time, error) {
		t.Fatal("service must not be called without a user")
		return "", time.Time{}, nil
	}}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/user/im-binding/code", nil)
	newIMBindingTestRouter(svc, 42, "").ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d body=%s", w.Code, w.Body.String())
	}
}

func TestIMBinding_GenerateCode_Success(t *testing.T) {
	exp := time.Now().Add(10 * time.Minute).UTC().Truncate(time.Second)
	svc := &fakeIMBindingService{genCode: func(_ context.Context, tenantID uint64, userID string) (string, time.Time, error) {
		if tenantID != 42 {
			t.Fatalf("expected tenant 42, got %d", tenantID)
		}
		if userID != "user-1" {
			t.Fatalf("expected user-1, got %q", userID)
		}
		return "654321", exp, nil
	}}

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/user/im-binding/code", nil)
	newIMBindingTestRouter(svc, 42, "user-1").ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", w.Code, w.Body.String())
	}
	var got struct {
		Code      string    `json:"code"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Code != "654321" {
		t.Fatalf("expected code 654321, got %q", got.Code)
	}
	if !got.ExpiresAt.Equal(exp) {
		t.Fatalf("expected expires_at %v, got %v", exp, got.ExpiresAt)
	}
}

func TestIMBinding_GenerateCode_ServiceErrorIs500(t *testing.T) {
	svc := &fakeIMBindingService{genCode: func(_ context.Context, _ uint64, _ string) (string, time.Time, error) {
		return "", time.Time{}, errors.New("binding: tenant and user required")
	}}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/user/im-binding/code", nil)
	newIMBindingTestRouter(svc, 42, "user-1").ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d body=%s", w.Code, w.Body.String())
	}
}

func TestIMBinding_List_UnauthorizedWithoutTenant(t *testing.T) {
	svc := &fakeIMBindingService{list: func(_ context.Context, _ uint64, _ string) ([]*types.IMUserBinding, error) {
		t.Fatal("service must not be called without a tenant")
		return nil, nil
	}}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/user/im-binding", nil)
	newIMBindingTestRouter(svc, 0, "user-1").ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d body=%s", w.Code, w.Body.String())
	}
}

func TestIMBinding_List_EmptyIsEmptyArray(t *testing.T) {
	svc := &fakeIMBindingService{list: func(_ context.Context, tenantID uint64, userID string) ([]*types.IMUserBinding, error) {
		if tenantID != 42 || userID != "user-1" {
			t.Fatalf("unexpected scope tenant=%d user=%q", tenantID, userID)
		}
		return nil, nil
	}}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/user/im-binding", nil)
	newIMBindingTestRouter(svc, 42, "user-1").ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", w.Code, w.Body.String())
	}
	var got struct {
		Bindings []struct {
			Platform string    `json:"platform"`
			IMUserID string    `json:"im_user_id"`
			BoundAt  time.Time `json:"bound_at"`
		} `json:"bindings"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Bindings == nil {
		t.Fatalf("expected [] not null, body=%s", w.Body.String())
	}
	if len(got.Bindings) != 0 {
		t.Fatalf("expected 0 bindings, got %d", len(got.Bindings))
	}
}

func TestIMBinding_List_ReturnsOwnActiveBindings(t *testing.T) {
	boundAt := time.Now().UTC().Truncate(time.Second)
	svc := &fakeIMBindingService{list: func(_ context.Context, tenantID uint64, userID string) ([]*types.IMUserBinding, error) {
		if tenantID != 42 || userID != "user-1" {
			t.Fatalf("unexpected scope tenant=%d user=%q", tenantID, userID)
		}
		return []*types.IMUserBinding{{
			ID: "b1", TenantID: 42, Platform: "wechat", IMUserID: "wx-1",
			UserID: "user-1", Status: types.IMBindingStatusActive, BoundAt: boundAt,
		}}, nil
	}}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/user/im-binding", nil)
	newIMBindingTestRouter(svc, 42, "user-1").ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", w.Code, w.Body.String())
	}
	var got struct {
		Bindings []struct {
			Platform string    `json:"platform"`
			IMUserID string    `json:"im_user_id"`
			BoundAt  time.Time `json:"bound_at"`
		} `json:"bindings"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(got.Bindings) != 1 {
		t.Fatalf("expected 1 binding, got %d", len(got.Bindings))
	}
	b := got.Bindings[0]
	if b.Platform != "wechat" || b.IMUserID != "wx-1" {
		t.Fatalf("unexpected binding %+v", b)
	}
	if !b.BoundAt.Equal(boundAt) {
		t.Fatalf("expected bound_at %v, got %v", boundAt, b.BoundAt)
	}
	// The caller's own id/user_id are intentionally not exposed.
	if strings.Contains(w.Body.String(), "user-1") {
		t.Fatalf("response must not leak user_id, body=%s", w.Body.String())
	}
}

func TestIMBinding_List_ServiceErrorIs500(t *testing.T) {
	svc := &fakeIMBindingService{list: func(_ context.Context, _ uint64, _ string) ([]*types.IMUserBinding, error) {
		return nil, errors.New("db down")
	}}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/user/im-binding", nil)
	newIMBindingTestRouter(svc, 42, "user-1").ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d body=%s", w.Code, w.Body.String())
	}
}

func TestIMBinding_Unbind_ReturnsRevokedCount(t *testing.T) {
	svc := &fakeIMBindingService{unbind: func(_ context.Context, tenantID uint64, userID string) (int64, error) {
		if tenantID != 42 {
			t.Fatalf("expected tenant 42, got %d", tenantID)
		}
		if userID != "user-1" {
			t.Fatalf("expected user-1, got %q", userID)
		}
		return 3, nil
	}}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/user/im-binding", nil)
	newIMBindingTestRouter(svc, 42, "user-1").ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d body=%s", w.Code, w.Body.String())
	}
	var got struct {
		Revoked int64 `json:"revoked"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Revoked != 3 {
		t.Fatalf("expected revoked=3, got %d", got.Revoked)
	}
}

func TestIMBinding_Unbind_UnauthorizedWithoutTenant(t *testing.T) {
	svc := &fakeIMBindingService{unbind: func(_ context.Context, _ uint64, _ string) (int64, error) {
		t.Fatal("service must not be called without a tenant")
		return 0, nil
	}}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/user/im-binding", nil)
	newIMBindingTestRouter(svc, 0, "user-1").ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d body=%s", w.Code, w.Body.String())
	}
}
