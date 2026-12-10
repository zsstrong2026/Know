package profile

import (
	"context"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// tenantModel 是按租户懒解析默认问答模型并调用它的 ChatModel 适配器。
//
// 为什么需要它：画像刷新跑在后台 Job 里，没有请求级的租户上下文；
// 而 ModelService 的 ListModels/GetChatModel 依赖 ctx 里的 tenantID。
// 这里在每次调用时把 state 带来的 tenantID 注入 ctx，再解析默认模型。
type tenantModel struct {
	models    interfaces.ModelService
	tenantID  uint64
}

// NewTenantModel 构造按租户的模型适配器。
func NewTenantModel(models interfaces.ModelService, tenantID uint64) ChatModel {
	return &tenantModel{models: models, tenantID: tenantID}
}

func (m *tenantModel) Chat(ctx context.Context, messages []chat.Message, opts *chat.ChatOptions) (*types.ChatResponse, error) {
	if m == nil || m.models == nil {
		return nil, nil
	}
	ctx = context.WithValue(ctx, types.TenantIDContextKey, m.tenantID)
	model, err := m.defaultChat(ctx)
	if err != nil || model == nil {
		return nil, err
	}
	return model.Chat(ctx, messages, opts)
}

func (m *tenantModel) defaultChat(ctx context.Context) (chat.Chat, error) {
	list, err := m.models.ListModels(ctx)
	if err != nil {
		return nil, err
	}
	// 优先默认的问答模型，其次任意问答模型。
	var fallback *types.Model
	for _, mm := range list {
		if mm.Type != types.ModelTypeKnowledgeQA {
			continue
		}
		if mm.IsDefault {
			if c, err := m.models.GetChatModel(ctx, mm.ID); err == nil && c != nil {
				return c, nil
			}
		}
		if fallback == nil {
			fallback = mm
		}
	}
	if fallback != nil {
		return m.models.GetChatModel(ctx, fallback.ID)
	}
	return nil, nil
}
