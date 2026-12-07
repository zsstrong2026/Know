package im

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

// recTodoFeedback is a stub feedback parser that records invocations and signals
// completion so the asynchronous trigger can be observed deterministically.
type recTodoFeedback struct {
	calls      atomic.Int32
	applied    bool
	askClarify string
	err        error
	done       chan struct{}
}

func (r *recTodoFeedback) HandleTodoFeedback(
	context.Context, uint64, string, string,
) (bool, string, error) {
	r.calls.Add(1)
	if r.done != nil {
		select {
		case r.done <- struct{}{}:
		default:
		}
	}
	return r.applied, r.askClarify, r.err
}

func (r *recTodoFeedback) called() int { return int(r.calls.Load()) }

func (r *recTodoFeedback) waitForCalled(t *testing.T) {
	t.Helper()
	select {
	case <-r.done:
	case <-time.After(2 * time.Second):
		t.Fatalf("feedback parser must be invoked, got %d call(s)", r.called())
	}
	if got := r.called(); got != 1 {
		t.Fatalf("want 1 call, got %d", got)
	}
}

func TestTodoFeedbackTriggerBoundInvokes(t *testing.T) {
	rec := &recTodoFeedback{applied: true, done: make(chan struct{}, 1)}
	s := &Service{todoFeedback: rec}

	s.triggerTodoFeedback(context.Background(), true, 1, "u1", "报表交了")

	rec.waitForCalled(t)
}

func TestTodoFeedbackTriggerUnboundSkips(t *testing.T) {
	rec := &recTodoFeedback{}
	s := &Service{todoFeedback: rec}

	s.triggerTodoFeedback(context.Background(), false, 1, "u1", "报表交了")

	time.Sleep(50 * time.Millisecond)
	if got := rec.called(); got != 0 {
		t.Fatalf("unbound user must skip feedback parsing, got %d call(s)", got)
	}
}

func TestTodoFeedbackTriggerEmptyTextSkips(t *testing.T) {
	for _, text := range []string{"", "   "} {
		rec := &recTodoFeedback{}
		s := &Service{todoFeedback: rec}

		s.triggerTodoFeedback(context.Background(), true, 1, "u1", text)

		time.Sleep(50 * time.Millisecond)
		if got := rec.called(); got != 0 {
			t.Fatalf("empty turn text %q must skip feedback parsing, got %d call(s)", text, got)
		}
	}
}

func TestTodoFeedbackTriggerNilSkips(t *testing.T) {
	s := &Service{}
	// Must not panic when the workbench assistant is not wired.
	s.triggerTodoFeedback(context.Background(), true, 1, "u1", "报表交了")
}

// An error or a clarification question must not propagate: the trigger only logs.
func TestTodoFeedbackTriggerSwallowsFailure(t *testing.T) {
	rec := &recTodoFeedback{
		applied:    false,
		askClarify: "哪一条？",
		err:        assertError{},
		done:       make(chan struct{}, 1),
	}
	s := &Service{todoFeedback: rec}

	s.triggerTodoFeedback(context.Background(), true, 1, "u1", "报表交了")

	rec.waitForCalled(t)
}

func TestWithTodoFeedbackInjects(t *testing.T) {
	rec := &recTodoFeedback{}
	s := (&Service{}).WithTodoFeedback(rec)
	if s.todoFeedback == nil {
		t.Fatal("WithTodoFeedback must inject the parser")
	}
}

// assertError is a minimal non-nil error for the swallow test.
type assertError struct{}

func (assertError) Error() string { return "boom" }
