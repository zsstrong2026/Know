package hitl

import (
	"context"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestBroker_PromptCreatedHookCalledAfterEmit(t *testing.T) {
	b := newTestBroker(NewMemoryStore())
	created := make(chan *types.AgentPrompt, 1)
	b.SetPromptCreatedHook(func(_ context.Context, p *types.AgentPrompt) {
		created <- p
	})

	out, err := b.Await(context.Background(), testSpec(5*time.Second,
		func(_ context.Context, p *types.AgentPrompt) error {
			go func() { require.NoError(t, resolveErr(context.Background(), b, answer(p.ID, "blue"))) }()
			return nil
		}))
	require.NoError(t, err)
	require.True(t, out.Answered)

	select {
	case got := <-created:
		require.Equal(t, out.Prompt.ID, got.ID)
		require.Equal(t, types.AgentPromptPending, got.Status)
	case <-time.After(time.Second):
		t.Fatal("prompt created hook was not called")
	}
}
