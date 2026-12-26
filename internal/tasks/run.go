// A play submits its full task sequence to the engine in one call. This
// lets hosts cross role boundaries independently in host order.
// Each host saves its results before preparing its next task.

package tasks

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sync"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/secrets"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/templatex"
	"github.com/smahm006/gear/internal/variables"
)

// NoLiveHostsError reports a play with no remaining hosts.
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
		target := rs.ConnectionCache.For(host)
		// A connection lost in an earlier play keeps its host out of this one.
		if target.Err() != nil {
			continue
		}
		targets[name] = target
		hosts = append(hosts, &engine.Host{Name: name})
	}
	if len(hosts) == 0 {
		return &NoLiveHostsError{Task: ts[0].Name}
	}
	steps := ts.steps(rs, targets, nil, false)
	flags := rs.ParsedFlags
	opts := engine.Options{Forks: flags.Forks, Strategy: rs.Status.PlayExecutionOrder, CheckMode: flags.CheckMode}
	var mu sync.Mutex
	var lastFailure string
	var aborted bool
	failed := engine.Run(ctx, hosts, steps, opts, func(out engine.TaskOutcome) {
		// Registration comes first, so no later reader can show the value.
		registerStdout(rs.Secrets, out)
		if out.Save != "" && out.Result != nil {
			rs.Save(out.Host, map[string]interface{}{out.Save: out.Result})
		}
		commitUpdates(rs, out)
		if out.Failed() {
			mu.Lock()
			// Tasks cancelled by an abort fail after it, but did not cause it.
			if !aborted {
				lastFailure = out.Task
				aborted = out.Response != nil && out.Response.Disposition == exchange.Abort
			}
			mu.Unlock()
		}
		// Only leaf events contribute to the summary. Publishing the aggregate
		// would count each item twice.
		if out.Diagnostic {
			publishDiagnostic(rs.Bus, withheld(out))
		} else if !out.Aggregate {
			publishOutcome(rs.Bus, withheld(out))
		}
	})
	for name := range failed {
		status.FailedHosts[name] = status.Hosts[name]
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	reportLostConnections(rs)
	if len(failed) == len(hosts) {
		return &NoLiveHostsError{Task: lastFailure}
	}
	return nil
}

// reportLostConnections fails the hosts whose connections died while no task
// was using them. No task outcome carries those losses, and later plays would
// otherwise leave the hosts out in silence.
func reportLostConnections(rs *state.RunState) {
	for _, lost := range rs.ConnectionCache.Unreported() {
		rs.Bus.Publish(events.HostConnectFailed{Host: lost.Host, Err: lost.Cause})
		// A delegation target need not belong to the play or the inventory.
		host, ok := rs.Inventory.LookupHost(lost.Host)
		if !ok {
			host = inventory.NewHost(lost.Host)
		}
		rs.Status.FailedHosts[lost.Host] = host
	}
}

// commitUpdates saves the variables a successful set or facts task produced.
// Ignoring a failure keeps the host alive but cannot commit its updates, and
// neither can clearing the failure of a query, which leaves no request. A
// loop's own aggregate outcome carries none of these fields, only its items do.
func commitUpdates(rs *state.RunState, out engine.TaskOutcome) {
	resp := out.Response
	if out.Err != nil || out.Request == nil || resp == nil || resp.Type == exchange.Failed || resp.Type == exchange.Skipped {
		return
	}
	switch out.Module.(type) {
	case *modules.Set:
		if resp.Assignments != nil {
			rs.Save(out.Host, resp.Assignments)
		}
	case *modules.Facts:
		if resp.Fields != nil {
			rs.Save(out.Host, map[string]any{"gear_facts": resp.Fields})
		}
	}
}

// registerStdout remembers what a sensitive command wrote. It sees only an
// attempt's final outcome, so output discarded by a retry is never registered.
func registerStdout(registry *secrets.Registry, out engine.TaskOutcome) {
	if _, shell := out.Module.(*modules.Shell); !shell || !out.Sensitive {
		return
	}
	if out.Response != nil && out.Response.CommandResult != nil {
		registry.Register(out.Response.CommandResult.Out)
	}
}

// registerStrings remembers every string in an assigned value. Map keys, numbers
// and booleans are left out. Expression helpers can produce typed lists and
// maps as well as the YAML shapes.
func registerStrings(registry *secrets.Registry, value any) {
	switch v := reflect.ValueOf(value); v.Kind() {
	case reflect.String:
		registry.Register(v.String())
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			registerStrings(registry, v.Index(i).Interface())
		}
	case reflect.Map:
		for iter := v.MapRange(); iter.Next(); {
			registerStrings(registry, iter.Value().Interface())
		}
	}
}

// steps keeps loops intact. entered is the role or section already
// announced, nil at the start of a play. Only a shell that can affect a
// notification needs to distinguish a potential change from an ordinary
// preview.
func (ts Tasks) steps(rs *state.RunState, targets map[string]*connection.Target, entered *scope, parentNotifies bool) []engine.Task {
	var steps []engine.Task
	previous := entered
	for _, t := range ts {
		var role string
		var root *scope
		if t.scope != nil {
			root = t.scope.root()
			role = root.role
		}
		first := previous != root && role != ""
		previous = root
		banner := sync.OnceFunc(func() {
			if first {
				rs.Bus.Publish(events.RoleStart{Role: role})
			}
			_, debug := t.Module.(*modules.Debug)
			rs.Bus.Publish(events.TaskBanner{Task: t.Name, Role: role, Debug: debug})
		})

		notifies := parentNotifies || t.notify() != ""
		module := t.Module
		if shell, ok := module.(*modules.Shell); ok {
			module = shell.WithCapture(t.effectiveCapture())
		}
		sensitive := t.sensitive()
		step := engine.Task{
			Name: t.Name, Role: role, Module: module, Save: t.Save,
			Handlers: t.handlerDispatcher(rs, targets),
			Kind:     t.kind, Secrets: rs.Secrets, Sensitive: sensitive,
			Report: func(out *engine.TaskOutcome, vars map[string]any) error {
				// Assignments are registered before a report expression can
				// repeat them in a diagnostic.
				if sensitive {
					registerStrings(rs.Secrets, out.Response.Assignments)
				}
				return t.Report.apply(out, vars, notifies)
			},
		}
		step.Retries, step.Delay, step.OnFailure = retryPolicy(t.And)
		if t.loop() {
			step.Items = func(ctx context.Context, h *engine.Host) ([]engine.LoopItem, bool, error) {
				banner()
				return t.resolveItems(t.baseVars(rs, h))
			}
		}
		if t.Block != nil {
			step.Children = t.Block.Tasks.steps(rs, targets, root, notifies)
			step.Enter = func(ctx context.Context, h *engine.Host, item any) (bool, error) {
				banner()
				return t.blockEnter(rs, h, item)
			}
		} else {
			step.Prepare = prepare(targets)
			step.Connect = connect
			step.Admit = func(ctx context.Context, h *engine.Host, item any) (func(), error) {
				banner()
				return t.admit(ctx, rs, h, targets[h.Name], item)
			}
		}
		steps = append(steps, step)
	}
	return steps
}

// blockEnter evaluates the condition once per block entry and prepares the child
// scope.
func (t *Task) blockEnter(rs *state.RunState, h *engine.Host, item any) (bool, error) {
	sudo := resolveSudo(rs.ParsedFlags.Sudo, rs.Status.PlaySudo, t.With, t.scope, rs.Status.Hosts[h.Name])
	vars, ready, err := t.resolveVars(rs, h, item, sudo)
	if err != nil {
		return false, err
	}
	if !ready {
		h.Vars = nil
		return false, nil
	}
	h.Vars = vars
	return true, nil
}

// baseVars refreshes runtime assignments while retaining the enclosing
// block's item. A nested loop shadows it only in its own attempt.
func (t *Task) baseVars(rs *state.RunState, h *engine.Host) map[string]any {
	vars := rs.TaskVariables(h.Name, t.scope.effectiveDefaults())
	vars["gear_check_mode"] = rs.ParsedFlags.CheckMode
	if item, ok := h.Vars["item"]; ok {
		vars["item"] = variables.Copy(item)
	}
	return vars
}

// resolveVars builds a private view once per attempt, before target selection.
func (t *Task) resolveVars(rs *state.RunState, h *engine.Host, item any, sudo string) (map[string]any, bool, error) {
	vars := t.baseVars(rs, h)
	if t.loop() {
		vars["item"] = variables.Copy(item)
	}
	vars["gear_sudo"] = sudo
	if t.condition != nil {
		ok, err := t.condition.Eval(vars)
		if !ok || err != nil {
			return vars, false, err
		}
	}
	return vars, true, nil
}

// resolveTarget chooses the connection for this attempt without replacing the
// host's ordinary connection.
func (t *Task) resolveTarget(rs *state.RunState, own *connection.Target, vars map[string]any) (target *connection.Target, delegate string, err error) {
	delegateTo := ""
	if t.With != nil {
		delegateTo = t.With.DelegateTo
	}
	if delegateTo == "" {
		if name, set := t.scope.effectiveDelegate(); set {
			delegateTo = name
		} else {
			return own, "", nil
		}
	}
	name, err := templatex.Render(delegateTo, vars)
	if err != nil {
		return nil, "", err
	}
	host, ok := rs.Inventory.LookupHost(name)
	if !ok && name == "localhost" {
		host = inventory.NewHost(name)
	} else if !ok {
		return nil, "", &UnknownDelegateError{Name: name}
	}
	vars["gear_delegate_host"] = name
	vars["gear_sudo"] = resolveSudo(rs.ParsedFlags.Sudo, rs.Status.PlaySudo, t.With, t.scope, host)
	return rs.ConnectionCache.For(host), name, nil
}

// admit locks exactly the target that connect will dial under the fork cap.
func (t *Task) admit(ctx context.Context, rs *state.RunState, h *engine.Host, own *connection.Target, item any) (func(), error) {
	sudo := resolveSudo(rs.ParsedFlags.Sudo, rs.Status.PlaySudo, t.With, t.scope, rs.Status.Hosts[h.Name])
	vars, ready, err := t.resolveVars(rs, h, item, sudo)
	if err != nil {
		return nil, err
	}
	if !ready {
		h.Vars = nil
		return func() {}, nil
	}
	h.Vars = vars
	// Connection-free tasks still validate delegation and expose the target name.
	target, _, err := t.resolveTarget(rs, own, vars)
	if err != nil {
		return nil, err
	}
	if !t.Module.NeedsConnection() {
		return func() {}, nil
	}
	h.Target = target
	return target.Admit(ctx)
}

// prepare reports whether admit found the task's condition true. It rejects a
// host whose own connection failed while the task was queued, which delegation
// by another host can cause.
func prepare(targets map[string]*connection.Target) func(context.Context, *engine.Host) (bool, error) {
	return func(_ context.Context, h *engine.Host) (bool, error) {
		if err := targets[h.Name].Report(); err != nil {
			return false, &connectError{err}
		}
		return h.Vars != nil, nil
	}
}

// connect dials the admitted target. A task without one gets a connection that
// rejects every command.
func connect(ctx context.Context, h *engine.Host) error {
	if h.Target == nil {
		h.Conn = connection.NewAbsent()
		return nil
	}
	sudo := h.Vars["gear_sudo"].(string)
	conn, err := h.Target.Connect(ctx, sudo)
	if err != nil {
		return &connectError{err}
	}
	h.Conn = conn
	return nil
}

// UnknownDelegateError reports an undeclared delegation target.
type UnknownDelegateError struct {
	Name string
}

func (e *UnknownDelegateError) Error() string {
	return fmt.Sprintf("delegate_to: unknown host %q", e.Name)
}

type connectError struct{ error }

func (e *connectError) Unwrap() error { return e.error }
