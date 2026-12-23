// handlers_test.go exercises immediate handler delivery (D3, D7, D34-D35)
// at the engine's own scheduling level: Task.Handlers and Task.deliver,
// independent of package tasks's loading and scope resolution, which
// handlers_run_test.go in package tasks covers instead.

package engine

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/tasks/exchange"
)

// recordingHandlerModule logs every host it ran Execute for, so a test
// can assert a handler ran, how many times, and in what order relative
// to other events.
type recordingHandlerModule struct {
	mu   sync.Mutex
	runs []string
}

func (m *recordingHandlerModule) record(host string) {
	m.mu.Lock()
	m.runs = append(m.runs, host)
	m.mu.Unlock()
}

func (m *recordingHandlerModule) Runs() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.runs))
	copy(out, m.runs)
	return out
}

func (m *recordingHandlerModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}
func (m *recordingHandlerModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *recordingHandlerModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *recordingHandlerModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *recordingHandlerModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	host, _ := vars["host"].(string)
	m.record(host)
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Executed
	return resp, nil
}

// blockingUntilReleasedModule blocks in Query until release closes, then
// reports IsMatched - unlike the shared blockingModule fake, whose own
// Execute panics by design, this one is safe to let run to completion.
type blockingUntilReleasedModule struct {
	release chan struct{}
}

func (m *blockingUntilReleasedModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-m.release:
		return &exchange.TaskRequest{Type: exchange.IsMatched}, nil
	}
}
func (m *blockingUntilReleasedModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *blockingUntilReleasedModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *blockingUntilReleasedModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *blockingUntilReleasedModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

func hostVarsAdmit() func(ctx context.Context, h *Host, item any) (func(), error) {
	return func(ctx context.Context, h *Host, item any) (func(), error) {
		h.Vars = map[string]interface{}{"host": h.Name}
		return func() {}, nil
	}
}

// TestHandlerStartsOnFastHostWhileSlowHostStillBlocked proves D34: an
// immediate handler begins on a host as soon as that host's own
// triggering task finishes, without waiting for a slower peer still
// working on the same task - yet the play's own next-task barrier still
// holds for every host (D7's "before the next ordinary task" bound is per
// host, not a license to skip the barrier entirely).
func TestHandlerStartsOnFastHostWhileSlowHostStillBlocked(t *testing.T) {
	hosts := newHosts("fast", "slow")
	slowBlock := &blockingUntilReleasedModule{release: make(chan struct{})}
	trigger := &perHostModule{verdict: exchange.Execute, succeeded: exchange.Executed}
	handler := &recordingHandlerModule{}
	next := &recordingHandlerModule{}

	triggerTask := Task{
		Name:   "trigger",
		Module: chooseModule(trigger, slowBlock),
		Admit:  hostVarsAdmit(),
		Handlers: func(ctx context.Context, h *Host) ([]Task, error) {
			if h.Name != "fast" {
				return nil, nil
			}
			return []Task{{Name: "handler", Module: handler, Admit: hostVarsAdmit()}}, nil
		},
	}
	nextTask := Task{Name: "next", Module: next, Admit: hostVarsAdmit()}

	done := make(chan map[string]error, 1)
	go func() {
		done <- Run(context.Background(), hosts, []Task{triggerTask, nextTask}, Options{Forks: 2, Strategy: TaskOrder}, func(TaskOutcome) {})
	}()

	// The fast host's handler must run while slow is still blocked in its
	// own Query - proving delivery never waits on an unrelated host.
	deadline := time.Now().Add(2 * time.Second)
	for len(handler.Runs()) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if got := handler.Runs(); len(got) != 1 || got[0] != "fast" {
		t.Fatalf("handler ran %v before slow unblocked, want exactly one run on \"fast\"", got)
	}
	if got := next.Runs(); len(got) != 0 {
		t.Fatalf("next ran %v while slow is still blocked, want none - the task barrier must still hold", got)
	}

	close(slowBlock.release)
	failed := <-done
	if len(failed) != 0 {
		t.Fatalf("failed = %v, want none", failed)
	}
	if got := next.Runs(); len(got) != 2 {
		t.Fatalf("next ran %v after the barrier released, want both hosts", got)
	}
}

// chooseModule dispatches to fastModule for "fast" and slowModule for
// everyone else, so one Task can drive two different fakes per host.
func chooseModule(fastModule *perHostModule, slowModule *blockingUntilReleasedModule) Module {
	return &routedModule{fast: fastModule, slow: slowModule}
}

type routedModule struct {
	fast *perHostModule
	slow *blockingUntilReleasedModule
}

func (m *routedModule) route(vars map[string]interface{}) Module {
	if host, _ := vars["host"].(string); host == "fast" {
		return m.fast
	}
	return m.slow
}

func (m *routedModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return m.route(vars).Query(ctx, conn, vars)
}
func (m *routedModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.route(vars).Create(ctx, conn, req, vars)
}
func (m *routedModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.route(vars).Modify(ctx, conn, req, vars)
}
func (m *routedModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.route(vars).Remove(ctx, conn, req, vars)
}
func (m *routedModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.route(vars).Execute(ctx, conn, req, vars)
}

// TestHandlerFailureDropsHostAndSkipsOutstandingWork proves D7: an
// unhandled handler failure uses the normal failure policy, dropping its
// host from the rest of the play, so a later task never runs on it.
func TestHandlerFailureDropsHostAndSkipsOutstandingWork(t *testing.T) {
	hosts := newHosts("solo")
	trigger := &fakeModule{verdict: exchange.Execute, respType: exchange.Executed}
	brokenHandler := &fakeModule{verdict: exchange.Execute, failWith: errAlways}
	next := &recordingHandlerModule{}

	triggerTask := Task{
		Name:   "trigger",
		Module: trigger,
		Admit:  hostVarsAdmit(),
		Handlers: func(ctx context.Context, h *Host) ([]Task, error) {
			return []Task{{Name: "broken handler", Module: brokenHandler, Admit: hostVarsAdmit()}}, nil
		},
	}
	nextTask := Task{Name: "next", Module: next, Admit: hostVarsAdmit()}

	failed := Run(context.Background(), hosts, []Task{triggerTask, nextTask}, Options{Forks: 1, Strategy: TaskOrder}, func(TaskOutcome) {})
	if len(failed) != 1 {
		t.Fatalf("failed = %v, want exactly the one host an unhandled handler failure drops", failed)
	}
	if got := next.Runs(); len(got) != 0 {
		t.Fatalf("next ran %v on a host a handler failure already dropped, want none", got)
	}
}

// TestHandlerOneForkSameTargetReentryNeverDeadlocks proves D35: with a
// single fork, a handler dispatched on the same host the triggering task
// just ran on reacquires capacity cleanly instead of deadlocking against
// a permit the triggering attempt never releases late.
func TestHandlerOneForkSameTargetReentryNeverDeadlocks(t *testing.T) {
	hosts := newHosts("solo")
	trigger := &fakeModule{verdict: exchange.Execute, respType: exchange.Executed}
	handler := &recordingHandlerModule{}

	triggerTask := Task{
		Name:   "trigger",
		Module: trigger,
		Admit:  hostVarsAdmit(),
		Handlers: func(ctx context.Context, h *Host) ([]Task, error) {
			return []Task{{Name: "handler", Module: handler, Admit: hostVarsAdmit()}}, nil
		},
	}

	done := make(chan map[string]error, 1)
	go func() {
		done <- Run(context.Background(), hosts, []Task{triggerTask}, Options{Forks: 1, Strategy: TaskOrder}, func(TaskOutcome) {})
	}()

	select {
	case failed := <-done:
		if len(failed) != 0 {
			t.Fatalf("failed = %v, want none", failed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run deadlocked dispatching a handler back onto the same host with one fork")
	}
	if got := handler.Runs(); len(got) != 1 {
		t.Fatalf("handler ran %v, want exactly once", got)
	}
}

var errAlways = &fixedError{"handler always fails"}

type fixedError struct{ msg string }

func (e *fixedError) Error() string { return e.msg }
