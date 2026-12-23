// Both schedulers bound work from task preparation through result delivery.
// Task order waits for a whole task round to finish. In host order, hosts
// compete for a free slot again before each task.

package engine

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/tasks/exchange"
)

// Task is one item in a play's task list: a name for reporting and the
// module instance that already carries its own parameters.
type Task struct {
	// In single-fork task order the next host may start when this one sleeps.
	onDelay func()
	abort   context.CancelFunc

	Name   string
	Role   string
	Module Module
	// Report classifies the raw result before retry and failure policy.
	Report func(*TaskOutcome, map[string]any) error
	// Save is this task's save: name (D1), opaque to the engine - it is
	// copied onto every TaskOutcome purely for the caller to key its own
	// variable write, same as Role.
	Save string
	// Prepare binds task-local variables and a connection under the forks cap.
	// It receives a copy of the host. Returning false skips the query.
	Prepare func(context.Context, *Host) (bool, error)
	// Retries is and.retry (D14): the number of attempts allowed beyond
	// the first, per host and per item. Zero means a Failed response is
	// final on the first attempt, subject only to OnFailure. Always zero
	// for a block (D9) - rejected at load time.
	Retries int
	// Delay is and.delay: how long a failed attempt waits, cancellably
	// and without holding a fork, before the next one.
	Delay time.Duration
	// OnFailure is and.errors resolved to the disposition a response
	// still Failed after every attempt is stamped with (D13) - the zero
	// value, exchange.Drop, drops the host. For a block, this is the
	// disposition an unhandled child failure propagated to the block
	// boundary resolves to (D9), applied only when the child's own
	// disposition was itself the default Drop.
	OnFailure exchange.Disposition
	// Admit resolves and serializes access to one attempt's target before
	// a fork is requested (D35, D10): ordinary and delegated work sharing
	// one target queue here instead of racing for forks while blocked on
	// each other. item is the loop binding for this attempt, nil for an
	// ordinary task. The returned release must run before the next
	// retry's delay, never during it. nil admits unconditionally -
	// callers with no shared target to protect need not supply one.
	Admit func(ctx context.Context, h *Host, item any) (release func(), err error)
	// Items resolves this host's ordered loop bindings once at task
	// entry, before any attempt (D15) - snapshotted by the caller, never
	// re-evaluated per item. nil for an ordinary, non-looping task.
	// keyed reports whether the loop selected a key (with.key, or an
	// automatic dictionary key); it is still meaningful for a
	// zero-length result, which must still know which empty shape - an
	// ordered list or a mapping - to save.
	Items func(ctx context.Context, h *Host) (items []LoopItem, keyed bool, err error)
	// Children holds a block's own nested steps (D8-D9) - nil for an
	// ordinary task. A block has no Module, Retries or Admit for a
	// connection of its own: the scheduler recurses into Children
	// instead of calling RunTask. A non-looping block's children
	// synchronise across every host entering it, recursively, in task
	// order (D34); a looping block, like an ordinary loop, runs each
	// host's whole loop as one independent scheduling unit instead.
	Children []Task
	// Enter resolves whether this block's own with.condition holds for h
	// (D9) - evaluated once per entry, never per child, and once per
	// item for a looping block - and leaves h.Vars set to whatever its
	// children's own variable resolution reads back out. It never
	// acquires a fork or a target: a block never connects, so capacity
	// is released before any child runs (D35). nil for an ordinary task.
	Enter func(ctx context.Context, h *Host, item any) (bool, error)
	// Handlers resolves a successful change or potential preview once,
	// after the trigger's save and before the next task on this host.
	Handlers func(ctx context.Context, h *Host, trigger TaskOutcome) ([]Task, error)
}

// LoopItem is one loop iteration's entry-time binding (D15): Value is
// bound as vars["item"] for every attempt of this iteration; Key is its
// canonical saved-result key, meaningful only when the loop is keyed -
// an unkeyed loop saves its results as an ordered list instead.
type LoopItem struct {
	Value any
	Key   string
}

// Host is one target of a play: its connection and the per-host variable
// map passed to every module call.
type Host struct {
	// Target is the admitted transport for this attempt, before dialing.
	Target *connection.Target
	Name   string
	Conn   connection.Connection
	Vars   map[string]interface{}
}

// TaskOutcome is one host's result for one task. Results are delivered to
// Run's onResult as they complete, from whichever goroutine produced
// them - a caller that needs a stable order sorts by (Task, Host) itself.
type TaskOutcome struct {
	Host      string
	Task      string
	Role      string
	Save      string
	Module    Module
	Iteration int // One-based for loops, zero otherwise.
	// Aggregate marks a loop or block result. Its leaves already
	// contributed their own events and summary counts.
	Aggregate bool
	// Diagnostic identifies a failure in structural work (loop resolution,
	// block evaluation or reporting, notification routing) without
	// counting a leaf.
	Diagnostic bool
	Request    *exchange.TaskRequest
	Response   *exchange.TaskResponse
	// Result is the D1 envelope built from Request and Response - nil
	// when Err is set, since there is nothing to bind on a Go error.
	Result exchange.Result
	Err    error
}

// Options configures one play's run.
type Options struct {
	// Forks bounds the number of task executions in flight at once,
	// across every host (D6).
	Forks int
	// Strategy selects the scheduler (D5).
	Strategy Strategy
	// CheckMode suppresses actions except for explicit passive modules.
	CheckMode bool
}

// taskFailedError reports a task whose response came back Failed without
// itself producing a Go error - the module reported failure through the
// response rather than returning one.
type taskFailedError struct {
	Task string
	Host string
}

func (e *taskFailedError) Error() string {
	return fmt.Sprintf("task %q failed on host %q", e.Task, e.Host)
}

// abortedError reports a host dropped by and.errors: abort (D13) firing
// somewhere else in this play - distinct from taskFailedError, since this
// host's own task may never have run.
type abortedError struct{}

func (e *abortedError) Error() string { return "playbook aborted" }

// runner shares fork capacity and cancellation across the play. Only
// failures that escape all enclosing blocks belong in failed.
type runner struct {
	mu        sync.Mutex
	failed    map[string]error
	abort     func()
	sem       capacity
	checkMode bool
}

func (r *runner) finish(out TaskOutcome) bool {
	if !out.Failed() {
		return true
	}
	err := out.Err
	if err == nil {
		err = &taskFailedError{Task: out.Task, Host: out.Host}
	}
	r.mu.Lock()
	r.failed[out.Host] = err
	r.mu.Unlock()
	return false
}

// Run executes every task in tasks, in order, against every host in
// hosts, under opts.Strategy and bounded to opts.Forks concurrent task
// executions. onResult is called for every (host, task) outcome,
// including one for each of a block's own descendants at whatever depth
// it is nested; it must be safe to call concurrently. Run returns every
// host that failed, keyed by name, mapped to the error that dropped it
// from the play (D7). A task failure removes that host from the
// remaining play; zero live hosts aborts the run. ctx cancellation stops
// dispatch of further tasks and marks any host not yet finished as
// failed with ctx.Err().
//
// With one fork in task order, first attempts start in inventory order.
// A sleeping retry lets the next host proceed before the retry finishes.
func Run(ctx context.Context, hosts []*Host, tasks []Task, opts Options, onResult func(TaskOutcome)) map[string]error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	forks := max(1, opts.Forks)
	r := &runner{failed: make(map[string]error), sem: newCapacity(forks), checkMode: opts.CheckMode}
	r.abort = func() { cancel(&abortedError{}) }

	switch opts.Strategy {
	case HostOrder:
		run_one := func(h *Host, t Task) bool {
			t.abort = r.abort
			return r.finish(t.run(ctx, *h, r.checkMode, r.sem, onResult))
		}
		runHostOrder(hosts, tasks, run_one)
	default:
		live := make([]*orderedHost, 0, len(hosts))
		for _, h := range hosts {
			live = append(live, &orderedHost{Host: *h})
		}
		r.runTaskOrder(ctx, live, tasks, forks, onResult)
	}

	if _, aborted := context.Cause(ctx).(*abortedError); aborted {
		// Every host still live when the abort fired - including one
		// never dispatched for this task round - drops from the play too,
		// so no later task or play sees a host that survived only because
		// it was never reached (D13, D35).
		for _, h := range hosts {
			if _, ok := r.failed[h.Name]; !ok {
				r.failed[h.Name] = &abortedError{}
			}
		}
	}

	return r.failed
}

// orderedHost owns membership in a single task-order barrier. A failed
// child leaves its siblings even when its parent resumes outside the block.
type orderedHost struct {
	Host
	stopped bool
	fold    func(TaskOutcome, func())
}

func (r *runner) complete(h *orderedHost, out TaskOutcome, onDelay func()) {
	h.stopped = out.Failed()
	if h.fold != nil {
		h.fold(out, onDelay)
		return
	}
	r.finish(out)
}

// runTaskOrder waits for each round, including handlers, before starting
// the next. A host has only one worker in a round.
func (r *runner) runTaskOrder(ctx context.Context, hosts []*orderedHost, tasks []Task, forks int, publish func(TaskOutcome)) {
	for _, t := range tasks {
		if ctx.Err() != nil {
			return
		}
		hosts = slices.DeleteFunc(hosts, func(h *orderedHost) bool { return h.stopped })
		if len(hosts) == 0 {
			return
		}
		if t.Children != nil && t.Items == nil {
			r.runBlockTaskOrder(ctx, hosts, t, forks, publish)
			continue
		}
		wait := startHosts(hosts, forks, func(h *orderedHost, onDelay func()) {
			step := t
			step.abort = r.abort
			step.onDelay = onDelay
			r.complete(h, step.run(ctx, h.Host, r.checkMode, r.sem, publish), onDelay)
		})
		wait()
	}
}

// startHosts gives every host its own worker and returns a function that
// waits for them all. Target waiters must not occupy workers needed by
// unrelated hosts, so capacity rather than worker count bounds the active
// attempts. With one fork, each host starts only once the previous one has
// finished or begun its first retry delay, which keeps host order stable.
func startHosts(hosts []*orderedHost, forks int, work func(h *orderedHost, onDelay func())) (wait func()) {
	var wg sync.WaitGroup
	for _, h := range hosts {
		if forks > 1 {
			wg.Go(func() { work(h, nil) })
			continue
		}
		next := make(chan struct{})
		onDelay := sync.OnceFunc(func() { close(next) })
		wg.Go(func() {
			defer onDelay()
			work(h, onDelay)
		})
		<-next
	}
	return wg.Wait
}

// runHostOrder runs each host through its full task list on its own
// schedule - one host can be on task 3 while another is still on task 1.
// A block, looping or not, needs no special case here: t.run already
// dispatches its whole subtree for this one host alone (D34).
func runHostOrder(hosts []*Host, tasks []Task, runOne func(*Host, Task) bool) {
	var wg sync.WaitGroup
	for _, h := range hosts {
		wg.Go(func() {
			for _, t := range tasks {
				if !runOne(h, t) {
					return
				}
			}
		})
	}
	wg.Wait()
}

// runBlockTaskOrder gives each entering host a private child scope.
// Finalize inside the last child's worker so a fast host can start its
// handlers before slower peers finish. Never hold a fork across recursion.
// A host that does not enter completes on its own worker too: it may be
// finishing an enclosing block, whose handlers must not delay its peers.
func (r *runner) runBlockTaskOrder(ctx context.Context, hosts []*orderedHost, block Task, forks int, publish func(TaskOutcome)) {
	block.abort = r.abort
	var entered, bypassed []*orderedHost
	outcomes := make(map[*orderedHost]TaskOutcome)
	for _, parent := range hosts {
		h := &orderedHost{Host: parent.Host}
		if out, ok := block.begin(ctx, &h.Host, nil, r.checkMode); !ok {
			publish(out)
			bypassed = append(bypassed, parent)
			outcomes[parent] = out
			continue
		}
		var result blockResult
		remaining := len(block.Children)
		h.fold = func(child TaskOutcome, onDelay func()) {
			result.add(child, block.Save != "")
			remaining--
			if remaining > 0 && !result.stopped {
				return
			}
			step := block
			step.onDelay = onDelay
			out := result.finalize(step, h.Host, r.checkMode)
			out = step.deliver(ctx, h.Host, r.checkMode, r.sem, publish, out)
			r.complete(parent, out, onDelay)
		}
		entered = append(entered, h)
	}
	wait := startHosts(bypassed, forks, func(parent *orderedHost, onDelay func()) {
		r.complete(parent, outcomes[parent], onDelay)
	})
	r.runTaskOrder(ctx, entered, block.Children, forks, publish)
	wait()
}

// Failed reports whether this outcome drops its host from the play - the
// scheduling disposition, kept distinct from whether the result reads as
// failed in a save, event or total (D13). A Go error is always fatal; a
// Failed response is too, unless and.errors: ignore stamped it otherwise.
func (o TaskOutcome) Failed() bool {
	if o.Err != nil {
		return true
	}
	return o.Response != nil && o.Response.Type == exchange.Failed && o.Response.Disposition != exchange.Ignore
}

// run publishes one completed task and returns its scheduling outcome,
// including any subsequent handler failure.
func (t Task) run(ctx context.Context, h Host, check bool, sem capacity, publish func(TaskOutcome)) TaskOutcome {
	out := t.runCore(ctx, h, check, sem, publish)
	return t.deliver(ctx, h, check, sem, publish, out)
}

// runCore is t.run before immediate handler delivery - split out purely
// so deliver has one place to wrap every path's return value.
func (t Task) runCore(ctx context.Context, h Host, check bool, sem capacity, publish func(TaskOutcome)) TaskOutcome {
	if t.Children != nil && t.Items == nil {
		return t.runBlockOnce(ctx, h, check, sem, nil, publish)
	}
	if t.Items == nil {
		return t.runAttempts(ctx, h, check, sem, nil)
	}
	items, keyed, err := t.Items(ctx, &h)
	if err != nil {
		return TaskOutcome{Host: h.Name, Task: t.Name, Role: t.Role, Save: t.Save, Module: t.Module, Aggregate: true, Diagnostic: true, Err: err}
	}
	return t.runLoop(ctx, h, check, sem, items, keyed, publish)
}

// deliver dispatches t's own matching handlers immediately after out -
// this task's single final outcome, whatever nesting produced it -
// reports a successful, non-failed change (D3, D7): a Go error, a failed
// host, an ignored failure and an unchanged or skipped result never
// trigger anything. A check-mode preview that cannot prove its change
// (out.Response.Potential, D6) still simulates delivery - every step
// below runs under the same check flag, so nothing it reaches ever
// mutates managed state regardless of whether the trigger was definite or
// merely potential. By the time out is returned, every fork and target
// lock this task's own attempts held is already released (D35), so a
// handler reaching the same target never deadlocks. Each matching
// handler runs in full, including its own retries, before the next;
// a handler failure stops the remaining ones and applies the normal
// failure policy, exactly like any other task (D7).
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
			publish(TaskOutcome{Task: t.Name, Role: t.Role, Host: h.Name, Diagnostic: true, Err: err})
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

// runLoop drives one host through every item of a loop task, in order,
// as one scheduling unit (D34). Each item gets its own condition
// evaluation and attempt/retry cycle (D14-D15) through runAttempts,
// unaffected by looping. An item left Failed and unhandled - and.errors
// other than ignore - stops the loop, retaining every entry completed so
// far; ignore continues to the next item. The returned aggregate rolls
// every executed item's changed/failed/skipped verdict into one outcome,
// so the caller's ordinary single-task host-drop logic applies unchanged.
func (t Task) runLoop(ctx context.Context, h Host, check bool, sem capacity, items []LoopItem, keyed bool, publish func(TaskOutcome)) TaskOutcome {
	out := TaskOutcome{Host: h.Name, Task: t.Name, Role: t.Role, Save: t.Save, Module: t.Module, Aggregate: true}
	if len(items) == 0 {
		out.Response = &exchange.TaskResponse{Type: exchange.Skipped, SkipReason: exchange.SkipEmptyItems, CheckMode: check}
		out.Result = exchange.EmptyAggregate(keyed)
		markPreview(out.Result, check)
		return out
	}

	save := t.Save != ""
	var entries []exchange.AggregateEntry
	changed, failed, allSkipped := false, false, true
	potential, previewed := false, false
	disposition := exchange.Drop
	stopped := false

	for i, item := range items {
		var one TaskOutcome
		if t.Children != nil {
			one = t.runBlockOnce(ctx, h, check, sem, item.Value, publish)
		} else {
			one = t.runAttempts(ctx, h, check, sem, item.Value)
		}
		one.Iteration = i + 1
		one.Save = ""
		// An item's block already published its leaves. Only a failure the
		// block itself reported still needs announcing.
		if publish != nil && (!one.Aggregate || (one.Diagnostic && one.Err == nil)) {
			publish(one)
		}
		if one.Err != nil {
			out.Err = one.Err
			out.Diagnostic = one.Diagnostic
			return out
		}
		if one.Response == nil {
			out.Err = fmt.Errorf("task %q: item %d: module returned no response", t.Name, i+1)
			return out
		}
		if one.Response.Type != exchange.Skipped {
			allSkipped = false
		}
		if c, _ := one.Result["changed"].(bool); c {
			changed = true
		}
		if f, _ := one.Result["failed"].(bool); f {
			failed = true
		}
		if one.Response.Potential {
			potential = true
		}
		previewed = previewed || one.Result["check_mode"] == true
		if save {
			entries = append(entries, exchange.AggregateEntry{Key: item.Key, Item: item.Value, Result: one.Result})
		}
		if one.Failed() {
			// Never reached with Disposition == Ignore: outcome.Failed()
			// is false for an ignored failure, so only an unhandled one
			// stops the loop here.
			disposition = one.Response.Disposition
			stopped = true
			break
		}
	}
	if failed && !stopped {
		// The loop ran to completion despite a failure, so every one it
		// saw must have been ignored - an unhandled failure would have
		// broken out above instead, stamping its own disposition.
		disposition = exchange.Ignore
	}

	out.Response = &exchange.TaskResponse{Type: aggregateVerdict(changed, failed, allSkipped), Disposition: disposition, CheckMode: check, Potential: potential}
	out.Result = exchange.BuildAggregate(keyed, entries, changed, failed, allSkipped)
	markPreview(out.Result, previewed)
	return out
}

// aggregateVerdict rolls every executed item or child's verdict into the
// single Response.Type a loop's or block's own aggregate outcome carries
// (D15-D16): any failure, even one every item ignored, reports Failed so
// the saved result and outcome.Failed's Disposition check see it;
// outcome.Failed() itself still tells an ignored-only aggregate from one
// that must drop its host.
func aggregateVerdict(changed, failed, allSkipped bool) exchange.Response {
	switch {
	case failed:
		return exchange.Failed
	case changed:
		return exchange.Executed
	case allSkipped:
		return exchange.Skipped
	default:
		return exchange.Validated
	}
}

// runAttempts executes one item (or the task itself, when item is nil),
// repeating preparation, query and dispatch for as many attempts as
// and.retry allows (D14, D35): a fork is acquired fresh for each attempt
// and released before any retry delay, so a host waiting out and.delay
// never holds capacity another eligible host could use. Only a Failed
// response - never a Go error, always one of the fatal classes D13
// carves out - is eligible for another attempt. Exhausting every attempt
// still Failed stamps t.OnFailure; nothing about an intermediate attempt
// is ever reported to the caller.
func (t Task) runAttempts(ctx context.Context, h Host, check bool, sem capacity, item any) TaskOutcome {
	out := TaskOutcome{Host: h.Name, Task: t.Name, Role: t.Role, Save: t.Save, Module: t.Module}
	for attempt := 1; ; attempt++ {
		out.Request, out.Response, out.Result = nil, nil, nil
		if err := ctx.Err(); err != nil {
			out.Err = err
			return out
		}
		host := h
		release, err := t.admit(ctx, &host, item)
		if err != nil {
			out.Err = err
			return out
		}
		if err := sem.acquire(ctx); err != nil {
			release()
			out.Err = err
			return out
		}
		out.Err = t.attempt(ctx, &host, check, &out)
		release()
		if out.Err == nil {
			// A command suppressed by check mode was never attempted.
			previewed := out.Response.Type == exchange.Skipped && out.Request != nil && out.Request.Type == exchange.Execute
			if t.Retries > 0 && out.Request != nil && !previewed {
				out.Response.Attempts = attempt
			}
			out.Result, out.Err = exchange.BuildResult(out.Request, out.Response)
			if out.Err == nil && t.Report != nil {
				out.Err = t.Report(&out, host.Vars)
			}
		}
		retry := out.Err == nil && out.Response.Type == exchange.Failed && attempt <= t.Retries
		if out.Err != nil {
			out.Result = nil
		} else if !retry && out.Response.Type == exchange.Failed {
			if out.Response.Disposition == exchange.Drop {
				out.Response.Disposition = t.OnFailure
			}
			// Cancel queued work before releasing the fork or publishing events.
			if out.Response.Disposition == exchange.Abort && t.abort != nil {
				t.abort()
			}
		}
		sem.release()
		if !retry {
			return out
		}
		if t.onDelay != nil {
			t.onDelay()
		}
		sleep(ctx, t.Delay)
	}
}

// admit resolves and locks this attempt's target ahead of fork
// acquisition (D35), or no-ops when t.Admit is nil.
func (t Task) admit(ctx context.Context, h *Host, item any) (func(), error) {
	if t.Admit == nil {
		return func() {}, nil
	}
	return t.Admit(ctx, h, item)
}

// attempt executes one admitted operation. A false condition never queries.
func (t Task) attempt(ctx context.Context, h *Host, check bool, out *TaskOutcome) error {
	if t.Prepare != nil {
		ready, err := t.Prepare(ctx, h)
		if err != nil {
			return err
		}
		if !ready {
			out.Response = &exchange.TaskResponse{Type: exchange.Skipped, SkipReason: exchange.SkipCondition, CheckMode: check}
			return nil
		}
	}
	var err error
	out.Request, out.Response, err = RunTask(ctx, h.Conn, t.Module, h.Vars, check)
	return err
}

// sleep waits for d, or until ctx is cancelled, whichever comes first.
func sleep(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
	}
}
