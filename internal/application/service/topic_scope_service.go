package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/datasource/connector/topicsearch"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const (
	// topicScopeTimeout 是 AI 范围解析的单次调用超时。
	topicScopeTimeout = 60 * time.Second
	// topicScopeMaxTopics 是单次解析允许的主题数上限（与 connector 保持一致）。
	topicScopeMaxTopics = 20
	// topicScopeMaxCompletionTokens 限制解析结果的生成长度，避免超长截断。
	topicScopeMaxCompletionTokens = 1600
)

// TopicScopeInput 是一次范围解析请求（全部来自前端表单，非敏感）。
type TopicScopeInput struct {
	Topics             []string
	SiteDomains        []string
	ProviderID         string
	MaxResultsPerTopic int
	Language           string
}

// TopicScopeService 用工作区默认模型把「主题 + 站点白名单」解析成具体检索范围。
// 只产出查询变体与排除域名，绝不新增站点（站点白名单是用户的硬约束）。
type TopicScopeService struct {
	models interfaces.ModelService
}

// NewTopicScopeService creates the topic scope service.
func NewTopicScopeService(models interfaces.ModelService) *TopicScopeService {
	return &TopicScopeService{models: models}
}

// Parse 调用默认模型解析范围，返回可直接落库的 ai_scope 结构。
func (s *TopicScopeService) Parse(
	ctx context.Context, input TopicScopeInput,
) (*topicsearch.Scope, error) {
	topics := dedupeNonEmpty(input.Topics)
	if len(topics) == 0 {
		return nil, fmt.Errorf("至少需要一个主题")
	}
	if len(topics) > topicScopeMaxTopics {
		return nil, fmt.Errorf("主题最多 %d 个", topicScopeMaxTopics)
	}
	domains, err := normalizeScopeDomains(input.SiteDomains)
	if err != nil {
		return nil, err
	}

	model, err := s.chatModel(ctx)
	if err != nil {
		return nil, err
	}

	callCtx, cancel := context.WithTimeout(ctx, topicScopeTimeout)
	defer cancel()
	resp, err := model.Chat(callCtx, buildScopeMessages(topics, domains, input.Language), &chat.ChatOptions{
		Temperature:         0.3,
		MaxCompletionTokens: topicScopeMaxCompletionTokens,
	})
	if err != nil {
		return nil, fmt.Errorf("调用模型失败：%w", err)
	}
	if resp == nil || strings.TrimSpace(resp.Content) == "" {
		return nil, fmt.Errorf("模型未返回解析结果")
	}

	entries, err := decodeScopeEntries(resp.Content)
	if err != nil {
		return nil, err
	}
	scope := topicsearch.BuildScope(
		model.GetModelID(), model.GetModelName(),
		topics, domains, input.ProviderID, input.MaxResultsPerTopic, entries,
	)
	if scope == nil {
		return nil, fmt.Errorf("模型未返回可用结果")
	}
	return scope, nil
}

// chatModel 取工作区默认聊天模型：默认 KnowledgeQA 优先，没有默认则取第一个。
func (s *TopicScopeService) chatModel(ctx context.Context) (chat.Chat, error) {
	if s.models == nil {
		return nil, fmt.Errorf("工作区未配置可用模型")
	}
	models, err := s.models.ListModels(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取模型列表失败：%w", err)
	}
	var fallback *types.Model
	for _, m := range models {
		if m == nil || m.Type != types.ModelTypeKnowledgeQA {
			continue
		}
		if m.IsDefault {
			if model, getErr := s.models.GetChatModel(ctx, m.ID); getErr == nil && model != nil {
				return model, nil
			}
		}
		if fallback == nil {
			fallback = m
		}
	}
	if fallback == nil {
		return nil, fmt.Errorf("工作区未配置可用的对话模型")
	}
	model, err := s.models.GetChatModel(ctx, fallback.ID)
	if err != nil || model == nil {
		return nil, fmt.Errorf("加载对话模型失败")
	}
	return model, nil
}

// normalizeScopeDomains 校验并规范化站点白名单，任一条非法即整体报错（保存期严格口径）。
func normalizeScopeDomains(values []string) ([]string, error) {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		domain, err := topicsearch.NormalizeSiteDomain(value)
		if err != nil {
			return nil, err
		}
		if _, dup := seen[domain]; dup {
			continue
		}
		seen[domain] = struct{}{}
		out = append(out, domain)
	}
	if len(out) > topicsearch.SiteDomainsLimit() {
		return nil, fmt.Errorf("站点最多 %d 个", topicsearch.SiteDomainsLimit())
	}
	return out, nil
}

// dedupeNonEmpty 去空白、去重并保序。
func dedupeNonEmpty(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

// scopePayload 是模型必须返回的 JSON 结构。
type scopePayload struct {
	Topics []struct {
		Topic          string   `json:"topic"`
		Queries        []string `json:"queries"`
		ExcludeDomains []string `json:"exclude_domains"`
	} `json:"topics"`
}

// buildScopeMessages 构造解析提示词：严格 JSON 输出、原始主题必在、不得新增站点。
func buildScopeMessages(topics, domains []string, language string) []chat.Message {
	lang := strings.TrimSpace(language)
	if lang == "" {
		lang = "zh-CN"
	}
	system := "你是检索范围规划助手。根据用户给出的主题和可选的站点白名单，" +
		"生成更具体的检索式与需要排除的域名，仅通过 JSON 输出，不要任何解释、不要 markdown 代码块。"
	user := fmt.Sprintf(`输出语言：%s
输入：
- 主题列表：%s
- 站点白名单（用户硬约束）：%s

要求：
1. 输出 JSON，结构为 {"topics":[{"topic":"原始主题","queries":["查询1","查询2"],"exclude_domains":["example.com"]}]}。
2. topics 必须与输入主题一一对应，topic 字段原样复制，不要新增主题。
3. queries 必须以原始主题本身作为第一条，再追加最多 %d 条更具体的检索式（同义词、英文写法、限定词）。
4. exclude_domains 只填内容农场、镜像聚合等低质量站点，最多 5 个，必须是纯域名（如 csdn.net）。
5. 无论输入是否给出站点白名单，都不得输出或假设任何站点范围；不要输出 query 里的 site: 语法。
6. 无法判断时返回空数组，不要编造。`, lang, strings.Join(topics, "、"), joinOrDash(domains),
		topicsearch.QueriesPerTopicLimit()-1)
	return []chat.Message{
		{Role: "system", Content: system},
		{Role: "user", Content: user},
	}
}

// joinOrDash 把域名列表拼成提示词片段，空列表用占位符避免模型误解。
func joinOrDash(values []string) string {
	if len(values) == 0 {
		return "（未指定，表示不限站点）"
	}
	return strings.Join(values, "、")
}

// decodeScopeEntries 解析模型返回的 JSON，容忍前后多余文本与代码块围栏。
func decodeScopeEntries(content string) ([]topicsearch.ScopeTopic, error) {
	payload, err := extractJSONObject(content)
	if err != nil {
		return nil, err
	}
	var parsed scopePayload
	if err := json.Unmarshal([]byte(payload), &parsed); err != nil {
		return nil, fmt.Errorf("解析结果不是合法 JSON")
	}
	entries := make([]topicsearch.ScopeTopic, 0, len(parsed.Topics))
	for _, item := range parsed.Topics {
		entries = append(entries, topicsearch.ScopeTopic{
			Topic:          item.Topic,
			Queries:        item.Queries,
			ExcludeDomains: item.ExcludeDomains,
		})
	}
	return entries, nil
}

// extractJSONObject 截取第一个 { 到最后一个 } 之间的内容。
func extractJSONObject(content string) (string, error) {
	start := strings.Index(content, "{")
	end := strings.LastIndex(content, "}")
	if start < 0 || end <= start {
		return "", fmt.Errorf("模型未返回 JSON 结果")
	}
	return content[start : end+1], nil
}
