// A play submits its full task sequence to the engine in one call. This
// lets hosts cross role boundaries independently in host order.
// Each host saves its results before preparing its next task.

package tasks

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/merge"
	"github.com/smahm006/gear/internal/playbook/state"
)

// NoLiveHostsError reports every host in the play already failed before
// this task ran - the play has nothing left to do and aborts (D7).
type NoLiveHostsError struct {
	Task string
}

func (e *NoLiveHostsError) Error() string {
	return fmt.Sprintf("task %q: no live hosts remain", e.Task)
}

// Run runs a single task with the play's normal scheduling policy.
func (t *Task) Run(ctx context.Context, rs *state.RunState) error {
	return Tasks{t}.Run(ctx, rs)
}

// Run submits the entire play so only the task-order scheduler inserts
// barriers. Each worker owns its host's saved variables until Run returns.
func (ts Tasks) Run(ctx context.Context, rs *state.RunState) error {
	if len(ts) == 0 {
		return nil
	}
	status := rs.Status
	var hosts []*engine.Host
	targets := make(map[string]*connection.Target)
	for _, name := range slices.Sorted(maps.Keys(status.Hosts)) {
		if _, failed := status.FailedHosts[name]; failed {
			continue
		}
		host := status.Hosts[name]
		targets[name] = rs.ConnectionCache.For(host)
		hosts = append(hosts, &engine.Host{Name: name, Vars: status.HostVariables[name]})
	}
	if len(hosts) == 0 {
		return &NoLiveHostsError{Task: ts[0].Name}
	}
	steps, err := ts.steps(rs, targets)
	if err != nil {
		return err
	}
	flags := rs.ParsedFlags
	opts := engine.Options{Forks: flags.Forks, Strategy: rs.Status.PlayExecutionOrder, CheckMode: flags.CheckMode}
	var mu sync.Mutex
	var lastFailure string
	failed := engine.Run(ctx, hosts, steps, opts, func(out engine.TaskOutcome) {
		if out.Response != nil {
			maps.Copy(status.HostVariables[out.Host], out.Response.Save)
			// Persist alongside the play-local view so a later play sees
			// this host's saved values too (D19). Each host's runtime map
			// is only ever touched by that host's own worker.
			if runtime, ok := rs.Runtime[out.Host]; ok {
				maps.Copy(runtime, out.Response.Save)
			}
		}
		if out.Failed() {
			mu.Lock()
			lastFailure = out.Task
			mu.Unlock()
		}
		publishOutcome(rs.Bus, out, opts.CheckMode)
	})
	for name := range failed {
		status.FailedHosts[name] = status.Hosts[name]
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(failed) == len(hosts) {
		return &NoLiveHostsError{Task: lastFailure}
	}
	return nil
}

// Each item is a scheduling step. Banners are shared across hosts and
// items, while conditions see the saved values from the preceding step.
func (ts Tasks) steps(rs *state.RunState, targets map[string]*connection.Target) ([]engine.Task, error) {
	var steps []engine.Task
	var previous *scope
	for _, t := range ts {
		items, err := t.items().Resolve(rs.Status.PlayVariables)
		if err != nil {
			return nil, err
		}
		if len(items) == 0 {
			continue
		}
		var role string
		if t.scope != nil {
			role = t.scope.role
		}
		first := previous != t.scope && role != ""
		previous = t.scope
		banner := sync.OnceFunc(func() {
			if first {
				rs.Bus.Publish(events.RoleStart{Role: role})
			}
			rs.Bus.Publish(events.TaskBanner{Task: t.Name, Role: role})
		})
		module := decorateModule(t.Module, t.And)
		sudo := resolveSudo(rs.ParsedFlags.Sudo, rs.Status.PlaySudo, t.With)
		for _, item := range items {
			prepare := func(ctx context.Context, h *engine.Host) (bool, error) {
				banner()
				return t.prepare(ctx, h, targets[h.Name], item, sudo)
			}
			steps = append(steps, engine.Task{Name: t.Name, Role: role, Module: module, Prepare: prepare})
		}
	}
	return steps, nil
}

// prepare runs after the previous result has been saved on this host.
// Skip before dialing when the host does not meet the condition.
func (t *Task) prepare(ctx context.Context, h *engine.Host, target *connection.Target, item any, sudo string) (bool, error) {
	var defaults map[string]any
	if t.scope != nil {
		defaults = t.scope.defaults
	}
	vars := merge.Layer(defaults, h.Vars)
	vars["item"] = item
	vars["gear_sudo"] = sudo
	if t.condition != nil {
		ok, err := t.condition.Eval(vars)
		if !ok || err != nil {
			return false, err
		}
	}
	conn, err := target.Connect(ctx, sudo)
	if err != nil {
		return false, &connectError{err}
	}
	h.Conn, h.Vars = conn, vars
	return true, nil
}

type connectError struct{ error }

func (e *connectError) Unwrap() error { return e.error }
