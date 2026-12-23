package tasks

import (
	"context"
	"fmt"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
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
func (t *Task) handlerDispatcher(rs *state.RunState, targets map[string]*connection.Target) func(ctx context.Context, h *engine.Host, trigger engine.TaskOutcome) ([]engine.Task, error) {
	raw := t.notify()
	if raw == "" {
		return nil
	}
	return func(ctx context.Context, h *engine.Host, trigger engine.TaskOutcome) ([]engine.Task, error) {
		vars := t.baseVars(rs, h)
		name, err := templar.Render(raw, vars)
		if err != nil {
			return nil, err
		}
		matches := t.scope.subscribers(name)
		if len(matches) == 0 {
			return nil, &UnmatchedDynamicNotifyError{Task: t.Name, Name: name}
		}
		if rs.ParsedFlags.CheckMode {
			rs.Bus.Publish(events.NotificationPreview{Host: h.Name, Role: trigger.Role, Task: t.Name, Name: name, Potential: trigger.Result["changed"] != true})
		}
		// The trigger's role is already announced, and a handler does not
		// start it again.
		return matches.steps(rs, targets, matches[0].scope.root(), false), nil
	}
}
