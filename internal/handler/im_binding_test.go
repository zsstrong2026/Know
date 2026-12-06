package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/gin-gonic/gin"
)

// fakeIMBindingService is a hand-rolled imBindingService: the handler only
// depends on the narrow interface, so no real BindingService (and no
// repository/member/user wiring) is needed here.
type fakeIMBindingService struct {
	genCode func(ctx context.Context, tenantID uint64, userID string) (string, time.Time, error)
	unbind  func(ctx context.Context, tenantID uint64, userID string) (int64, error)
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

// newIMBindingTestRouter mounts the handler behind a middleware that injects
// the caller identity the auth stack would normally provide. Unlike the real
// middleware it writes only the values the handler reads; passing
// tenantID == 0 / userID == "" simulates a missing identity.
func newIMBindingTestRouter(svc imBindingService, tenantID uint64, userID string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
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

func TestIMBinding_GenerateCode_ServiceErrorIs400(t *testing.T) {
	svc := &fakeIMBindingService{genCode: func(_ context.Context, _ uint64, _ string) (string, time.Time, error) {
		return "", time.Time{}, errors.New("binding: tenant and user required")
	}}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/user/im-binding/code", nil)
	newIMBindingTestRouter(svc, 42, "user-1").ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d body=%s", w.Code, w.Body.String())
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
