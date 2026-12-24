package tasks

import (
	"context"
	"fmt"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/templatex"
)

// UnmatchedDynamicNotifyError reports a rendered notification with no visible
// subscriber.
type UnmatchedDynamicNotifyError struct {
	Task string
	Name string
}

func (e *UnmatchedDynamicNotifyError) Error() string {
	return fmt.Sprintf("task %q: notify %q matches no visible subscriber", e.Task, e.Name)
}

// handlerDispatcher resolves subscribers on the originating host after the trigger
// finishes.
func (t *Task) handlerDispatcher(rs *state.RunState, targets map[string]*connection.Target) func(ctx context.Context, h *engine.Host, trigger engine.TaskOutcome) ([]engine.Task, error) {
	raw := t.notify()
	if raw == "" {
		return nil
	}
	return func(ctx context.Context, h *engine.Host, trigger engine.TaskOutcome) ([]engine.Task, error) {
		vars := t.baseVars(rs, h)
		name, err := templatex.Render(raw, vars)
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
