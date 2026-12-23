// Both schedulers bound work from task preparation through result delivery.
// Task order waits for a whole task round to finish. In host order, hosts
// compete for a free slot again before each task.

package engine

import (
	"context"
	"fmt"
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
	// Handlers resolves and.notify (D3, D7): called once, immediately
	// after this task's own single final outcome - whatever nesting
	// produced it - reports a successful, non-failed change, it returns
	// the matching subscribers to run on h, in delivery order, before h
	// moves on. nil when this task declares no notify. Never called for
	// a loop item or a block child individually - only for the task's
	// own aggregate, when it has one (D3: "Block and loop aggregation
	// define a single trigger at their own level").
	Handlers func(ctx context.Context, h *Host) ([]Task, error)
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
	// Aggregate reports whether this is a loop's or a block's own
	// rolled-up final outcome, as opposed to a non-looping, non-block
	// task's single outcome or one item inside a still-running loop -
	// both of which carry Iteration 0 and 1-plus respectively but are
	// never Aggregate. A caller publishing per-outcome events must skip
	// an Aggregate one: every item or child it rolls up already
	// published its own.
	Aggregate bool
	Request   *exchange.TaskRequest
	Response  *exchange.TaskResponse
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

// runner holds the state shared across one Run call's whole dispatch
// tree, including every block nested inside it: which hosts have already
// dropped out of the play, the fork semaphore every ordinary attempt
// competes for, and the cancellation hook and.errors: abort fires (D13,
// D35). A single instance is threaded through every recursive call a
// block's own children trigger, so a host failing three blocks deep still
// updates the one map the whole play's scheduling decisions read.
type runner struct {
	mu        sync.Mutex
	failed    map[string]error
	abort     func()
	sem       capacity
	checkMode bool
}

func (r *runner) markFailed(host string, err error) {
	r.mu.Lock()
	r.failed[host] = err
	r.mu.Unlock()
}

// unmarkFailed reverses a failure a block's own and.errors: ignore (D9)
// overrides - the host propagated an unhandled child failure to the
// block boundary, but the block itself chooses to resume outside it. A
// no-op if host was never marked, so a caller never needs to check first.
func (r *runner) unmarkFailed(host string) {
	r.mu.Lock()
	delete(r.failed, host)
	r.mu.Unlock()
}

func (r *runner) isFailed(host string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.failed[host] != nil
}

func (r *runner) liveHosts(hosts []*Host) []*Host {
	live := make([]*Host, 0, len(hosts))
	for _, h := range hosts {
		if !r.isFailed(h.Name) {
			live = append(live, h)
		}
	}
	return live
}

// runOne dispatches t against h to completion - every attempt, every
// loop item or, for a block, every descendant - and publishes exactly
// one TaskOutcome for t itself via publish, which every child or item
// along the way has already published its own through. A Failed result
// not overridden to Ignore drops h from the rest of this play (D7).
func (r *runner) runOne(ctx context.Context, h *Host, t Task, publish func(TaskOutcome)) bool {
	t.abort = r.abort
	outcome := t.run(ctx, *h, r.checkMode, r.sem, publish)
	publish(outcome)
	if !outcome.Failed() {
		return true
	}
	err := outcome.Err
	if err == nil {
		err = &taskFailedError{Task: t.Name, Host: h.Name}
	}
	r.markFailed(h.Name, err)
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
		runOne := func(h *Host, t Task) bool { return r.runOne(ctx, h, t, onResult) }
		runHostOrder(hosts, tasks, runOne)
	default:
		r.runTaskOrder(ctx, hosts, tasks, forks, onResult, nil)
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

// runTaskOrder runs every task in tasks across every still-live host in
// hosts before moving to the next, so task N+1 never starts anywhere
// until task N has finished everywhere it is still running.
//
// publish reaches the real top-level caller unchanged at every recursion
// depth a block introduces, so a descendant - however deeply nested -
// is always reported exactly once, at the moment it actually finishes.
// fold, when non-nil, additionally reports every outcome produced
// directly from this tasks list - never anything deeper, which the block
// dispatching it has already folded into its own single outcome first -
// to the block currently accumulating them (D16). It is nil only for the
// play's own top-level dispatch, which has no enclosing block.
//
// ctx is checked between rounds, not just within one: an abort fired by
// any host partway through a round must stop the next task entirely,
// even for a host that finished that same round with no failure of its
// own (D13).
func (r *runner) runTaskOrder(ctx context.Context, hosts []*Host, tasks []Task, forks int, publish func(TaskOutcome), fold func(TaskOutcome)) {
	report := publish
	if fold != nil {
		report = func(out TaskOutcome) {
			fold(out)
			publish(out)
		}
	}
	for _, t := range tasks {
		if ctx.Err() != nil {
			return
		}
		live := r.liveHosts(hosts)
		if len(live) == 0 {
			return
		}
		if t.Children != nil && t.Items == nil {
			r.runBlockTaskOrder(ctx, live, t, forks, publish, fold)
			continue
		}
		// Target waiters must not occupy workers needed by unrelated hosts.
		// Capacity bounds the active attempts in either order.
		var wg sync.WaitGroup
		for _, h := range live {
			if forks > 1 {
				wg.Go(func() { r.runOne(ctx, h, t, report) })
				continue
			}
			if t.Retries == 0 {
				r.runOne(ctx, h, t, report)
				continue
			}
			step := t
			next := make(chan struct{})
			step.onDelay = sync.OnceFunc(func() { close(next) })
			wg.Go(func() {
				defer step.onDelay()
				r.runOne(ctx, h, step, report)
			})
			<-next
		}
		wg.Wait()
	}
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

// runBlockTaskOrder dispatches a non-looping block's own children across
// every host currently entering it, synchronising each child recursively
// across that set - the same barrier semantics an ordinary top-level
// task already applies across the whole play, just scoped to the hosts
// inside this block (D8-D9, D34). A block never acquires a fork itself
// (D35): Enter resolves only its own with.condition, so every child
// competes for the full pool its parent never held a slot of.
func (r *runner) runBlockTaskOrder(ctx context.Context, hosts []*Host, block Task, forks int, publish func(TaskOutcome), fold func(TaskOutcome)) {
	report := publish
	if fold != nil {
		report = func(out TaskOutcome) {
			fold(out)
			publish(out)
		}
	}

	type entryResult struct {
		entered bool
		err     error
	}
	results := make([]entryResult, len(hosts))
	var wg sync.WaitGroup
	for i, h := range hosts {
		wg.Go(func() {
			entered, err := block.enter(ctx, h, nil)
			results[i] = entryResult{entered: entered, err: err}
		})
	}
	wg.Wait()

	var entered []*Host
	for i, h := range hosts {
		switch {
		case results[i].err != nil:
			r.markFailed(h.Name, results[i].err)
			out := blockOutcome(block, h.Name)
			out.Err = results[i].err
			report(out)
		case !results[i].entered:
			out := blockOutcome(block, h.Name)
			out.Response = &exchange.TaskResponse{Type: exchange.Skipped, SkipReason: exchange.SkipCondition, CheckMode: r.checkMode}
			out.Result = exchange.EmptyBlockAggregate(block.Save != "")
			report(out)
		default:
			entered = append(entered, h)
		}
	}
	if len(entered) == 0 {
		return
	}

	acc := newBlockAccumulator()
	r.runTaskOrder(ctx, entered, block.Children, forks, publish, acc.fold)

	for _, h := range entered {
		out := acc.finalize(block, h.Name, r.checkMode)
		if out.Err == nil && out.Response != nil {
			switch out.Response.Disposition {
			case exchange.Abort:
				if r.abort != nil {
					r.abort()
				}
			case exchange.Ignore:
				r.unmarkFailed(h.Name)
			}
		}
		if out.Err == nil && block.Report != nil {
			if err := block.Report(&out, h.Vars); err != nil {
				out.Err = err
			}
		}
		block.abort = r.abort
		out = block.deliver(ctx, *h, r.checkMode, r.sem, report, out)
		report(out)
	}
}

// blockOutcome builds the shell of a block's own TaskOutcome - no
// Module, always Aggregate, since a block is never one module's single
// result (D8).
func blockOutcome(block Task, host string) TaskOutcome {
	return TaskOutcome{Host: host, Task: block.Name, Role: block.Role, Save: block.Save, Aggregate: true}
}

// blockAccumulator folds every immediate child's outcome from one
// non-looping block's recursive dispatch (D16), per host, into the
// rolled-up verdict and named results that block's own finalize builds.
// A grandchild - anything beneath an immediate child that is itself a
// block - never reaches this accumulator directly: it is already folded
// into that nested block's own single outcome before fold ever sees it.
type blockAccumulator struct {
	mu          sync.Mutex
	errs        map[string]error
	changed     map[string]bool
	failed      map[string]bool
	potential   map[string]bool
	sawExecuted map[string]bool
	stopped     map[string]bool
	disposition map[string]exchange.Disposition
	entries     map[string][]exchange.BlockChildEntry
}

func newBlockAccumulator() *blockAccumulator {
	return &blockAccumulator{
		errs:        map[string]error{},
		changed:     map[string]bool{},
		failed:      map[string]bool{},
		potential:   map[string]bool{},
		sawExecuted: map[string]bool{},
		stopped:     map[string]bool{},
		disposition: map[string]exchange.Disposition{},
		entries:     map[string][]exchange.BlockChildEntry{},
	}
}

// fold records one immediate child's finished outcome for out.Host. A Go
// error is remembered but never evaluated further - the same convention
// an ordinary loop's own aggregation already follows, since it can never
// be ignored or hidden by reporting (D13). An unhandled failure (Failed,
// Disposition still Drop or escalated to Abort by the child's own
// and.errors) stops this host's remaining siblings - the caller's own
// live-host filtering enforces that by excluding it from later rounds;
// fold only remembers which disposition propagated.
func (a *blockAccumulator) fold(out TaskOutcome) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if out.Err != nil {
		if _, ok := a.errs[out.Host]; !ok {
			a.errs[out.Host] = out.Err
		}
		return
	}
	if out.Response != nil && out.Response.Type != exchange.Skipped {
		a.sawExecuted[out.Host] = true
	}
	if c, _ := out.Result["changed"].(bool); c {
		a.changed[out.Host] = true
	}
	if f, _ := out.Result["failed"].(bool); f {
		a.failed[out.Host] = true
	}
	if out.Response != nil && out.Response.Potential {
		a.potential[out.Host] = true
	}
	if out.Save != "" {
		a.entries[out.Host] = append(a.entries[out.Host], exchange.BlockChildEntry{Save: out.Save, Result: out.Result})
	}
	if out.Failed() {
		if _, ok := a.disposition[out.Host]; !ok {
			a.disposition[out.Host] = out.Response.Disposition
			a.stopped[out.Host] = true
		}
	}
}

// finalize assembles block's own rolled-up TaskOutcome for host from
// whatever immediate children fold observed. An unhandled propagated
// failure (stopped) resolves through block's own and.errors (D9) exactly
// as an ordinary task's does through its own; a host that ran to
// completion despite only individually-ignored child failures reports
// Ignore without the block's own policy ever applying, since nothing
// propagated to this boundary at all.
func (a *blockAccumulator) finalize(block Task, host string, check bool) TaskOutcome {
	a.mu.Lock()
	err := a.errs[host]
	changed, failed, sawExecuted := a.changed[host], a.failed[host], a.sawExecuted[host]
	potential := a.potential[host]
	stopped, disposition := a.stopped[host], a.disposition[host]
	entries := a.entries[host]
	a.mu.Unlock()

	out := blockOutcome(block, host)
	if err != nil {
		out.Err = err
		return out
	}
	switch {
	case stopped:
		if disposition == exchange.Drop {
			disposition = block.OnFailure
		}
	case failed:
		disposition = exchange.Ignore
	}
	allSkipped := !sawExecuted
	out.Response = &exchange.TaskResponse{Type: aggregateVerdict(changed, failed, allSkipped), Disposition: disposition, CheckMode: check, Potential: potential}
	out.Result = exchange.BuildBlockAggregate(block.Save != "", entries, changed, failed, allSkipped)
	return out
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

// enter evaluates this block's own with.condition for h, via Enter -
// never for an ordinary task, which has no entry concept distinct from
// its own attempt. true, nil for an ordinary task (Enter nil), so a
// caller never needs to branch on which kind of Task it is dispatching.
func (t Task) enter(ctx context.Context, h *Host, item any) (bool, error) {
	if t.Enter == nil {
		return true, nil
	}
	return t.Enter(ctx, h, item)
}

// run executes t against h. An ordinary, non-looping, non-block task
// (t.Items and t.Children both nil) runs exactly one item-less attempt
// sequence and that is also the returned outcome. A looping task (D15)
// resolves its items once here, at entry, then runs each one through the
// same attempt sequence as one scheduling unit (D34): no task barrier
// appears between items, only between whole loops. A non-looping block
// dispatches here only in host order, or for one host already selected
// by runBlockTaskOrder in task order; a looping block, like an ordinary
// loop, always dispatches here directly, in either order, since its own
// iterations are never barriered against other hosts. onItem is called
// once per completed item or child, purely to publish its event - never
// to decide whether the host survives, which only the single outcome
// this method returns controls.
func (t Task) run(ctx context.Context, h Host, check bool, sem capacity, onItem func(TaskOutcome)) TaskOutcome {
	out := t.runCore(ctx, h, check, sem, onItem)
	return t.deliver(ctx, h, check, sem, onItem, out)
}

// runCore is t.run before immediate handler delivery - split out purely
// so deliver has one place to wrap every path's return value.
func (t Task) runCore(ctx context.Context, h Host, check bool, sem capacity, onItem func(TaskOutcome)) TaskOutcome {
	if t.Children != nil {
		if t.Items == nil {
			return t.runBlockOnce(ctx, h, check, sem, nil, onItem)
		}
		return t.runBlockLoop(ctx, h, check, sem, onItem)
	}
	if t.Items == nil {
		return t.runAttempts(ctx, h, check, sem, nil)
	}
	items, keyed, err := t.Items(ctx, &h)
	if err != nil {
		return TaskOutcome{Host: h.Name, Task: t.Name, Role: t.Role, Save: t.Save, Module: t.Module, Aggregate: true, Err: err}
	}
	return t.runLoop(ctx, h, check, sem, items, keyed, onItem)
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
func (t Task) deliver(ctx context.Context, h Host, check bool, sem capacity, onItem func(TaskOutcome), out TaskOutcome) TaskOutcome {
	if t.Handlers == nil || out.Err != nil || out.Response == nil {
		return out
	}
	changed, _ := out.Result["changed"].(bool)
	failed, _ := out.Result["failed"].(bool)
	if failed || (!changed && !out.Response.Potential) {
		return out
	}
	steps, err := t.Handlers(ctx, &h)
	if err != nil {
		out.Err = err
		return out
	}
	for _, step := range steps {
		step.abort = t.abort
		one := step.run(ctx, h, check, sem, onItem)
		if onItem != nil {
			onItem(one)
		}
		if one.Failed() {
			// An unhandled handler failure uses the normal failure policy
			// (D7): fold it into out.Err so the host drops exactly as it
			// would for any other failed task, in both execution orders.
			// The triggering task's own change genuinely happened - this
			// only means the unit as a whole, including what it set off,
			// did not finish cleanly.
			out.Err = &handlerFailedError{Task: t.Name, Handler: one.Task, Host: h.Name, cause: one.Err}
			break
		}
	}
	return out
}

// handlerFailedError reports an immediately-dispatched handler (D3, D7)
// left Failed and unhandled after its own retries and and.errors - the
// triggering task's host drops from the play exactly as it would for any
// other unhandled failure.
type handlerFailedError struct {
	Task    string
	Handler string
	Host    string
	cause   error
}

func (e *handlerFailedError) Error() string {
	if e.cause != nil {
		return fmt.Sprintf("task %q: handler %q failed on host %q: %v", e.Task, e.Handler, e.Host, e.cause)
	}
	return fmt.Sprintf("task %q: handler %q failed on host %q", e.Task, e.Handler, e.Host)
}

func (e *handlerFailedError) Unwrap() error { return e.cause }

// runLoop drives one host through every item of a loop task, in order,
// as one scheduling unit (D34). Each item gets its own condition
// evaluation and attempt/retry cycle (D14-D15) through runAttempts,
// unaffected by looping. An item left Failed and unhandled - and.errors
// other than ignore - stops the loop, retaining every entry completed so
// far; ignore continues to the next item. The returned aggregate rolls
// every executed item's changed/failed/skipped verdict into one outcome,
// so the caller's ordinary single-task host-drop logic applies unchanged.
func (t Task) runLoop(ctx context.Context, h Host, check bool, sem capacity, items []LoopItem, keyed bool, onItem func(TaskOutcome)) TaskOutcome {
	out := TaskOutcome{Host: h.Name, Task: t.Name, Role: t.Role, Save: t.Save, Module: t.Module, Aggregate: true}
	if len(items) == 0 {
		out.Response = &exchange.TaskResponse{Type: exchange.Skipped, SkipReason: exchange.SkipEmptyItems, CheckMode: check}
		out.Result = exchange.EmptyAggregate(keyed)
		return out
	}

	save := t.Save != ""
	var entries []exchange.AggregateEntry
	changed, failed, allSkipped := false, false, true
	potential := false
	disposition := exchange.Drop
	stopped := false

	for i, item := range items {
		one := t.runAttempts(ctx, h, check, sem, item.Value)
		one.Iteration = i + 1
		one.Save = ""
		if onItem != nil {
			onItem(one)
		}
		if one.Err != nil {
			out.Err = one.Err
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
	return out
}

// runBlockOnce runs block's own children in order, for exactly one host,
// one entry (D8-D9): Enter resolves with.condition once, then each
// child dispatches through its own ordinary attempt/retry/loop cycle via
// child.run, entirely unaffected by being nested - a grandchild several
// blocks deep still retries, reports and saves exactly as it would at
// the top level. An unhandled child failure stops remaining siblings
// (D9); and.errors: ignore on the child itself never reaches here, since
// outcome.Failed() is already false for it, so the loop simply continues.
// Never acquires sem for the block itself (D35): only Enter's condition
// check runs here, outside any fork, so every child competes for the
// full pool its parent never held a slot of.
func (t Task) runBlockOnce(ctx context.Context, h Host, check bool, sem capacity, item any, onResult func(TaskOutcome)) TaskOutcome {
	out := blockOutcome(t, h.Name)
	entered, err := t.enter(ctx, &h, item)
	if err != nil {
		out.Err = err
		return out
	}
	if !entered {
		out.Response = &exchange.TaskResponse{Type: exchange.Skipped, SkipReason: exchange.SkipCondition, CheckMode: check}
		out.Result = exchange.EmptyBlockAggregate(t.Save != "")
		return out
	}

	var entries []exchange.BlockChildEntry
	changed, failed, sawExecuted, stopped := false, false, false, false
	potential := false
	disposition := exchange.Drop
	for _, child := range t.Children {
		child.abort = t.abort
		one := child.run(ctx, h, check, sem, onResult)
		if onResult != nil {
			onResult(one)
		}
		if one.Err != nil {
			out.Err = one.Err
			return out
		}
		if one.Response == nil {
			out.Err = fmt.Errorf("block %q: child %q: no response", t.Name, child.Name)
			return out
		}
		if one.Response.Type != exchange.Skipped {
			sawExecuted = true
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
		if child.Save != "" {
			entries = append(entries, exchange.BlockChildEntry{Save: child.Save, Result: one.Result})
		}
		if one.Failed() {
			disposition = one.Response.Disposition
			stopped = true
			break
		}
	}
	if stopped {
		if disposition == exchange.Drop {
			disposition = t.OnFailure
		}
		if disposition == exchange.Abort && t.abort != nil {
			t.abort()
		}
	} else if failed {
		disposition = exchange.Ignore
	}

	allSkipped := !sawExecuted
	out.Response = &exchange.TaskResponse{Type: aggregateVerdict(changed, failed, allSkipped), Disposition: disposition, CheckMode: check, Potential: potential}
	out.Result = exchange.BuildBlockAggregate(t.Save != "", entries, changed, failed, allSkipped)
	if t.Report != nil {
		if err := t.Report(&out, h.Vars); err != nil {
			out.Err = err
		}
	}
	return out
}

// runBlockLoop runs a block once per with.items entry, each iteration a
// fully independent subtree sharing nothing with the others (D9): the
// whole loop, not any one iteration, is the scheduling unit (D34),
// exactly like an ordinary task's own loop - cross-host barriers never
// apply inside it, in either execution order. Each call starts from h's
// own unmodified copy, so an outer loop's own item, if this block is
// itself nested inside one, is never shadowed beyond this call.
func (t Task) runBlockLoop(ctx context.Context, h Host, check bool, sem capacity, onItem func(TaskOutcome)) TaskOutcome {
	out := blockOutcome(t, h.Name)
	items, keyed, err := t.Items(ctx, &h)
	if err != nil {
		out.Err = err
		return out
	}
	if len(items) == 0 {
		out.Response = &exchange.TaskResponse{Type: exchange.Skipped, SkipReason: exchange.SkipEmptyItems, CheckMode: check}
		out.Result = exchange.EmptyAggregate(keyed)
		return out
	}

	save := t.Save != ""
	var entries []exchange.AggregateEntry
	changed, failed, allSkipped := false, false, true
	potential := false
	disposition := exchange.Drop
	stopped := false

	for i, item := range items {
		one := t.runBlockOnce(ctx, h, check, sem, item.Value, onItem)
		one.Iteration = i + 1
		one.Save = ""
		// One iteration's own rolled-up block result is not itself the
		// loop's final aggregate - clearing this lets it publish its own
		// per-iteration event, the same as an ordinary loop's per-item
		// outcome already does.
		one.Aggregate = false
		if onItem != nil {
			onItem(one)
		}
		if one.Err != nil {
			out.Err = one.Err
			return out
		}
		if one.Response == nil {
			out.Err = fmt.Errorf("task %q: item %d: block produced no response", t.Name, i+1)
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
		if save {
			entries = append(entries, exchange.AggregateEntry{Key: item.Key, Item: item.Value, Result: one.Result})
		}
		if one.Failed() {
			disposition = one.Response.Disposition
			stopped = true
			break
		}
	}
	if failed && !stopped {
		disposition = exchange.Ignore
	}

	out.Response = &exchange.TaskResponse{Type: aggregateVerdict(changed, failed, allSkipped), Disposition: disposition, CheckMode: check, Potential: potential}
	out.Result = exchange.BuildAggregate(keyed, entries, changed, failed, allSkipped)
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
			if t.Retries > 0 && out.Request != nil {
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
