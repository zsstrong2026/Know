package topicsearch

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/types"
)

// scopeToSettings 把解析结果转成 settings 里 ai_scope 的 JSON 形态（模拟前端回传）。
func scopeToSettings(t *testing.T, scope *Scope) map[string]interface{} {
	t.Helper()
	raw, err := json.Marshal(scope)
	if err != nil {
		t.Fatalf("marshal scope: %v", err)
	}
	var out map[string]interface{}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal scope: %v", err)
	}
	return out
}

func TestNormalizeSiteDomainAcceptsPureHost(t *testing.T) {
	cases := map[string]string{
		"Example.COM":      "example.com",
		"example.com.":     "example.com",
		" sub.example.com": "sub.example.com",
	}
	for raw, want := range cases {
		got, err := NormalizeSiteDomain(raw)
		if err != nil {
			t.Fatalf("NormalizeSiteDomain(%q) error = %v", raw, err)
		}
		if got != want {
			t.Fatalf("NormalizeSiteDomain(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestNormalizeSiteDomainRejectsNonHost(t *testing.T) {
	for _, raw := range []string{
		"", "https://example.com", "example.com/path", "example.com?q=1",
		"*.example.com", "example.com:8080", "localhost", "192.168.1.1", "exa_mple.com",
	} {
		if _, err := NormalizeSiteDomain(raw); err == nil {
			t.Fatalf("NormalizeSiteDomain(%q) error = nil, want rejection", raw)
		}
	}
}

func TestParseConfigFlagsInvalidAndOverflowSiteDomains(t *testing.T) {
	cfg, err := parseConfig(makeConfig(map[string]interface{}{
		"topics":       "RAG",
		"site_domains": "example.com\nhttps://bad.com",
	}))
	if err != nil {
		t.Fatalf("parseConfig() error = %v", err)
	}
	if len(cfg.SiteDomains) != 1 || cfg.SiteDomains[0] != "example.com" {
		t.Fatalf("SiteDomains = %v, want [example.com]", cfg.SiteDomains)
	}
	if len(cfg.InvalidSiteDomains) != 1 {
		t.Fatalf("InvalidSiteDomains = %v, want 1 entry", cfg.InvalidSiteDomains)
	}

	overflow := make([]string, 0, 21)
	for i := 0; i < 21; i++ {
		overflow = append(overflow, "site"+string(rune('a'+i))+".com")
	}
	cfg2, err := parseConfig(makeConfig(map[string]interface{}{
		"topics":       "RAG",
		"site_domains": overflow,
	}))
	if err != nil {
		t.Fatalf("parseConfig() error = %v", err)
	}
	if !cfg2.SiteDomainsOverflow || len(cfg2.SiteDomains) != SiteDomainsLimit() {
		t.Fatalf("overflow=%v len=%d, want true and %d", cfg2.SiteDomainsOverflow, len(cfg2.SiteDomains), SiteDomainsLimit())
	}
}

func TestValidateRejectsInvalidSiteDomains(t *testing.T) {
	c := NewConnector(&fakeSearch{}, defaultProviders(), &fakeFetcher{})
	err := c.Validate(tenantCtx(), makeConfig(map[string]interface{}{
		"topics": "RAG", "site_domains": "https://example.com",
	}))
	if !errors.Is(err, datasource.ErrInvalidConfig) {
		t.Fatalf("Validate() error = %v, want ErrInvalidConfig", err)
	}
}

func TestValidateProbeZeroResultsIsNotFailure(t *testing.T) {
	// 探针零结果（站点与主题都很窄时正常）不应让校验失败。
	search := &fakeSearch{results: map[string][]*types.WebSearchResult{"RAG site:example.com": nil}}
	c := NewConnector(search, defaultProviders(), &fakeFetcher{})
	if err := c.Validate(tenantCtx(), makeConfig(map[string]interface{}{
		"topics": "RAG", "site_domains": "example.com",
	})); err != nil {
		t.Fatalf("Validate() error = %v, want nil", err)
	}
	if len(search.calls) != 1 || search.calls[0] != "RAG site:example.com" {
		t.Fatalf("probe calls = %v, want 首主题+首站点", search.calls)
	}
}

func TestInputFingerprintCoversScopeInputs(t *testing.T) {
	base := InputFingerprint([]string{"RAG"}, nil, "p-1", 5)
	if base != InputFingerprint([]string{"RAG"}, nil, "p-1", 5) {
		t.Fatal("fingerprint must be stable for identical inputs")
	}
	for name, other := range map[string]string{
		"topics":    InputFingerprint([]string{"RAG", "AI"}, nil, "p-1", 5),
		"domains":   InputFingerprint([]string{"RAG"}, []string{"example.com"}, "p-1", 5),
		"provider":  InputFingerprint([]string{"RAG"}, nil, "p-2", 5),
		"maxResult": InputFingerprint([]string{"RAG"}, nil, "p-1", 6),
	} {
		if other == base {
			t.Fatalf("changing %s must change the fingerprint", name)
		}
	}
}

// scopeSettings 构造一份与配置匹配的 ai_scope 设置。
func scopeSettings(t *testing.T, extra map[string]interface{}) map[string]interface{} {
	t.Helper()
	settings := map[string]interface{}{
		"topics":                "RAG",
		"provider_id":           "p-1",
		"max_results_per_topic": 3,
	}
	for k, v := range extra {
		settings[k] = v
	}
	scope := BuildScope("m-1", "测试模型", []string{"RAG"}, nil, "p-1", 3, []ScopeTopic{{
		Topic:          "RAG",
		Queries:        []string{"RAG 变体一", "RAG 变体二", "RAG"},
		ExcludeDomains: []string{"Excluded.COM"},
	}})
	settings["ai_scope"] = scopeToSettings(t, scope)
	return settings
}

func TestQueriesForKeepsOriginalTopicFirst(t *testing.T) {
	cfg, err := parseConfig(makeConfig(scopeSettings(t, nil)))
	if err != nil {
		t.Fatalf("parseConfig() error = %v", err)
	}
	if cfg.AIScopeStale {
		t.Fatal("matching fingerprint must not be marked stale")
	}
	got := cfg.queriesFor("RAG")
	want := []string{"RAG", "RAG 变体一", "RAG 变体二"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("queriesFor() = %v, want %v", got, want)
	}
	domains := cfg.excludeDomainsFor("RAG")
	if len(domains) != 1 || domains[0] != "excluded.com" {
		t.Fatalf("excludeDomainsFor() = %v, want [excluded.com]", domains)
	}
	if merged := cfg.blacklistFor("RAG"); len(merged) != 1 || merged[0] != "excluded.com" {
		t.Fatalf("blacklistFor() = %v, want the AI exclusion merged in", merged)
	}
}

func TestScopeStaleAfterTopicsChange(t *testing.T) {
	settings := scopeSettings(t, nil)
	settings["topics"] = "RAG\n新增主题"
	cfg, err := parseConfig(makeConfig(settings))
	if err != nil {
		t.Fatalf("parseConfig() error = %v", err)
	}
	if cfg.AIScope != nil || !cfg.AIScopeStale {
		t.Fatalf("AIScope=%v AIScopeStale=%v, want nil and true", cfg.AIScope, cfg.AIScopeStale)
	}
	if got := cfg.queriesFor("RAG"); len(got) != 1 || got[0] != "RAG" {
		t.Fatalf("queriesFor() = %v, want fallback to the original topic", got)
	}
}

func TestScopeInvalidStructureIgnoredWithoutError(t *testing.T) {
	settings := map[string]interface{}{"topics": "RAG", "ai_scope": "not-an-object"}
	cfg, err := parseConfig(makeConfig(settings))
	if err != nil {
		t.Fatalf("parseConfig() error = %v, want nil (非法 ai_scope 不应阻塞)", err)
	}
	if !cfg.AIScopeInvalid || cfg.AIScope != nil {
		t.Fatalf("AIScopeInvalid=%v AIScope=%v, want true and nil", cfg.AIScopeInvalid, cfg.AIScope)
	}
}

func TestAllowURLUsesHardWhitelist(t *testing.T) {
	unlimited := &Config{}
	if !unlimited.allowURL("https://anything.com/x") {
		t.Fatal("empty whitelist must allow everything")
	}
	cfg := &Config{SiteDomains: []string{"example.com"}}
	for raw, want := range map[string]bool{
		"https://example.com/a":     true,
		"https://www.example.com/a": true,
		"https://sub.example.com/a": false,
		"https://other.com/a":       false,
		"not a url":                 false,
	} {
		if got := cfg.allowURL(raw); got != want {
			t.Fatalf("allowURL(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestCollectTopicResultsMergesVariantsAndCaps(t *testing.T) {
	settings := map[string]interface{}{
		"topics":                "RAG",
		"provider_id":           "p-1",
		"max_results_per_topic": 3,
	}
	scope := BuildScope("m-1", "测试模型", []string{"RAG"}, nil, "p-1", 3, []ScopeTopic{{
		Topic:   "RAG",
		Queries: []string{"RAG 变体"},
	}})
	settings["ai_scope"] = scopeToSettings(t, scope)

	search := &fakeSearch{results: map[string][]*types.WebSearchResult{
		"RAG":    {makeResult("A", "https://example.com/a", "s"), makeResult("B", "https://example.com/b", "s")},
		"RAG 变体": {makeResult("A2", "https://Example.com/a?utm_source=x", "s"), makeResult("C", "https://example.com/c", "s")},
	}}
	c := NewConnector(search, defaultProviders(), &fakeFetcher{})
	cfg, err := parseConfig(makeConfig(settings))
	if err != nil {
		t.Fatalf("parseConfig() error = %v", err)
	}
	hits, _, searched := c.collectTopicResults(tenantCtx(), "p-1", cfg, "RAG")
	if !searched {
		t.Fatal("searched = false, want true")
	}
	if len(hits) != 3 {
		t.Fatalf("hits = %d, want 3 (合并去重后截断到 max_results_per_topic=3)", len(hits))
	}
	if len(search.calls) != 2 {
		t.Fatalf("search calls = %v, want both the original topic and the variant", search.calls)
	}
}

func TestWalkFiltersBySiteWhitelist(t *testing.T) {
	search := &fakeSearch{results: map[string][]*types.WebSearchResult{
		"RAG": {
			makeResult("允许", "https://example.com/a", "s"),
			makeResult("允许 www", "https://www.example.com/b", "s"),
			makeResult("拒绝", "https://other.com/c", "s"),
		},
	}}
	fetcher := &fakeFetcher{pages: map[string]string{
		"https://example.com/a":     longBody,
		"https://www.example.com/b": longBody,
	}}
	c := NewConnector(search, defaultProviders(), fetcher)
	items, _, err := c.FetchIncremental(tenantCtx(), makeConfig(map[string]interface{}{
		"topics": "RAG", "site_domains": "example.com",
	}), nil)
	if err != nil {
		t.Fatalf("FetchIncremental() error = %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2 (only whitelisted hosts)", len(items))
	}
	for _, u := range fetcher.urls {
		if strings.Contains(u, "other.com") {
			t.Fatalf("fetcher.urls = %v, 白名单外的页面不应被抓取", fetcher.urls)
		}
	}
}

func TestWalkFallsBackWhenScopeInvalid(t *testing.T) {
	search := &fakeSearch{results: map[string][]*types.WebSearchResult{
		"RAG": {makeResult("A", "https://example.com/a", "s")},
	}}
	fetcher := &fakeFetcher{pages: map[string]string{"https://example.com/a": longBody}}
	c := NewConnector(search, defaultProviders(), fetcher)
	items, _, err := c.FetchIncremental(tenantCtx(), makeConfig(map[string]interface{}{
		"topics": "RAG", "ai_scope": "not-an-object",
	}), nil)
	if err != nil {
		t.Fatalf("FetchIncremental() error = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1（非法解析结果回退原始主题同步）", len(items))
	}
	if len(search.calls) != 1 || search.calls[0] != "RAG" {
		t.Fatalf("search calls = %v, want only the original topic", search.calls)
	}
}

func TestWalkQuotaDoesNotRecordUnprocessedPages(t *testing.T) {
	// 配额用尽时未处理的页面不得写入 cursor，保证下次同步能补上。
	search := &fakeSearch{results: map[string][]*types.WebSearchResult{
		"RAG": {
			makeResult("A", "https://example.com/a", "s"),
			makeResult("B", "https://example.com/b", "s"),
		},
	}}
	fetcher := &fakeFetcher{pages: map[string]string{
		"https://example.com/a": longBody,
		"https://example.com/b": longBody,
	}}
	c := NewConnector(search, defaultProviders(), fetcher)
	items, cursor, err := c.FetchIncremental(tenantCtx(), makeConfig(map[string]interface{}{
		"topics": "RAG", "max_items_per_run": 1,
	}), nil)
	if err != nil {
		t.Fatalf("FetchIncremental() error = %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	pages := cursorPages(t, cursor)
	if _, ok := pages["https://example.com/b"]; ok {
		t.Fatal("超出配额的页面不应写入 cursor")
	}
}
