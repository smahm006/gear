package engine

import (
	"context"
	"fmt"
)

// deliver runs matching handlers in order after the trigger releases its permits.
// Check mode also simulates potential changes.
func (t Task) deliver(ctx context.Context, h Host, check bool, sem capacity, publish func(TaskOutcome), out TaskOutcome) TaskOutcome {
	// Publication commits the save and runtime updates before a dynamic
	// notification or a subscriber can read them.
	if publish != nil {
		publish(out)
	}
	if t.Handlers == nil || ctx.Err() != nil || out.Err != nil || out.Response == nil {
		return out
	}
	changed, _ := out.Result["changed"].(bool)
	failed, _ := out.Result["failed"].(bool)
	if failed || (!changed && !out.Response.Potential) {
		return out
	}
	steps, err := t.Handlers(ctx, &h, out)
	if err != nil {
		if publish != nil {
			publish(TaskOutcome{Task: t.Name, Role: t.Role, Host: h.Name, Diagnostic: true, Sensitive: t.Sensitive, Err: err})
		}
		out.Err = err
		return out
	}
	for _, step := range steps {
		step.abort = t.abort
		step.onDelay = t.onDelay
		one := step.run(ctx, h, check, sem, publish)
		if one.Err != nil {
			out.Err = fmt.Errorf("task %q: handler %q on host %q: %w", t.Name, one.Task, h.Name, one.Err)
			break
		}
		if one.Failed() {
			// The trigger's published result remains intact. Propagate
			// the handler's disposition to any enclosing block.
			out.Response = one.Response
			break
		}
	}
	return out
}
