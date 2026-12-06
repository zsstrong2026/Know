package im

import (
	"context"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/event"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

// recMemory records ScheduleExtraction calls. The embedded interface satisfies
// the large MemoryService type; only ScheduleExtraction is ever called, so the
// nil embedded value is never dereferenced.
type recMemory struct {
	interfaces.MemoryService
	mu   sync.Mutex
	args [][3]string
	ctxs []context.Context
}

func (r *recMemory) ScheduleExtraction(ctx context.Context, sessionID, messageID, chatModelID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.args = append(r.args, [3]string{sessionID, messageID, chatModelID})
	r.ctxs = append(r.ctxs, ctx)
}

func (r *recMemory) callCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.args)
}

// firstArg returns the (sessionID, messageID, chatModelID) triple of the first
// recorded call, or zero values when nothing was recorded.
func (r *recMemory) firstArg() [3]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.args) == 0 {
		return [3]string{}
	}
	return r.args[0]
}

// memoryAllowed reports what the first recorded call's context said about the
// agent's memory switch.
func (r *recMemory) memoryAllowed() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.ctxs) == 0 {
		return true
	}
	return types.MemoryAllowedForAgent(r.ctxs[0])
}

func boolPtr(v bool) *bool { return &v }

// boundCtx is the identity withIMIdentity injects for a bound account: a real
// web user that is acting through IM.
func boundCtx() context.Context {
	return types.WithPrincipal(context.Background(), types.Principal{
		Type:      types.PrincipalWebUser,
		ID:        "user-a",
		ActingVia: "im:ch-1",
	})
}

// unboundCtx is the synthetic IM principal of a visitor without a binding.
func unboundCtx() context.Context {
	return types.WithPrincipal(context.Background(), types.Principal{
		Type: types.PrincipalIMUser,
		ID:   "42:ch-1:wechat:wx-2",
	})
}

// TestScheduleMemoryOnlyForBoundUser pins the gate: only a bound turn with a
// session and assistant message gets scheduled, and only once.
func TestScheduleMemoryOnlyForBoundUser(t *testing.T) {
	mem := &recMemory{}
	s := &Service{memoryService: mem}

	s.scheduleMemoryForBoundUser(context.Background(), true, "sess", "msg", "model", nil)
	require.Equal(t, 1, mem.callCount(), "bound turn should schedule once")
	require.Equal(t, [3]string{"sess", "msg", "model"}, mem.firstArg())

	s.scheduleMemoryForBoundUser(context.Background(), false, "sess-2", "msg-2", "", nil)
	require.Equal(t, 1, mem.callCount(), "unbound turn must not schedule")

	s.scheduleMemoryForBoundUser(context.Background(), true, "", "msg-3", "", nil)
	require.Equal(t, 1, mem.callCount(), "empty sessionID must not schedule")

	s.scheduleMemoryForBoundUser(context.Background(), true, "sess-4", "", "", nil)
	require.Equal(t, 1, mem.callCount(), "empty messageID must not schedule")
}

// TestScheduleMemoryRespectsAgentMemorySwitch proves the agent's memory opt-out
// reaches the extraction context, the same way Web's handler threads it in.
func TestScheduleMemoryRespectsAgentMemorySwitch(t *testing.T) {
	t.Run("nil inherits workspace setting", func(t *testing.T) {
		mem := &recMemory{}
		s := &Service{memoryService: mem}
		s.scheduleMemoryForBoundUser(context.Background(), true, "sess", "msg", "", nil)
		require.Equal(t, 1, mem.callCount())
		require.True(t, mem.memoryAllowed(), "absent preference must not disable memory")
	})

	t.Run("explicitly enabled stays allowed", func(t *testing.T) {
		mem := &recMemory{}
		s := &Service{memoryService: mem}
		s.scheduleMemoryForBoundUser(context.Background(), true, "sess", "msg", "", boolPtr(true))
		require.Equal(t, 1, mem.callCount())
		require.True(t, mem.memoryAllowed())
	})

	t.Run("explicitly disabled marks the extraction context", func(t *testing.T) {
		mem := &recMemory{}
		s := &Service{memoryService: mem}
		s.scheduleMemoryForBoundUser(context.Background(), true, "sess", "msg", "", boolPtr(false))
		require.Equal(t, 1, mem.callCount(), "the decision to skip belongs to the memory service")
		require.False(t, mem.memoryAllowed(), "disabled agent must reach extraction with memory disabled")
	})
}

// TestScheduleMemoryWithoutService proves an unwired service stays a no-op
// instead of panicking.
func TestScheduleMemoryWithoutService(t *testing.T) {
	s := &Service{}
	s.scheduleMemoryForBoundUser(context.Background(), true, "sess", "msg", "model", nil)
}

// TestRunQASchedulesMemoryAtCallSite drives runQA end-to-end so the wiring — not
// just the helper — is pinned: a bound turn records exactly one extraction, an
// unbound visitor none, and a memory-disabled agent reaches extraction disabled.
func TestRunQASchedulesMemoryAtCallSite(t *testing.T) {
	for _, tc := range []struct {
		name        string
		ctx         context.Context
		agent       *types.CustomAgent
		wantCalls   int
		wantAllowed bool
	}{
		{
			name:        "bound user schedules once",
			ctx:         boundCtx(),
			agent:       &types.CustomAgent{Config: types.CustomAgentConfig{ModelID: "model-1"}},
			wantCalls:   1,
			wantAllowed: true,
		},
		{
			name:        "unbound visitor does not schedule",
			ctx:         unboundCtx(),
			agent:       &types.CustomAgent{Config: types.CustomAgentConfig{ModelID: "model-1"}},
			wantCalls:   0,
			wantAllowed: true,
		},
		{
			name:        "memory-disabled agent schedules disabled",
			ctx:         boundCtx(),
			agent:       &types.CustomAgent{Config: types.CustomAgentConfig{ModelID: "model-1", MemoryEnabled: boolPtr(false)}},
			wantCalls:   1,
			wantAllowed: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mem := &recMemory{}
			service := &Service{
				sessionService: &fullOutputSessionService{order: &fullOutputOrder{}, answer: "answer"},
				messageService: &fullOutputMessageService{},
				streamManager:  &fullOutputStreamManager{},
				memoryService:  mem,
			}
			answer, err := service.runQA(
				tc.ctx, &types.Session{ID: "session-1"}, "question", tc.agent, nil, nil, nil, "user-key", nil,
			)
			require.NoError(t, err)
			require.Equal(t, "answer", answer)
			require.Equal(t, tc.wantCalls, mem.callCount())
			if tc.wantCalls > 0 {
				require.Equal(t, [3]string{"session-1", "assistant-message", "model-1"}, mem.firstArg())
				require.Equal(t, tc.wantAllowed, mem.memoryAllowed())
			}
		})
	}
}

// TestStreamPathSchedulesMemoryAtCallSite drives handleMessageStream with the
// same stub harness stream_exit_test.go uses, proving the streaming call site is
// wired and that a cancelled turn (user /stop) is never remembered.
func TestStreamPathSchedulesMemoryAtCallSite(t *testing.T) {
	t.Run("bound user schedules once", func(t *testing.T) {
		mem := &recMemory{}
		service := &Service{
			sessionService: &streamExitSessionService{run: func(ctx context.Context, bus *event.EventBus) error {
				return bus.Emit(ctx, event.Event{
					Type: event.EventAgentFinalAnswer,
					Data: event.AgentFinalAnswerData{Content: "answer", Done: true},
				})
			}},
			messageService: &fullOutputMessageService{},
			streamManager:  &fullOutputStreamManager{},
			memoryService:  mem,
		}
		agent := &types.CustomAgent{Config: types.CustomAgentConfig{ModelID: "model-1"}}
		err := service.handleMessageStream(
			boundCtx(), &IncomingMessage{Platform: PlatformFeishu, UserID: "user", Content: "question"},
			&types.Session{ID: "session-1"}, agent, nil, nil, nil, &recordingStreamSender{}, nil, "user-key", nil,
		)
		require.NoError(t, err)
		require.Equal(t, 1, mem.callCount())
		require.Equal(t, [3]string{"session-1", "assistant-message", "model-1"}, mem.firstArg())
		require.True(t, mem.memoryAllowed())
	})

	t.Run("unbound visitor does not schedule", func(t *testing.T) {
		mem := &recMemory{}
		service := &Service{
			sessionService: &streamExitSessionService{run: func(ctx context.Context, bus *event.EventBus) error {
				return bus.Emit(ctx, event.Event{
					Type: event.EventAgentFinalAnswer,
					Data: event.AgentFinalAnswerData{Content: "answer", Done: true},
				})
			}},
			messageService: &fullOutputMessageService{},
			streamManager:  &fullOutputStreamManager{},
			memoryService:  mem,
		}
		err := service.handleMessageStream(
			unboundCtx(), &IncomingMessage{Platform: PlatformFeishu, UserID: "user", Content: "question"},
			&types.Session{ID: "session-1"}, nil, nil, nil, nil, &recordingStreamSender{}, nil, "user-key", nil,
		)
		require.NoError(t, err)
		require.Equal(t, 0, mem.callCount(), "unbound visitor must not write memory")
	})

	t.Run("cancelled turn is skipped", func(t *testing.T) {
		mem := &recMemory{}
		service := &Service{
			sessionService: &streamExitSessionService{run: func(ctx context.Context, _ *event.EventBus) error {
				<-ctx.Done()
				return ctx.Err()
			}},
			messageService: &fullOutputMessageService{},
			streamManager:  &fullOutputStreamManager{},
			memoryService:  mem,
		}
		ctx, cancel := context.WithCancel(boundCtx())
		defer cancel()
		returned := make(chan error, 1)
		go func() {
			returned <- service.handleMessageStream(
				ctx, &IncomingMessage{Platform: PlatformFeishu, UserID: "user", Content: "question"},
				&types.Session{ID: "session-1"}, nil, nil, nil, nil, &recordingStreamSender{}, nil, "user-key", nil,
			)
		}()
		cancel()
		require.NoError(t, <-returned)
		require.Equal(t, 0, mem.callCount(), "a /stop-cancelled turn must not be remembered")
	})
}

// TestIsBoundUser pins how the gate reads identity from ctx.
func TestIsBoundUser(t *testing.T) {
	require.False(t, isBoundUser(context.Background()))

	bound := types.WithPrincipal(context.Background(), types.Principal{
		Type:      types.PrincipalWebUser,
		ID:        "user-a",
		ActingVia: "im:ch-1",
	})
	require.True(t, isBoundUser(bound), "web user acting via IM is bound")

	imPrincipal := types.WithPrincipal(context.Background(), types.Principal{
		Type: types.PrincipalIMUser,
		ID:   "42:ch-1:wechat:wx-2",
	})
	require.False(t, isBoundUser(imPrincipal), "synthetic IM principal is unbound")

	webDirect := types.WithPrincipal(context.Background(), types.Principal{
		Type: types.PrincipalWebUser,
		ID:   "user-a",
	})
	require.False(t, isBoundUser(webDirect), "direct web user is not acting via IM")
}
