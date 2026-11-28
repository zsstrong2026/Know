package meetingrecording

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
)

// stubChatModels 只实现 chatModelProvider 里被 resolveChatModelID 用到的两个方法。
// GetChatModel 返回 nil 即可：本组用例只验证「选了哪个 ID」，不真的调模型。
type stubChatModels struct {
	models []*types.Model
	err    error
}

func (s *stubChatModels) ListModels(context.Context) ([]*types.Model, error) {
	if s.err != nil {
		return nil, s.err
	}
	return s.models, nil
}

func (s *stubChatModels) GetChatModel(context.Context, string) (chat.Chat, error) {
	return nil, nil
}

// 对话模型的回退顺序必须与工作台 AI / 洞察同口径：
// 记录上钉住的 > is_default > 任意一个可用 KnowledgeQA。
// 只认 is_default 会让「配了模型但没勾默认」的租户在会议纪要上直接失败。
func TestResolveChatModelIDPrefersPinnedThenDefaultThenFallback(t *testing.T) {
	embedding := &types.Model{ID: "emb", Type: types.ModelTypeEmbedding}
	chatA := &types.Model{ID: "chat-a", Name: "chat-a", Type: types.ModelTypeKnowledgeQA}
	chatDefault := &types.Model{ID: "chat-default", Name: "chat-default", Type: types.ModelTypeKnowledgeQA, IsDefault: true}

	cases := []struct {
		name   string
		pinned string
		models []*types.Model
		want   string
	}{
		{
			name:   "钉住的模型优先于一切",
			pinned: "pinned-model",
			models: []*types.Model{embedding, chatDefault},
			want:   "pinned-model",
		},
		{
			name:   "没有钉住时用 is_default",
			models: []*types.Model{embedding, chatA, chatDefault},
			want:   "chat-default",
		},
		{
			name:   "没有 is_default 时退到任意可用对话模型",
			models: []*types.Model{embedding, chatA},
			want:   "chat-a",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &Service{models: &stubChatModels{models: tc.models}}
			got, err := svc.resolveChatModelID(context.Background(), &types.MeetingRecording{ChatModelID: tc.pinned})
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestResolveChatModelIDFailsWhenNoChatModel(t *testing.T) {
	// 只有 embedding：纪要确实无法生成，必须报错让上层落 summary_failed，
	// 而不是拿一个 embedding 模型去当 chat 用。
	svc := &Service{models: &stubChatModels{models: []*types.Model{
		{ID: "emb", Type: types.ModelTypeEmbedding},
	}}}
	_, err := svc.resolveChatModelID(context.Background(), &types.MeetingRecording{})
	require.Error(t, err)
}
