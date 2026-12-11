package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/datasource/connector/topicsearch"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// scopeChatModel 是可控返回内容的假模型。
type scopeChatModel struct {
	content string
	err     error
}

func (m *scopeChatModel) Chat(
	_ context.Context, _ []chat.Message, _ *chat.ChatOptions,
) (*types.ChatResponse, error) {
	if m.err != nil {
		return nil, m.err
	}
	return &types.ChatResponse{Content: m.content}, nil
}

func (*scopeChatModel) ChatStream(
	context.Context, []chat.Message, *chat.ChatOptions,
) (<-chan types.StreamResponse, error) {
	panic("范围解析必须使用非流式对话")
}

func (*scopeChatModel) GetModelName() string { return "默认对话模型" }
func (*scopeChatModel) GetModelID() string   { return "model-default" }

// scopeModels 是只实现解析所需方法的模型服务假件。
type scopeModels struct {
	interfaces.ModelService
	model  *scopeChatModel
	models []*types.Model
}

func (m *scopeModels) ListModels(context.Context) ([]*types.Model, error) {
	if m.models != nil {
		return m.models, nil
	}
	return []*types.Model{{ID: "model-default", Type: types.ModelTypeKnowledgeQA}}, nil
}

func (m *scopeModels) GetChatModel(_ context.Context, _ string) (chat.Chat, error) {
	if m.model == nil {
		return nil, errors.New("no model")
	}
	return m.model, nil
}

// scopeInput 构造一次最小解析请求。
func scopeInput() TopicScopeInput {
	return TopicScopeInput{Topics: []string{"RAG"}, SiteDomains: []string{"example.com"}, ProviderID: "p-1", MaxResultsPerTopic: 5}
}

func TestTopicScopeParseBuildsScope(t *testing.T) {
	content := "```json\n{\"topics\":[{\"topic\":\"RAG\",\"queries\":[\"RAG 变体\",\"检索增强生成\"],\"exclude_domains\":[\"csdn.net\"]}]}\n```"
	svc := NewTopicScopeService(&scopeModels{model: &scopeChatModel{content: content}})
	scope, err := svc.Parse(context.Background(), scopeInput())
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if scope.ModelID != "model-default" || scope.ModelName != "默认对话模型" {
		t.Fatalf("model = %q/%q, want 默认对话模型", scope.ModelID, scope.ModelName)
	}
	if len(scope.Topics) != 1 || scope.Topics[0].Topic != "RAG" {
		t.Fatalf("topics = %+v", scope.Topics)
	}
	if got := scope.Topics[0].Queries; len(got) != 3 || got[0] != "RAG" {
		t.Fatalf("queries = %v, want 原始主题位于首位", got)
	}
	if len(scope.Topics[0].ExcludeDomains) != 1 || scope.Topics[0].ExcludeDomains[0] != "csdn.net" {
		t.Fatalf("exclude_domains = %v", scope.Topics[0].ExcludeDomains)
	}
	want := topicsearch.InputFingerprint([]string{"RAG"}, []string{"example.com"}, "p-1", 5)
	if scope.InputFingerprint != want {
		t.Fatalf("fingerprint = %q, want %q", scope.InputFingerprint, want)
	}
}

func TestTopicScopeParseCapsQueriesPerTopic(t *testing.T) {
	content := `{"topics":[{"topic":"RAG","queries":["RAG","q1","q2","q3","q4","q5","q6","q7"]}]}`
	svc := NewTopicScopeService(&scopeModels{model: &scopeChatModel{content: content}})
	scope, err := svc.Parse(context.Background(), scopeInput())
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if got := len(scope.Topics[0].Queries); got != topicsearch.QueriesPerTopicLimit() {
		t.Fatalf("queries = %d, want capped at %d", got, topicsearch.QueriesPerTopicLimit())
	}
}

func TestTopicScopeParseRejectsBadInput(t *testing.T) {
	svc := NewTopicScopeService(&scopeModels{model: &scopeChatModel{content: `{"topics":[]}`}})
	cases := map[string]TopicScopeInput{
		"no topics":     {Topics: nil},
		"bad domain":    {Topics: []string{"RAG"}, SiteDomains: []string{"https://example.com"}},
		"domain scheme": {Topics: []string{"RAG"}, SiteDomains: []string{"example.com/a"}},
	}
	for name, input := range cases {
		if _, err := svc.Parse(context.Background(), input); err == nil {
			t.Fatalf("%s: Parse() error = nil, want rejection", name)
		}
	}

	tooManyDomains := make([]string, 0, topicsearch.SiteDomainsLimit()+1)
	for i := 0; i <= topicsearch.SiteDomainsLimit(); i++ {
		tooManyDomains = append(tooManyDomains, "d"+strings.Repeat("x", i+1)+".com")
	}
	if _, err := svc.Parse(context.Background(), TopicScopeInput{
		Topics: []string{"RAG"}, SiteDomains: tooManyDomains,
	}); err == nil {
		t.Fatal("Parse() error = nil, want 站点超限报错")
	}
}

func TestTopicScopeParseSurfacesModelFailures(t *testing.T) {
	t.Run("模型报错", func(t *testing.T) {
		svc := NewTopicScopeService(&scopeModels{model: &scopeChatModel{err: errors.New("upstream 500")}})
		if _, err := svc.Parse(context.Background(), scopeInput()); err == nil {
			t.Fatal("Parse() error = nil, want wrapped model error")
		}
	})
	t.Run("空响应", func(t *testing.T) {
		svc := NewTopicScopeService(&scopeModels{model: &scopeChatModel{content: "   "}})
		if _, err := svc.Parse(context.Background(), scopeInput()); err == nil {
			t.Fatal("Parse() error = nil, want empty response error")
		}
	})
	t.Run("非 JSON", func(t *testing.T) {
		svc := NewTopicScopeService(&scopeModels{model: &scopeChatModel{content: "抱歉我无法解析"}})
		if _, err := svc.Parse(context.Background(), scopeInput()); err == nil {
			t.Fatal("Parse() error = nil, want JSON decode error")
		}
	})
	t.Run("无可用模型", func(t *testing.T) {
		svc := NewTopicScopeService(&scopeModels{models: []*types.Model{}})
		if _, err := svc.Parse(context.Background(), scopeInput()); err == nil {
			t.Fatal("Parse() error = nil, want missing model error")
		}
	})
}
