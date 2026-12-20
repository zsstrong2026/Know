package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/common"
	apperrors "github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
)

const (
	// skillHubStoreOrigin is SkillHub.cn's public JSON API. The website is an
	// SPA and its API sends no CORS headers, so the console reads the store
	// through this backend proxy instead of calling the host from the browser.
	skillHubStoreOrigin       = "https://api.skillhub.cn"
	skillStoreRequestTimeout  = 20 * time.Second
	skillStoreMaxResponseSize = 2 << 20
	skillStoreDefaultPageSize = 20
	skillStoreMaxPageSize     = 50
	skillStoreMaxKeywordBytes = 100
)

// SkillStoreQuery is one SkillHub store search requested by the console.
type SkillStoreQuery struct {
	Keyword  string
	Category string
	SortBy   string
	Order    string
	Page     int
	PageSize int
}

// SkillStoreItem is one SkillHub listing normalized for the console.
type SkillStoreItem struct {
	Slug        string `json:"slug"`
	Namespace   string `json:"namespace"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Owner       string `json:"owner"`
	Category    string `json:"category"`
	Version     string `json:"version"`
	IconURL     string `json:"icon_url"`
	Downloads   int64  `json:"downloads"`
	Stars       int64  `json:"stars"`
}

// SkillStorePage is one page of store listings.
type SkillStorePage struct {
	Items    []SkillStoreItem `json:"items"`
	Total    int64            `json:"total"`
	Page     int              `json:"page"`
	PageSize int              `json:"page_size"`
}

// SkillStoreCategory is one store category.
type SkillStoreCategory struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

type skillHubStoreListPayload struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Total  int64 `json:"total"`
		Skills []struct {
			Slug          string `json:"slug"`
			Name          string `json:"name"`
			Description   string `json:"description"`
			DescriptionZh string `json:"description_zh"`
			OwnerName     string `json:"ownerName"`
			Category      string `json:"category"`
			Version       string `json:"version"`
			IconURL       string `json:"iconUrl"`
			Downloads     int64  `json:"downloads"`
			Stars         int64  `json:"stars"`
			Namespace     struct {
				Handle      string `json:"handle"`
				DisplayName string `json:"displayName"`
			} `json:"namespace"`
		} `json:"skills"`
	} `json:"data"`
}

type skillHubStoreCategoriesPayload struct {
	Items []struct {
		Key    string `json:"key"`
		Name   string `json:"name"`
		Active bool   `json:"active"`
	} `json:"items"`
}

// skillStoreBaseURL resolves the store API origin. Tests override it with an
// httptest server; deployments use SkillHub.cn.
func (s *TenantSkillService) skillStoreBaseURL() string {
	if base := strings.TrimSpace(s.skillStoreBase); base != "" {
		return strings.TrimRight(base, "/")
	}
	return skillHubStoreOrigin
}

// SearchSkillHubStore proxies one store listing request. Page and page size are
// clamped here so callers cannot ask the upstream for an unbounded page.
func (s *TenantSkillService) SearchSkillHubStore(
	ctx context.Context, query SkillStoreQuery,
) (*SkillStorePage, error) {
	page := query.Page
	if page < 1 {
		page = 1
	}
	pageSize := query.PageSize
	if pageSize < 1 {
		pageSize = skillStoreDefaultPageSize
	}
	if pageSize > skillStoreMaxPageSize {
		pageSize = skillStoreMaxPageSize
	}
	order := strings.ToLower(strings.TrimSpace(query.Order))
	if order != "asc" {
		order = "desc"
	}

	params := url.Values{}
	params.Set("page", strconv.Itoa(page))
	params.Set("pageSize", strconv.Itoa(pageSize))
	params.Set("sortBy", normalizeSkillStoreSort(query.SortBy))
	params.Set("order", order)
	if keyword := strings.TrimSpace(query.Keyword); keyword != "" {
		params.Set("keyword", common.TruncateUTF8Bytes(keyword, skillStoreMaxKeywordBytes))
	}
	if category := strings.TrimSpace(query.Category); category != "" {
		params.Set("category", category)
	}

	body, err := s.getSkillStoreJSON(ctx, "/api/skills?"+params.Encode())
	if err != nil {
		return nil, err
	}
	var payload skillHubStoreListPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		logger.Warnf(ctx, "[skill-store] decode listing failed: %v", err)
		return nil, apperrors.NewServiceUnavailableError("skill store is unavailable")
	}
	if payload.Code != 0 {
		logger.Warnf(ctx, "[skill-store] listing rejected: code=%d message=%s",
			payload.Code, payload.Message)
		return nil, apperrors.NewServiceUnavailableError("skill store is unavailable")
	}

	items := make([]SkillStoreItem, 0, len(payload.Data.Skills))
	for _, row := range payload.Data.Skills {
		slug := strings.TrimSpace(row.Slug)
		if slug == "" {
			continue
		}
		// Prefer the Chinese description when SkillHub provides one; the plain
		// description is the upstream English text.
		description := strings.TrimSpace(row.DescriptionZh)
		if description == "" {
			description = strings.TrimSpace(row.Description)
		}
		owner := strings.TrimSpace(row.OwnerName)
		if owner == "" {
			owner = strings.TrimSpace(row.Namespace.DisplayName)
		}
		items = append(items, SkillStoreItem{
			Slug:        slug,
			Namespace:   strings.TrimSpace(row.Namespace.Handle),
			Name:        strings.TrimSpace(row.Name),
			Description: description,
			Owner:       owner,
			Category:    strings.TrimSpace(row.Category),
			Version:     strings.TrimSpace(row.Version),
			IconURL:     strings.TrimSpace(row.IconURL),
			Downloads:   row.Downloads,
			Stars:       row.Stars,
		})
	}
	return &SkillStorePage{
		Items:    items,
		Total:    payload.Data.Total,
		Page:     page,
		PageSize: pageSize,
	}, nil
}

// ListSkillHubStoreCategories proxies the store's category list, dropping
// inactive entries and categories without a key.
func (s *TenantSkillService) ListSkillHubStoreCategories(
	ctx context.Context,
) ([]SkillStoreCategory, error) {
	body, err := s.getSkillStoreJSON(ctx, "/api/v1/categories")
	if err != nil {
		return nil, err
	}
	var payload skillHubStoreCategoriesPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		logger.Warnf(ctx, "[skill-store] decode categories failed: %v", err)
		return nil, apperrors.NewServiceUnavailableError("skill store is unavailable")
	}
	out := make([]SkillStoreCategory, 0, len(payload.Items))
	for _, item := range payload.Items {
		key := strings.TrimSpace(item.Key)
		if key == "" || !item.Active {
			continue
		}
		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = key
		}
		out = append(out, SkillStoreCategory{Key: key, Name: name})
	}
	return out, nil
}

// RegisterCatalogFromSkillHub records a store skill in the workspace catalog.
// The archive is fetched through the same SSRF-safe pipeline as a pasted
// SkillHub URL; namespace disambiguates skills sharing a slug across publishers.
//
// Registering by name replaces the existing bundle, so a name already in the
// catalog is refused with a conflict unless overwrite is set. The check runs on
// the parsed bundle name, which is what the catalog upserts on.
func (s *TenantSkillService) RegisterCatalogFromSkillHub(
	ctx context.Context, tenantID uint64, slug, namespace string, overwrite bool,
) (*types.TenantSkillCatalogEntity, error) {
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil, fmt.Errorf("%w: skill slug is required", ErrSkillSourceInvalid)
	}
	bundle, archive, err := fetchNormalizedSkillBundle(
		ctx, skillHubStoreDownloadURL(slug, namespace), s.sourceHTTP)
	if err != nil {
		return nil, err
	}
	if !overwrite {
		existing, err := s.skills.GetCatalogByName(ctx, tenantID, bundle.Name)
		if err != nil {
			return nil, err
		}
		if existing != nil {
			return nil, apperrors.NewConflictError(fmt.Sprintf(
				"skill %q already exists in the catalog; confirm overwrite to replace it", bundle.Name))
		}
	}
	return s.upsertCatalogFromBundle(ctx, tenantID, bundle, archive, true)
}

// skillHubStoreDownloadURL builds the direct download URL for one store item.
// parseSkillSource treats api.skillhub.cn/api/v1/download as a direct archive
// source and preserves the namespace query parameter.
func skillHubStoreDownloadURL(slug, namespace string) string {
	u, err := url.Parse(skillHubCNAPIOrigin + "/api/v1/download")
	if err != nil {
		return skillHubCNAPIOrigin + "/api/v1/download"
	}
	q := u.Query()
	q.Set("slug", strings.TrimSpace(slug))
	if ns := strings.TrimSpace(namespace); ns != "" {
		q.Set("namespace", ns)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func normalizeSkillStoreSort(raw string) string {
	sortBy := strings.ToLower(strings.TrimSpace(raw))
	switch sortBy {
	case "stars", "downloads", "updated_at", "trending", "score":
		return sortBy
	default:
		return "stars"
	}
}

// getSkillStoreJSON performs one SSRF-validated store API read with its own
// timeout and response cap.
func (s *TenantSkillService) getSkillStoreJSON(
	ctx context.Context, pathAndQuery string,
) ([]byte, error) {
	target := s.skillStoreBaseURL() + pathAndQuery
	if err := secutils.ValidateURLForSSRF(target); err != nil {
		logger.Warnf(ctx, "[skill-store] rejected store URL: %v", err)
		return nil, apperrors.NewServiceUnavailableError("skill store is unavailable")
	}
	reqCtx, cancel := context.WithTimeout(ctx, skillStoreRequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, target, nil)
	if err != nil {
		return nil, apperrors.NewServiceUnavailableError("skill store is unavailable")
	}
	req.Header.Set("User-Agent", skillSourceUserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := skillSourceHTTPClient(s.sourceHTTP).Do(req)
	if err != nil {
		logger.Warnf(ctx, "[skill-store] request failed: %v", err)
		return nil, apperrors.NewServiceUnavailableError("skill store is unavailable")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		logger.Warnf(ctx, "[skill-store] store returned HTTP %d", resp.StatusCode)
		return nil, apperrors.NewServiceUnavailableError("skill store is unavailable")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, skillStoreMaxResponseSize+1))
	if err != nil || len(body) > skillStoreMaxResponseSize {
		logger.Warnf(ctx, "[skill-store] response unreadable or too large: %v", err)
		return nil, apperrors.NewServiceUnavailableError("skill store is unavailable")
	}
	return body, nil
}
