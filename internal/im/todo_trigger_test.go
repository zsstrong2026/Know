package im

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// recTodo is a stub recogniser that records invocations and signals completion
// so the asynchronous trigger can be observed deterministically. The counter is
// atomic because IdentifyIMTodo runs on the trigger's goroutine.
type recTodo struct {
	calls   atomic.Int32
	created bool
	done    chan struct{}
}

func (r *recTodo) IdentifyIMTodo(context.Context, uint64, string, string, string, string) (bool, error) {
	r.calls.Add(1)
	if r.done != nil {
		select {
		case r.done <- struct{}{}:
		default:
		}
	}
	return r.created, nil
}

func (r *recTodo) called() int { return int(r.calls.Load()) }

// waitForCalled blocks until one invocation has been observed or the deadline
// expires, keeping the goroutine-based trigger deterministic.
func (r *recTodo) waitForCalled(t *testing.T) {
	t.Helper()
	select {
	case <-r.done:
	case <-time.After(2 * time.Second):
		t.Fatalf("identify must be invoked, got %d call(s)", r.called())
	}
	if got := r.called(); got != 1 {
		t.Fatalf("want 1 call, got %d", got)
	}
}

func TestTodoTriggerBoundInvokes(t *testing.T) {
	rec := &recTodo{created: true, done: make(chan struct{}, 1)}
	s := &Service{todoIdentifier: rec}

	s.triggerTodoIdentify(context.Background(), true, 1, "u1", "", "agent", "提醒我交报表")

	rec.waitForCalled(t)
}

func TestTodoTriggerUnboundSkips(t *testing.T) {
	rec := &recTodo{}
	s := &Service{todoIdentifier: rec}

	s.triggerTodoIdentify(context.Background(), false, 1, "u1", "", "agent", "提醒我交报表")

	// Give a hypothetical goroutine a chance to fire before asserting silence.
	time.Sleep(50 * time.Millisecond)
	if got := rec.called(); got != 0 {
		t.Fatalf("unbound user must skip identification, got %d call(s)", got)
	}
}

func TestTodoTriggerEmptyTextSkips(t *testing.T) {
	for _, text := range []string{"", "   "} {
		rec := &recTodo{}
		s := &Service{todoIdentifier: rec}

		s.triggerTodoIdentify(context.Background(), true, 1, "u1", "", "agent", text)

		time.Sleep(50 * time.Millisecond)
		if got := rec.called(); got != 0 {
			t.Fatalf("empty turn text %q must skip identification, got %d call(s)", text, got)
		}
	}
}

func TestTodoTriggerNilIdentifierSkips(t *testing.T) {
	s := &Service{}
	// Must not panic when the workbench assistant is not wired.
	s.triggerTodoIdentify(context.Background(), true, 1, "u1", "", "agent", "提醒我交报表")
}

func TestWithTodoIdentifierInjects(t *testing.T) {
	rec := &recTodo{}
	s := (&Service{}).WithTodoIdentifier(rec)
	if s.todoIdentifier == nil {
		t.Fatal("WithTodoIdentifier must inject the recogniser")
	}
}
