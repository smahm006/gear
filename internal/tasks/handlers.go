// handlers.go wires and.notify delivery (D3, D7): once a task's own final
// outcome on a host is a successful, non-failed change, the engine
// dispatches every matching subscriber immediately, before that host's
// next ordinary task. Loading and static validation live in tasks.go and
// validate.go; this file owns only the runtime side - resolving a
// notify's name against the originating host's vars and building the
// matched handlers into ordinary engine steps the engine can run exactly
// like any other task.

package tasks

import (
	"context"
	"fmt"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/templar"
)

// UnmatchedDynamicNotifyError reports a templated and.notify that
// rendered to a name with no visible subscriber on this host (D5) - a
// literal name can never reach here, since load-time validation already
// guarantees it matches something.
type UnmatchedDynamicNotifyError struct {
	Task string
	Name string
}

func (e *UnmatchedDynamicNotifyError) Error() string {
	return fmt.Sprintf("task %q: notify %q matches no visible subscriber", e.Task, e.Name)
}

// handlerDispatcher builds t's engine.Task.Handlers closure, or nil when
// t declares no and.notify. The closure renders the notify name against
// t's own aggregate-scope vars (D3, implementation defaults: "a templated
// loop notification must be resolvable once at aggregate scope") rather
// than whatever vars the triggering attempt itself used, so a looping or
// block task's notify is resolved exactly once regardless of how many
// items or children it has. It never fires for the originating host's
// delegate target: subscribers resolve and connect through their own
// with.delegate_to, independently (D10).
func (t *Task) handlerDispatcher(rs *state.RunState, targets map[string]*connection.Target) func(ctx context.Context, h *engine.Host) ([]engine.Task, error) {
	raw := t.notify()
	if raw == "" {
		return nil
	}
	return func(ctx context.Context, h *engine.Host) ([]engine.Task, error) {
		vars := t.baseVars(rs, h.Name)
		name, err := templar.Render(raw, vars)
		if err != nil {
			return nil, err
		}
		matches := t.scope.subscribers(name)
		if len(matches) == 0 {
			return nil, &UnmatchedDynamicNotifyError{Task: t.Name, Name: name}
		}
		return matches.steps(rs, targets, false)
	}
}
