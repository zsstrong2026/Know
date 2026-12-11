package profile

import (
	"context"
	"sort"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

// LookupResult 是按域分组后的画像读取结果。
type LookupResult struct {
	Domains []DomainFacets `json:"domains"`
}

// DomainFacets 是某域的 facet 列表。
type DomainFacets struct {
	Domain string              `json:"domain"`
	Items  []FacetView         `json:"items"`
}

// FacetView 是读取给 UI / 工具的单条画像。
type FacetView struct {
	ID          string                  `json:"id"`
	Key         string                  `json:"key"`
	Name        string                  `json:"name"`
	Value       types.JSON              `json:"value"`
	Custom      bool                    `json:"custom,omitempty"` // 用户自建条目（可改名/改内容/删除）
	Confidence  float64                 `json:"confidence"`
	Status      string                  `json:"status"`
	Unconfirmed bool                    `json:"unconfirmed,omitempty"`
	Evidence    []types.ProfileEvidence `json:"evidence"`
	UpdatedFrom string                  `json:"updated_from"`
}

// Lookup 按域读取画像（domain 为空=全部），可选 query 做关键词过滤；不调模型。
func (s *Service) Lookup(ctx context.Context, tenantID uint64, ownerID, domain, query string) (*LookupResult, error) {
	if s == nil || s.deps.Repo == nil {
		return &LookupResult{}, nil
	}
	rows, err := s.deps.Repo.ListFacets(ctx, tenantID, ownerID, domain, "")
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))

	byDomain := map[string][]FacetView{}
	for _, r := range rows {
		spec, ok := types.LookupFacetSpec(r.Key)
		custom := types.IsCustomFacetKey(r.Key)
		if !ok && !custom {
			continue // 目录外的脏数据与自定义条目之外的行不展示
		}
		name := spec.Name
		if custom {
			name = r.Label
			if name == "" {
				name = "自定义" // 兼容 label 列上线前写入的脏数据
			}
		}
		view := FacetView{
			ID: r.ID, Key: r.Key, Name: name, Value: r.Value,
			Custom:     custom,
			Confidence: r.Confidence, Status: r.Status,
			Unconfirmed: r.Status == types.ProfileStatusPending,
			Evidence:    r.Evidence, UpdatedFrom: r.UpdatedFrom,
		}
		if q != "" && !facetMatches(view, q) {
			continue
		}
		byDomain[r.Domain] = append(byDomain[r.Domain], view)
	}

	out := &LookupResult{}
	for _, d := range []string{types.ProfileDomainPerson, types.ProfileDomainWork, types.ProfileDomainResource} {
		items := byDomain[d]
		// 空域显式返回空数组（非 nil），避免 JSON 序列化成 null 导致前端渲染异常
		if items == nil {
			items = []FacetView{}
		}
		// 自定义条目（用户亲手维护）优先 → 已生效优先 → 置信度降序 → key，
		// 保证每域截断（详情 10 条 / 摘要 3 条）时不会把用户自建的内容挤掉。
		sort.SliceStable(items, func(i, j int) bool {
			if items[i].Custom != items[j].Custom {
				return items[i].Custom
			}
			ai, aj := items[i].Status == types.ProfileStatusActive, items[j].Status == types.ProfileStatusActive
			if ai != aj {
				return ai
			}
			if items[i].Confidence != items[j].Confidence {
				return items[i].Confidence > items[j].Confidence
			}
			return items[i].Key < items[j].Key
		})
		if len(items) > 10 {
			items = items[:10]
		}
		out.Domains = append(out.Domains, DomainFacets{Domain: d, Items: items})
	}
	return out, nil
}

func facetMatches(v FacetView, q string) bool {
	if strings.Contains(strings.ToLower(v.Name), q) || strings.Contains(strings.ToLower(v.Key), q) {
		return true
	}
	return strings.Contains(strings.ToLower(string(v.Value)), q)
}

// LookupForTool 是给智能体工具用的读取：把 LookupResult 转成工具的窄结果（只含可读字段）。
// 由容器侧适配器 tools.ProfileLookup 调用；与 Lookup 共用同一份数据与过滤。
func (s *Service) LookupForTool(ctx context.Context, tenantID uint64, ownerID, domain, query string) ([]ToolDomain, error) {
	lk, err := s.Lookup(ctx, tenantID, ownerID, domain, query)
	if err != nil {
		return nil, err
	}
	out := make([]ToolDomain, 0, len(lk.Domains))
	for _, d := range lk.Domains {
		td := ToolDomain{Domain: d.Domain}
		for _, it := range d.Items {
			td.Items = append(td.Items, ToolEntry{
				Key: it.Key, Name: it.Name, Value: string(it.Value), Unconfirmed: it.Unconfirmed,
			})
		}
		out = append(out, td)
	}
	return out, nil
}

// ToolDomain / ToolEntry 是工具读取的扁平结构（避免工具层 import types.JSON）。
type ToolDomain struct {
	Domain string
	Items  []ToolEntry
}

// ToolEntry 是工具读取的单条画像。
type ToolEntry struct {
	Key         string
	Name        string
	Value       string
	Unconfirmed bool
}
