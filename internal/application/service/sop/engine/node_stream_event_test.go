package engine

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/application/service/sop/executor"
	"github.com/Tencent/WeKnora/internal/types"
)

// emittingProvider 在执行中吐一条 text_delta，用来验证执行器事件是否被广播。
type emittingProvider struct{}

func (e *emittingProvider) Kind() string { return "platform_agent" }

func (e *emittingProvider) Prepare(context.Context, *types.SopNode, string) error { return nil }

func (e *emittingProvider) Execute(
	ctx context.Context, tb executor.TaskBook, opts executor.ExecOptions,
) (executor.ExecResult, error) {
	if opts.Emit != nil {
		opts.Emit(executor.StreamEvent{Type: executor.StreamEventTextDelta, Text: "hello"})
	}
	return executor.ExecResult{Output: "ok", GateResult: types.SopGatePass}, nil
}

func (e *emittingProvider) Cancel(context.Context) error { return nil }

// 执行器的实时输出必须经 EventSink 广播出去：只落盘不广播会让前端「实时输出」
// 永远空白（text_delta / tool_call 一条都到不了 SSE）。
func TestNodeEmitsStreamEventsToSink(t *testing.T) {
	e, _, _ := newTestEngine(t)
	var mu sync.Mutex
	var events []executor.StreamEvent
	e.deps.EventSink = func(_ string, ev executor.StreamEvent) {
		if ev.Type == executor.StreamEventTextDelta {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		}
	}

	e.deps.Registry.Register(&emittingProvider{})
	def := types.SopDefinition{Nodes: []types.SopNode{{
		ID: "n1", Name: "实现", Type: "agent",
		Executor: types.SopNodeExecutor{Kind: "platform_agent", AgentID: "a"},
	}}}
	run := startRun(t, e, def)
	e.Advance(context.Background(), run.ID)

	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(events) > 0
	}, 5*time.Second, 20*time.Millisecond, "执行器的 text_delta 必须广播给 SSE 订阅方")

	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, "hello", events[0].Text)
	// 引擎要回填节点归属，前端才能按节点分流
	require.Equal(t, "n1", events[0].NodeID)
}
