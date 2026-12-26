package engine

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
)

func TestHandlerScheduling(t *testing.T) {
	for _, kind := range []string{"task", "block"} {
		t.Run(kind, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				hosts := newHosts("fast", "slow")
				slowBlock := &blockingModuleStub{release: make(chan struct{})}
				trigger := &perHostModuleSpy{verdict: exchange.NeedsExecution, succeeded: exchange.Executed}
				handler := &handlerModuleSpy{}
				next := &handlerModuleSpy{}

				triggerTask := Task{
					Name:   "trigger",
					Module: &hostRoutedModuleStub{byHost: map[string]Module{"fast": trigger, "slow": slowBlock}},
					Admit:  hostVarsAdmit(),
					Handlers: func(ctx context.Context, h *Host, trigger TaskOutcome) ([]Task, error) {
						if h.Name != "fast" {
							return nil, nil
						}
						return []Task{{Name: "handler", Module: handler, Admit: hostVarsAdmit()}}, nil
					},
				}
				if kind == "block" {
					handlers := triggerTask.Handlers
					triggerTask.Handlers = nil
					triggerTask = Task{Name: "group", Children: []Task{triggerTask}, Handlers: handlers}
				}
				nextTask := Task{Name: "next", Module: next, Admit: hostVarsAdmit()}

				done := make(chan map[string]error, 1)
				go func() {
					done <- Run(t.Context(), hosts, []Task{triggerTask, nextTask}, Options{Forks: 2, Strategy: TaskOrder}, func(TaskOutcome) {})
				}()

				// The fast host's handler must run while slow is still blocked in its
				// own Query - proving delivery never waits on an unrelated host.
				synctest.Wait()
				if got := handler.Runs(); len(got) != 1 || got[0] != "fast" {
					t.Errorf("handler ran %v before slow unblocked, want exactly one run on \"fast\"", got)
				}
				if got := next.Runs(); len(got) != 0 {
					t.Errorf("next ran %v while slow is still blocked, want none - the task barrier must still hold", got)
				}

				close(slowBlock.release)
				failed := <-done
				if len(failed) != 0 {
					t.Fatalf("failed = %v, want none", failed)
				}
				if got := next.Runs(); len(got) != 2 {
					t.Fatalf("next ran %v after the barrier released, want both hosts", got)
				}
			})
		})
	}

	t.Run("one fork re-entry", func(t *testing.T) {
		hosts := newHosts("solo")
		trigger := &verdictModuleSpy{verdict: exchange.NeedsExecution, respType: exchange.Executed}
		handler := &handlerModuleSpy{}

		var target connection.Target
		admit := func(ctx context.Context, h *Host, item any) (func(), error) {
			h.Vars = map[string]any{"host": h.Name}
			return target.Admit(ctx)
		}
		triggerTask := Task{
			Name:   "trigger",
			Module: trigger,
			Admit:  admit,
			Handlers: func(ctx context.Context, h *Host, trigger TaskOutcome) ([]Task, error) {
				return []Task{{Name: "handler", Module: handler, Admit: admit}}, nil
			},
		}

		done := make(chan map[string]error, 1)
		go func() {
			done <- Run(t.Context(), hosts, []Task{triggerTask}, Options{Forks: 1, Strategy: TaskOrder}, func(TaskOutcome) {})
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
	})

	tests := []struct {
		name  string
		enter map[string]bool
	}{
		{name: "no host enters"},
		{name: "one host enters", enter: map[string]bool{"a": true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				handler := &rendezvousModuleSpy{}
				handler.arrived.Add(2)
				change := &perHostModuleSpy{verdict: exchange.NeedsExecution, succeeded: exchange.Executed}
				outer := Task{
					Name:  "outer",
					Enter: alwaysEnter,
					Children: []Task{
						{Name: "change", Module: change, Admit: hostVarsAdmit()},
						{
							Name:     "inner",
							Enter:    conditionEnter(tt.enter),
							Children: []Task{{Name: "child", Module: change, Admit: hostVarsAdmit()}},
						},
					},
					Handlers: func(context.Context, *Host, TaskOutcome) ([]Task, error) {
						return []Task{{Name: "handler", Module: handler, Admit: hostVarsAdmit()}}, nil
					},
				}

				ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
				defer cancel()
				failed := Run(ctx, newHosts("a", "b"), []Task{outer}, Options{Forks: 2, Strategy: TaskOrder}, func(TaskOutcome) {})

				if len(failed) != 0 {
					t.Fatalf("failed = %v, want none", failed)
				}
				if got := len(handler.Runs()); got != 2 {
					t.Errorf("handler ran %d times, want once per host", got)
				}
			})
		})
	}
}

func TestHandlerFailure(t *testing.T) {
	t.Run("drops the host", func(t *testing.T) {
		hosts := newHosts("solo")
		trigger := &verdictModuleSpy{verdict: exchange.NeedsExecution, respType: exchange.Executed}
		brokenHandler := &verdictModuleSpy{verdict: exchange.NeedsExecution, failWith: errors.New("handler always fails")}
		next := &handlerModuleSpy{}

		triggerTask := Task{
			Name:   "trigger",
			Module: trigger,
			Admit:  hostVarsAdmit(),
			Handlers: func(ctx context.Context, h *Host, trigger TaskOutcome) ([]Task, error) {
				return []Task{{Name: "broken handler", Module: brokenHandler, Admit: hostVarsAdmit()}}, nil
			},
		}
		nextTask := Task{Name: "next", Module: next, Admit: hostVarsAdmit()}

		failed := Run(t.Context(), hosts, []Task{triggerTask, nextTask}, Options{Forks: 1, Strategy: TaskOrder}, func(TaskOutcome) {})

		if len(failed) != 1 {
			t.Fatalf("failed = %v, want exactly the one host an unhandled handler failure drops", failed)
		}
		if got := next.Runs(); len(got) != 0 {
			t.Fatalf("next ran %v on a host a handler failure already dropped, want none", got)
		}
	})
}
