package agent

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// 真正没有任何可见内容的收尾合成仍然必须报错：既没有正文，也没有推理可兜底。
func TestMaxIterationsRejectsEmptyFinalSynthesis(t *testing.T) {
	for _, content := range []string{"", " \n\t"} {
		t.Run(content, func(t *testing.T) {
			model := &finalSynthesisChat{}
			model.synthesize = func(
				context.Context, []chat.Message, *chat.ChatOptions,
			) (<-chan types.StreamResponse, error) {
				return finalSynthesisChunks(types.StreamResponse{
					ResponseType: types.ResponseTypeAnswer, Content: content, FinishReason: "stop", Done: true,
				}), nil
			}
			engine := newTestEngine(t, model, withMaxIterations(1))
			state := &types.AgentState{CurrentRound: 1, RoundSteps: []types.AgentStep{{Thought: "Collected evidence"}}}
			_, err := engine.executeLoop(t.Context(), state, "Summarize", emptyMessages(), nil, "session", "message")
			require.Error(t, err, "an empty final synthesis must not be reported as a successful answer")
			require.NotEmpty(t, state.FinalAnswer,
				"the existing synthesis error path must preserve a visible failure explanation")
		})
	}
}

// 端点把正文全写进推理通道时，收尾合成应退化为「用推理当回答」，而不是整轮失败。
func TestMaxIterationsFallsBackToReasoningWhenAnswerIsBlank(t *testing.T) {
	cases := []struct {
		name    string
		chunks  []types.StreamResponse
		want    string
		comment string
	}{
		{
			name: "独立的推理通道",
			chunks: []types.StreamResponse{
				{ResponseType: types.ResponseTypeThinking, Content: "先核对证据，"},
				{ResponseType: types.ResponseTypeThinking, Content: "再给出结论。"},
				{ResponseType: types.ResponseTypeAnswer, Content: "", FinishReason: "stop", Done: true},
			},
			want:    "先核对证据，再给出结论。",
			comment: "reasoning_content 有内容但正文为空",
		},
		{
			name: "内联 think 标签",
			chunks: []types.StreamResponse{
				{
					ResponseType: types.ResponseTypeAnswer,
					Content:      "<think>只有推理，没有正文。</think>",
					FinishReason: "stop", Done: true,
				},
			},
			want:    "只有推理，没有正文。",
			comment: "thinking 内联在 content 里",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			model := &finalSynthesisChat{}
			model.synthesize = func(
				context.Context, []chat.Message, *chat.ChatOptions,
			) (<-chan types.StreamResponse, error) {
				return finalSynthesisChunks(tc.chunks...), nil
			}
			engine := newTestEngine(t, model, withMaxIterations(1))
			state := &types.AgentState{CurrentRound: 1, RoundSteps: []types.AgentStep{{Thought: "Collected evidence"}}}
			_, err := engine.executeLoop(t.Context(), state, "Summarize", emptyMessages(), nil, "session", "message")
			require.NoError(t, err, tc.comment)
			require.Equal(t, tc.want, state.FinalAnswer)
		})
	}
}
