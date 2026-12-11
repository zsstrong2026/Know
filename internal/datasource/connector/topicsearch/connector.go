package topicsearch

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/datasource"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// Compile-time proof that *Connector satisfies the datasource.Connector interface.
var _ datasource.Connector = (*Connector)(nil)

// searchService is the connector's minimal dependency on web search: it
// resolves a provider into a WebClient (satisfied by *service.WebSearchService).
type searchService interface {
	Resolve(ctx context.Context, providerID string) (interfaces.WebClient, error)
}

// defaultProviderResolver resolves a tenant's default search provider
// (satisfied by interfaces.WebSearchProviderRepository, which is only used for
// its GetDefault method here).
type defaultProviderResolver interface {
	GetDefault(ctx context.Context, tenantID uint64) (*types.WebSearchProviderEntity, error)
}

// pageFetcher fetches a page's readable text (satisfied by *web_fetch.Fetcher).
type pageFetcher interface {
	Fetch(ctx context.Context, rawURL string) (string, error)
}

// Connector implements datasource.Connector: it searches the public web by topic
// and writes the fetched page text into a knowledge base.
type Connector struct {
	search    searchService
	providers defaultProviderResolver
	fetcher   pageFetcher
}

// NewConnector creates the connector. All three dependencies are minimal
// interfaces so unit tests can inject fakes.
func NewConnector(search searchService, providers defaultProviderResolver, fetcher pageFetcher) *Connector {
	return &Connector{search: search, providers: providers, fetcher: fetcher}
}

// Type returns the connector type identifier.
func (c *Connector) Type() string { return types.ConnectorTypeTopicSearch }

// Validate checks the configuration and the search path: topics present →
// site domains valid → provider resolvable → one live search probe.
// 探针零结果不算失败（站点与主题都很窄时是正常现象），仅校验链路可用。
func (c *Connector) Validate(ctx context.Context, config *types.DataSourceConfig) error {
	cfg, err := parseConfig(config)
	if err != nil {
		return err
	}
	if len(cfg.InvalidSiteDomains) > 0 {
		return fmt.Errorf(
			"%w: 站点白名单存在非法域名：%s（只能是形如 example.com 的纯域名）",
			datasource.ErrInvalidConfig, strings.Join(cfg.InvalidSiteDomains, "、"),
		)
	}
	if cfg.SiteDomainsOverflow {
		return fmt.Errorf("%w: 站点白名单最多 %d 个域名", datasource.ErrInvalidConfig, maxSiteDomains)
	}
	providerID, err := c.resolveProviderID(ctx, cfg)
	if err != nil {
		return err
	}
	if _, err := c.searchQuery(
		ctx, providerID, cfg, cfg.probeQuery(), 1, cfg.blacklistFor(cfg.Topics[0]),
	); err != nil {
		return fmt.Errorf("web search probe failed: %w", err)
	}
	return nil
}

// searchQuery 解析租户 provider 后执行一次查询，并在本地应用黑名单规则
// （上游已把黑名单过滤移出 WebSearchService，这里保留 connector 自身口径）。
func (c *Connector) searchQuery(
	ctx context.Context, providerID string, cfg *Config, query string, maxResults int, blacklist []string,
) ([]*types.WebSearchResult, error) {
	client, err := c.search.Resolve(ctx, providerID)
	if err != nil {
		return nil, fmt.Errorf("resolve web search provider: %w", err)
	}
	sc := cfg.searchConfig()
	results, err := client.Search(ctx, types.WebSearchRequest{
		Query:       query,
		MaxResults:  maxResults,
		IncludeDate: sc.IncludeDate,
	})
	if err != nil {
		return nil, err
	}
	return filterBlacklist(results, blacklist), nil
}

// topicHit 是一条合并去重后的搜索结果及其规范化 URL。
type topicHit struct {
	result *types.WebSearchResult
	url    string
}

// collectTopicResults 执行某主题的全部查询（原始主题 + AI 变体），按规范化 URL
// 合并去重，并把每个原始主题的合并结果截断到 max_results_per_topic 条。
// searched=false 表示该主题下的所有查询都失败。
func (c *Connector) collectTopicResults(
	ctx context.Context, providerID string, cfg *Config, topic string,
) ([]topicHit, []string, bool) {
	var (
		hits     []topicHit
		warnings []string
		seen     = map[string]struct{}{}
		searched bool
	)
	blacklist := cfg.blacklistFor(topic)
	for _, query := range cfg.queriesFor(topic) {
		results, err := c.searchQuery(ctx, providerID, cfg, query, cfg.MaxResultsPerTopic, blacklist)
		if err != nil {
			logger.Warnf(ctx, "[TopicSearch] search topic %q query %q failed: %v", topic, query, err)
			warnings = append(warnings, fmt.Sprintf("topic %q query %q: %v", topic, query, err))
			continue
		}
		searched = true
		for _, result := range results {
			if result == nil || strings.TrimSpace(result.URL) == "" {
				continue
			}
			normURL, normErr := normalizeURL(result.URL)
			if normErr != nil {
				logger.Warnf(ctx, "[TopicSearch] skip invalid url %q: %v", result.URL, normErr)
				continue
			}
			if _, dup := seen[normURL]; dup {
				continue
			}
			seen[normURL] = struct{}{}
			hits = append(hits, topicHit{result: result, url: normURL})
			if len(hits) >= cfg.MaxResultsPerTopic {
				return hits, warnings, searched
			}
		}
	}
	return hits, warnings, searched
}


// ListResources exposes every configured topic as a selectable resource.
// 前端已不再展示主题勾选，但资源列表保持可用以兼容历史 resource_ids。
func (c *Connector) ListResources(
	ctx context.Context, config *types.DataSourceConfig, parentID string,
) ([]types.Resource, error) {
	if parentID != "" {
		return []types.Resource{}, nil
	}
	cfg, err := parseConfig(config)
	if err != nil {
		return nil, err
	}
	out := make([]types.Resource, 0, len(cfg.Topics))
	for _, topic := range cfg.Topics {
		out = append(out, types.Resource{
			ExternalID:  topic,
			Type:        "topic",
			Name:        topic,
			Description: "按该主题搜索公网并入库相关网页",
		})
	}
	return out, nil
}

// ResolveResourceAncestors has nothing to do: topics are a flat list.
func (c *Connector) ResolveResourceAncestors(
	ctx context.Context, config *types.DataSourceConfig, resourceIDs []string,
) ([]string, error) {
	return []string{}, nil
}

// resolveProviderID picks the search provider for this run: an explicitly
// configured one wins, otherwise the tenant's default.
func (c *Connector) resolveProviderID(ctx context.Context, cfg *Config) (string, error) {
	if cfg.ProviderID != "" {
		return cfg.ProviderID, nil
	}
	if c.providers == nil {
		return "", fmt.Errorf("%w: 缺少默认 Provider 解析器", datasource.ErrInvalidConfig)
	}
	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok {
		return "", fmt.Errorf("%w: 上下文缺少租户信息，无法解析默认 Web 搜索 Provider", datasource.ErrInvalidConfig)
	}
	entity, err := c.providers.GetDefault(ctx, tenantID)
	if err != nil {
		return "", fmt.Errorf("resolve default web search provider: %w", err)
	}
	if entity == nil || strings.TrimSpace(entity.ID) == "" {
		return "", fmt.Errorf(
			"%w: 未配置默认 Web 搜索 Provider，请在设置中将其设为默认，或在本数据源指定 provider_id",
			datasource.ErrInvalidConfig,
		)
	}
	return entity.ID, nil
}

// topicCursor is this connector's incremental cursor: pages keyed by normalized URL.
type topicCursor struct {
	LastSyncTime time.Time              `json:"last_sync_time"`
	Pages        map[string]cursorEntry `json:"pages,omitempty"`
}

// cursorEntry records the change-detection state of one page.
type cursorEntry struct {
	Signal string `json:"signal,omitempty"`
	Hash   string `json:"hash,omitempty"`
	Topic  string `json:"topic,omitempty"`
	At     string `json:"at,omitempty"`
}

// decodeCursor restores this connector's cursor from the generic one.
// An unparseable cursor is treated as a full sync (returns nil).
func decodeCursor(ctx context.Context, cursor *types.SyncCursor) *topicCursor {
	if cursor == nil || cursor.ConnectorCursor == nil {
		return nil
	}
	raw, err := json.Marshal(cursor.ConnectorCursor)
	if err != nil {
		logger.Warnf(ctx, "[TopicSearch] marshal connector cursor: %v", err)
		return nil
	}
	var prev topicCursor
	if err := json.Unmarshal(raw, &prev); err != nil {
		logger.Warnf(ctx, "[TopicSearch] unmarshal connector cursor: %v", err)
		return nil
	}
	return &prev
}

// encodeCursor converts this connector's cursor back into the generic one.
func encodeCursor(cursor *topicCursor) *types.SyncCursor {
	if cursor == nil {
		return nil
	}
	raw, err := json.Marshal(cursor)
	if err != nil {
		return nil
	}
	var generic map[string]interface{}
	if err := json.Unmarshal(raw, &generic); err != nil {
		return nil
	}
	return &types.SyncCursor{
		LastSyncTime:    cursor.LastSyncTime,
		ConnectorCursor: generic,
	}
}

// FetchAll performs a full sync: the cursor is ignored, pages are refetched
// (the per-run quota and minimum content length still apply).
func (c *Connector) FetchAll(
	ctx context.Context, config *types.DataSourceConfig, resourceIDs []string,
) ([]types.FetchedItem, error) {
	items, _, err := c.walk(ctx, config, resourceIDs, nil, false)
	return items, err
}

// FetchIncremental returns only new pages and pages whose body changed.
func (c *Connector) FetchIncremental(
	ctx context.Context, config *types.DataSourceConfig, cursor *types.SyncCursor,
) ([]types.FetchedItem, *types.SyncCursor, error) {
	prev := decodeCursor(ctx, cursor)
	items, next, err := c.walk(ctx, config, config.ResourceIDs, prev, true)
	if err != nil && next == nil {
		return nil, nil, err
	}
	return items, encodeCursor(next), err
}

// walk is the shared implementation behind FetchAll / FetchIncremental.
//
// With incremental set, change detection runs in two levels: when the search
// result's visible fields (signal) are unchanged the page is not fetched at all;
// otherwise it is fetched and its body hash compared. The new cursor records
// every page processed this run (including ones judged stable or too short);
// pages left unprocessed (for example because the per-run quota was reached) are
// deliberately omitted so the next run picks them up.
func (c *Connector) walk(
	ctx context.Context,
	config *types.DataSourceConfig,
	resourceIDs []string,
	prev *topicCursor,
	incremental bool,
) ([]types.FetchedItem, *topicCursor, error) {
	cfg, err := parseConfig(config)
	if err != nil {
		return nil, nil, err
	}
	providerID, err := c.resolveProviderID(ctx, cfg)
	if err != nil {
		return nil, nil, err
	}
	if c.fetcher == nil {
		return nil, nil, fmt.Errorf("%w: 缺少网页抓取器", datasource.ErrInvalidConfig)
	}

	topics := cfg.topicsFor(resourceIDs)
	newCursor := &topicCursor{
		LastSyncTime: time.Now().UTC(),
		Pages:        map[string]cursorEntry{},
	}
	now := time.Now().UTC()

	if cfg.AIScopeStale {
		logger.Warnf(ctx, "[TopicSearch] AI 解析结果已过期（主题/站点/Provider/条数已变更），本次回退为原始主题同步")
	}
	if cfg.AIScopeInvalid {
		logger.Warnf(ctx, "[TopicSearch] ai_scope 结构非法，已忽略并回退为原始主题同步")
	}

	var (
		out          []types.FetchedItem
		warnings     []string
		seenURLs     = map[string]struct{}{}
		produced     int
		failedTopics int
	)

	for _, topic := range topics {
		if produced >= cfg.MaxItemsPerRun {
			break
		}
		// ① 依次执行「原始主题 + AI 变体」，② 按规范化 URL 合并去重并按主题截断。
		merged, mergeWarnings, searched := c.collectTopicResults(ctx, providerID, cfg, topic)
		warnings = append(warnings, mergeWarnings...)
		if !searched {
			failedTopics++
			continue
		}

		for _, hit := range merged {
			if produced >= cfg.MaxItemsPerRun {
				break
			}
			if _, dup := seenURLs[hit.url]; dup {
				continue
			}
			// ③ 时效过滤。
			if !cfg.withinRecency(hit.result.PublishedAt, now) {
				continue
			}
			// ④ 站点硬白名单。
			if !cfg.allowURL(hit.result.URL) {
				continue
			}
			seenURLs[hit.url] = struct{}{}
			result := hit.result
			normURL := hit.url


			signal := signalFingerprint(result)
			var prevEntry *cursorEntry
			if incremental && prev != nil {
				if entry, ok := prev.Pages[normURL]; ok {
					prevEntry = &entry
				}
			}
			// Level 1: search-visible fields unchanged → no fetch, carry state forward.
			if prevEntry != nil && prevEntry.Signal != "" && prevEntry.Signal == signal {
				newCursor.Pages[normURL] = *prevEntry
				continue
			}

			content, fetchErr := c.fetcher.Fetch(ctx, result.URL)
			if fetchErr != nil {
				// No cursor entry: the next run retries this page.
				logger.Warnf(ctx, "[TopicSearch] fetch %s failed: %v", result.URL, fetchErr)
				warnings = append(warnings, fmt.Sprintf("page %s: %v", result.URL, fetchErr))
				continue
			}
			content = strings.TrimSpace(content)
			hash := contentFingerprint(content)
			entry := cursorEntry{
				Signal: signal,
				Hash:   hash,
				Topic:  topic,
				At:     time.Now().UTC().Format(time.RFC3339),
			}

			// Level 2: body unchanged → skip, but refresh the signal so the next
			// run can short-circuit at level 1 again.
			if prevEntry != nil && prevEntry.Hash != "" && prevEntry.Hash == hash {
				newCursor.Pages[normURL] = entry
				continue
			}
			// Too short to be worth ingesting: record it anyway so it is not
			// refetched on every run.
			if utf8.RuneCountInString(content) < cfg.MinContentLength {
				newCursor.Pages[normURL] = entry
				logger.Infof(ctx, "[TopicSearch] skip short page %s (%d chars)",
					result.URL, utf8.RuneCountInString(content))
				continue
			}

			newCursor.Pages[normURL] = entry
			out = append(out, buildItem(result, normURL, topic, providerID, content))
			produced++
		}
	}

	if len(topics) > 0 && failedTopics == len(topics) {
		return nil, newCursor, fmt.Errorf("all topics failed: %s", strings.Join(warnings, "; "))
	}
	if len(warnings) > 0 {
		return out, newCursor, &datasource.PartialFetchError{Details: warnings}
	}
	return out, newCursor, nil
}

// buildItem assembles a fetched page into a knowledge entry.
func buildItem(
	result *types.WebSearchResult, normURL, topic, providerID, content string,
) types.FetchedItem {
	title := strings.TrimSpace(result.Title)
	if title == "" {
		title = fallbackTitle(result.URL)
	}
	updatedAt := time.Now().UTC()
	metadata := map[string]string{
		"channel":         types.ChannelTopicSearch,
		"topic":           topic,
		"source_url":      result.URL,
		"search_provider": providerID,
	}
	if result.PublishedAt != nil && !result.PublishedAt.IsZero() {
		updatedAt = *result.PublishedAt
		metadata["published_at"] = result.PublishedAt.UTC().Format(time.RFC3339)
	}
	return types.FetchedItem{
		ExternalID:       normURL,
		Title:            title,
		Content:          []byte(content),
		ContentType:      "text/markdown",
		FileName:         sanitizeFileName(title) + ".md",
		URL:              result.URL,
		UpdatedAt:        updatedAt,
		SourceResourceID: topic,
		Metadata:         metadata,
	}
}

// fallbackTitle builds a readable title from the URL when the search result
// carries none.
func fallbackTitle(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return "untitled"
	}
	path := strings.Trim(u.Path, "/")
	if path == "" {
		return u.Host
	}
	return u.Host + "/" + path
}
