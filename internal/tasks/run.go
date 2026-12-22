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
	"github.com/smahm006/gear/internal/templar"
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
		hosts = append(hosts, &engine.Host{Name: name})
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
		if out.Save != "" && out.Result != nil {
			rs.Save(out.Host, map[string]interface{}{out.Save: out.Result})
		}
		if out.Failed() {
			mu.Lock()
			lastFailure = out.Task
			mu.Unlock()
		}
		publishOutcome(rs.Bus, out)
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
		module := decorateModule(t.Module, t.Report)
		retries, delay, onFailure := retryPolicy(t.And)
		for _, item := range items {
			prepare := func(ctx context.Context, h *engine.Host) (bool, error) {
				banner()
				return t.prepare(ctx, rs, h, targets[h.Name], item)
			}
			admit := func(ctx context.Context, h *engine.Host) (func(), error) {
				return t.admit(ctx, rs, h, targets[h.Name], item)
			}
			steps = append(steps, engine.Task{
				Name:      t.Name,
				Role:      role,
				Module:    module,
				Save:      t.Save,
				Prepare:   prepare,
				Admit:     admit,
				Retries:   retries,
				Delay:     delay,
				OnFailure: onFailure,
			})
		}
	}
	return steps, nil
}

// resolveVars builds one attempt's variable map and reports whether
// with.condition still lets it run. admit and prepare each call this
// independently, every attempt - it is pure and does no I/O, so
// recomputing it twice costs nothing and keeps the two phases decoupled
// (D35): admit never needs to hand prepare anything beyond the target it
// already locked.
func (t *Task) resolveVars(rs *state.RunState, host string, item any, sudo string) (map[string]any, bool, error) {
	var defaults map[string]any
	if t.scope != nil {
		defaults = t.scope.defaults
	}
	vars := rs.TaskVariables(host, defaults)
	if t.items() != nil {
		vars["item"] = merge.Copy(item)
	}
	vars["gear_sudo"] = sudo
	// gear_check_mode is bound in both modes (D38), not only under
	// --check, so a condition or template never has to guess whether the
	// variable exists at all.
	vars["gear_check_mode"] = rs.ParsedFlags.CheckMode
	if t.condition != nil {
		ok, err := t.condition.Eval(vars)
		if !ok || err != nil {
			return vars, false, err
		}
	}
	return vars, true, nil
}

// resolveTarget picks which connection.Target this attempt drives: own -
// h's cached target - unless with.delegate_to names another inventory
// host, literal or rendered against vars (D10). Resolution reaches the
// whole inventory, including hosts excluded from this play, localhost
// and local aliases - never just the play's live host set - and never
// dials; Connect happens afterward, outside any lock this picks up.
func (t *Task) resolveTarget(rs *state.RunState, own *connection.Target, vars map[string]any) (target *connection.Target, delegate string, err error) {
	if t.With == nil || t.With.DelegateTo == "" {
		return own, "", nil
	}
	name, err := templar.Render(t.With.DelegateTo, vars)
	if err != nil {
		return nil, "", err
	}
	host, ok := rs.Inventory.LookupHost(name)
	if !ok {
		return nil, "", &UnknownDelegateError{Name: name}
	}
	return rs.ConnectionCache.For(host), name, nil
}

// admit resolves this attempt's target and serializes it against any
// other ordinary or delegated work sharing it (D35, D10), before a fork
// is ever requested. A false condition or a target no delegate needs
// locking yet (resolveVars declined) admits nothing - prepare will reach
// the same conclusion and skip without ever having contended for a lock.
func (t *Task) admit(ctx context.Context, rs *state.RunState, h *engine.Host, own *connection.Target, item any) (func(), error) {
	sudo := resolveSudo(rs.ParsedFlags.Sudo, rs.Status.PlaySudo, t.With, rs.Status.Hosts[h.Name])
	vars, ok, err := t.resolveVars(rs, h.Name, item, sudo)
	if err != nil || !ok || engine.Passive(t.Module) {
		return func() {}, nil
	}
	target, _, err := t.resolveTarget(rs, own, vars)
	if err != nil {
		return nil, err
	}
	return target.Admit(ctx)
}

// prepare runs after the previous result has been saved on this host and
// after admit has already serialized access to whichever target this
// attempt resolves to. Skip before dialing when the host does not meet
// the condition.
func (t *Task) prepare(ctx context.Context, rs *state.RunState, h *engine.Host, own *connection.Target, item any) (bool, error) {
	sudo := resolveSudo(rs.ParsedFlags.Sudo, rs.Status.PlaySudo, t.With, rs.Status.Hosts[h.Name])
	vars, ok, err := t.resolveVars(rs, h.Name, item, sudo)
	if err != nil || !ok {
		return false, err
	}
	if engine.Passive(t.Module) {
		// Connection-free work (D2): never dial, even for a host whose
		// target would otherwise fail - there is nothing here that needs
		// one.
		h.Conn, h.Vars = connection.NewAbsent(), vars
		return true, nil
	}
	target, delegate, err := t.resolveTarget(rs, own, vars)
	if err != nil {
		return false, err
	}
	if delegate != "" {
		vars["gear_delegate_host"] = delegate
		// The execution target's own inventory gear_sudo is the fallback
		// here, not the originating host's - delegation moves where a
		// task runs, and an inherited sudo setting follows it.
		if delegateHost, ok := rs.Inventory.LookupHost(delegate); ok {
			sudo = resolveSudo(rs.ParsedFlags.Sudo, rs.Status.PlaySudo, t.With, delegateHost)
			vars["gear_sudo"] = sudo
		}
	}
	conn, err := target.Connect(ctx, sudo)
	if err != nil {
		return false, &connectError{err}
	}
	h.Conn, h.Vars = conn, vars
	return true, nil
}

// UnknownDelegateError reports with.delegate_to naming a host absent
// from the whole inventory (D10) - not just this play's selected hosts.
type UnknownDelegateError struct {
	Name string
}

func (e *UnknownDelegateError) Error() string {
	return fmt.Sprintf("delegate_to: unknown host %q", e.Name)
}

type connectError struct{ error }

func (e *connectError) Unwrap() error { return e.error }
