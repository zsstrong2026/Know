package topicsearch

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// 站点白名单与 AI 范围解析的口径常量。
const (
	// maxSiteDomains 是站点白名单的数量上限。
	maxSiteDomains = 20
	// maxQueriesPerTopic 是单个主题（含原始主题）的查询条数上限。
	maxQueriesPerTopic = 5
	// maxQueriesTotal 是全部主题合计的查询条数上限。
	maxQueriesTotal = 50
	// scopeVersion 是当前解析结果的结构版本。
	scopeVersion = 1
)

// Scope 是「AI 范围解析」的落库结构：保存每个主题的查询变体与排除域名。
// 原始主题永远作为第一条查询，AI 变体只追加；站点白名单不在此结构内，AI 不得新增站点。
type Scope struct {
	Version          int          `json:"version"`
	GeneratedAt      string       `json:"generated_at"`
	ModelID          string       `json:"model_id"`
	ModelName        string       `json:"model_name,omitempty"`
	InputFingerprint string       `json:"input_fingerprint"`
	Topics           []ScopeTopic `json:"topics"`
}

// ScopeTopic 是单个主题的解析结果。
type ScopeTopic struct {
	Topic string `json:"topic"`
	// Queries 含原始主题，AI 变体排在其后。
	Queries []string `json:"queries"`
	// ExcludeDomains 是该主题下要额外排除的域名（黑名单优先）。
	ExcludeDomains []string `json:"exclude_domains,omitempty"`
}

// InputFingerprint 计算范围相关配置的指纹，用于判断 ai_scope 是否已过期。
// 覆盖 topics、site_domains、provider_id、max_results_per_topic。
func InputFingerprint(topics, siteDomains []string, providerID string, maxResultsPerTopic int) string {
	var b strings.Builder
	for _, topic := range topics {
		b.WriteString(strings.TrimSpace(topic))
		b.WriteByte('\n')
	}
	b.WriteString("--domains--\n")
	for _, domain := range siteDomains {
		b.WriteString(domain)
		b.WriteByte('\n')
	}
	b.WriteString("--provider--\n")
	b.WriteString(strings.TrimSpace(providerID))
	b.WriteByte('\n')
	b.WriteString("--max--\n")
	b.WriteString(strconv.Itoa(maxResultsPerTopic))
	sum := sha256.Sum256([]byte(b.String()))
	return "sha256:" + hex.EncodeToString(sum[:])[:16]
}

// fingerprint 用当前生效的配置计算指纹（域名已规范化、数值已裁剪）。
func (c *Config) fingerprint() string {
	return InputFingerprint(c.Topics, c.SiteDomains, c.ProviderID, c.MaxResultsPerTopic)
}

// parseScope 把 settings 里的 ai_scope 解析成结构体。结构非法时返回 nil，
// 运行时按「无解析结果」降级，不影响保存与同步。
func parseScope(settings map[string]interface{}) *Scope {
	if settings == nil {
		return nil
	}
	raw, ok := settings["ai_scope"]
	if !ok || raw == nil {
		return nil
	}
	buf, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var scope Scope
	if err := json.Unmarshal(buf, &scope); err != nil {
		return nil
	}
	return &scope
}

// normalizeScope 按当前主题列表重建 ai_scope：只保留已配置主题、补齐原始主题为
// 第一条查询、按上限裁剪，并在指纹不一致时整体失效（标记 AIScopeStale）。
func (c *Config) normalizeScope() {
	if c.AIScope == nil {
		return
	}
	if c.AIScope.InputFingerprint != c.fingerprint() {
		c.AIScope = nil
		c.AIScopeStale = true
		return
	}
	byTopic := make(map[string]ScopeTopic, len(c.AIScope.Topics))
	for _, entry := range c.AIScope.Topics {
		topic := strings.TrimSpace(entry.Topic)
		if topic == "" {
			continue
		}
		if _, exists := byTopic[topic]; exists {
			continue
		}
		byTopic[topic] = entry
	}

	normalized := &Scope{
		Version:          c.AIScope.Version,
		GeneratedAt:      c.AIScope.GeneratedAt,
		ModelID:          c.AIScope.ModelID,
		ModelName:        c.AIScope.ModelName,
		InputFingerprint: c.AIScope.InputFingerprint,
		Topics:           make([]ScopeTopic, 0, len(c.Topics)),
	}
	total := 0
	for _, topic := range c.Topics {
		if total >= maxQueriesTotal {
			break
		}
		queries := []string{topic}
		if entry, ok := byTopic[topic]; ok {
			queries = append(queries, entry.Queries...)
		}
		queries = dedupeStrings(queries)
		// 原始主题必须留在首位。
		if len(queries) == 0 || queries[0] != topic {
			queries = append([]string{topic}, removeString(queries, topic)...)
		}
		queries = capList(queries, maxQueriesPerTopic)
		if remain := maxQueriesTotal - total; len(queries) > remain {
			queries = queries[:remain]
		}
		if len(queries) == 0 {
			continue
		}
		total += len(queries)
		normalized.Topics = append(normalized.Topics, ScopeTopic{
			Topic:          topic,
			Queries:        queries,
			ExcludeDomains: dedupeStrings(entryDomains(byTopic[topic])),
		})
	}
	normalized.Version = scopeVersion
	c.AIScope = normalized
}

// entryDomains 取一个主题配置的排除域名并规范化（非法项静默丢弃）。
func entryDomains(entry ScopeTopic) []string {
	out := make([]string, 0, len(entry.ExcludeDomains))
	for _, raw := range entry.ExcludeDomains {
		domain, err := normalizeDomain(raw)
		if err != nil {
			continue
		}
		out = append(out, domain)
	}
	return out
}

// queriesFor 返回某主题本次要执行的查询：无有效解析结果时只有原始主题。
func (c *Config) queriesFor(topic string) []string {
	if c.AIScope == nil {
		return []string{topic}
	}
	for _, entry := range c.AIScope.Topics {
		if entry.Topic != topic {
			continue
		}
		queries := dedupeStrings(entry.Queries)
		if len(queries) == 0 {
			return []string{topic}
		}
		if queries[0] != topic {
			queries = append([]string{topic}, removeString(queries, topic)...)
		}
		return capList(queries, maxQueriesPerTopic)
	}
	return []string{topic}
}

// excludeDomainsFor 返回某主题的 AI 排除域名。
func (c *Config) excludeDomainsFor(topic string) []string {
	if c.AIScope == nil {
		return nil
	}
	for _, entry := range c.AIScope.Topics {
		if entry.Topic == topic {
			return entry.ExcludeDomains
		}
	}
	return nil
}

// allowURL 判断一个结果 URL 是否通过站点硬白名单。白名单为空表示不限站点。
func (c *Config) allowURL(rawURL string) bool {
	if len(c.SiteDomains) == 0 {
		return true
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return false
	}
	for _, domain := range c.SiteDomains {
		if hostMatchesDomain(host, domain) {
			return true
		}
	}
	return false
}

// hostMatchesDomain 同时接受配置域名本身与其 www 变体。
func hostMatchesDomain(host, domain string) bool {
	if host == domain {
		return true
	}
	if host == "www."+domain {
		return true
	}
	return strings.TrimPrefix(host, "www.") == domain
}

// NormalizeSiteDomain 供保存期与 AI 解析服务复用：把一条站点配置规范成纯 host。
func NormalizeSiteDomain(raw string) (string, error) { return normalizeDomain(raw) }

// SiteDomainsLimit 返回站点白名单的数量上限。
func SiteDomainsLimit() int { return maxSiteDomains }

// QueriesPerTopicLimit 返回单主题查询条数上限。
func QueriesPerTopicLimit() int { return maxQueriesPerTopic }

// BuildScope 组装一份可直接落库的解析结果：补齐原始主题为第一条查询、去重、
// 按上限裁剪，并写入当前配置指纹。指纹与同步侧口径完全一致。
func BuildScope(
	modelID, modelName string, topics, siteDomains []string,
	providerID string, maxResultsPerTopic int, entries []ScopeTopic,
) *Scope {
	c := &Config{
		Topics:             capList(topics, maxTopics),
		SiteDomains:        siteDomains,
		ProviderID:         providerID,
		MaxResultsPerTopic: clamp(maxResultsPerTopic, 1, maxResultsPerTopicCap),
	}
	domains, _, _ := normalizeSiteDomains(c.SiteDomains)
	c.SiteDomains = domains
	c.AIScope = &Scope{
		Version:          scopeVersion,
		GeneratedAt:      time.Now().Format(time.RFC3339),
		ModelID:          modelID,
		ModelName:        modelName,
		InputFingerprint: c.fingerprint(),
		Topics:           entries,
	}
	c.normalizeScope()
	return c.AIScope
}

// normalizeDomain 把一条站点配置规范成纯 host：去掉协议、路径、端口与大小写差异，
// 带协议/路径/通配符等非法输入直接报错，供保存期严格校验。
func normalizeDomain(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", fmt.Errorf("域名为空")
	}
	if strings.Contains(value, "://") {
		return "", fmt.Errorf("域名不能带协议：%q", raw)
	}
	if strings.ContainsAny(value, "/?#@\\") {
		return "", fmt.Errorf("域名只能是纯 host（不能带路径或查询）：%q", raw)
	}
	if strings.Contains(value, "*") {
		return "", fmt.Errorf("暂不支持通配符域名：%q", raw)
	}
	if strings.Contains(value, ":") {
		return "", fmt.Errorf("域名不能带端口：%q", raw)
	}
	host := strings.TrimSuffix(strings.ToLower(value), ".")
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return "", fmt.Errorf("域名至少包含两级：%q", raw)
	}
	for _, label := range labels {
		if label == "" {
			return "", fmt.Errorf("域名格式非法：%q", raw)
		}
		if strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return "", fmt.Errorf("域名格式非法：%q", raw)
		}
		for _, r := range label {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
				continue
			}
			return "", fmt.Errorf("域名格式非法：%q", raw)
		}
	}
	// 顶级域必须是字母，避免把 IP 或纯数字串当域名。
	for _, r := range labels[len(labels)-1] {
		if r < 'a' || r > 'z' {
			return "", fmt.Errorf("域名格式非法：%q", raw)
		}
	}
	return host, nil
}

// normalizeSiteDomains 规范化白名单列表：去重、保序、裁剪到上限，
// 同时回传被丢弃的非法项与超限标记，供 Validate 严格报错。
func normalizeSiteDomains(values []string) (domains, invalid []string, overflow bool) {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, raw := range values {
		domain, err := normalizeDomain(raw)
		if err != nil {
			invalid = append(invalid, strings.TrimSpace(raw))
			continue
		}
		if _, dup := seen[domain]; dup {
			continue
		}
		seen[domain] = struct{}{}
		out = append(out, domain)
	}
	if len(out) > maxSiteDomains {
		return out[:maxSiteDomains], invalid, true
	}
	return out, invalid, false
}

// removeString 从列表里去掉某个值（保留其余顺序）。
func removeString(values []string, target string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v == target {
			continue
		}
		out = append(out, v)
	}
	return out
}

