package im

import (
	"context"
	"sync"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/require"
)

// recMemory records ScheduleExtraction calls. The embedded interface satisfies
// the large MemoryService type; only ScheduleExtraction is ever called, so the
// nil embedded value is never dereferenced.
type recMemory struct {
	interfaces.MemoryService
	mu    sync.Mutex
	calls int
	args  []string
}

func (r *recMemory) ScheduleExtraction(_ context.Context, sessionID, messageID, chatModelID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	r.args = append(r.args, sessionID, messageID, chatModelID)
}

func (r *recMemory) callCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

// TestScheduleMemoryOnlyForBoundUser pins the gate: only a bound turn with a
// session and assistant message gets scheduled, and only once.
func TestScheduleMemoryOnlyForBoundUser(t *testing.T) {
	mem := &recMemory{}
	s := &Service{memoryService: mem}

	s.scheduleMemoryForBoundUser(context.Background(), true, "sess", "msg", "model")
	require.Equal(t, 1, mem.callCount(), "bound turn should schedule once")
	require.Equal(t, []string{"sess", "msg", "model"}, mem.args)

	s.scheduleMemoryForBoundUser(context.Background(), false, "sess-2", "msg-2", "")
	require.Equal(t, 1, mem.callCount(), "unbound turn must not schedule")

	s.scheduleMemoryForBoundUser(context.Background(), true, "", "msg-3", "")
	require.Equal(t, 1, mem.callCount(), "empty sessionID must not schedule")

	s.scheduleMemoryForBoundUser(context.Background(), true, "sess-4", "", "")
	require.Equal(t, 1, mem.callCount(), "empty messageID must not schedule")
}

// TestScheduleMemoryWithoutService proves an unwired service stays a no-op
// instead of panicking.
func TestScheduleMemoryWithoutService(t *testing.T) {
	s := &Service{}
	s.scheduleMemoryForBoundUser(context.Background(), true, "sess", "msg", "model")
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
