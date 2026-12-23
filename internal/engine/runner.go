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
	// final on the first attempt, subject only to OnFailure.
	Retries int
	// Delay is and.delay: how long a failed attempt waits, cancellably
	// and without holding a fork, before the next one.
	Delay time.Duration
	// OnFailure is and.errors resolved to the disposition a response
	// still Failed after every attempt is stamped with (D13) - the zero
	// value, exchange.Drop, drops the host.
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
	// Aggregate reports whether this is a loop's own rolled-up final
	// outcome (D15), as opposed to a non-looping task's single outcome or
	// one item inside a still-running loop - both of which carry
	// Iteration 0 and 1-plus respectively but are never Aggregate. A
	// caller publishing per-outcome events must skip an Aggregate one:
	// every item it rolls up already published its own.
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

// Run executes every task in tasks, in order, against every host in
// hosts, under opts.Strategy and bounded to opts.Forks concurrent task
// executions. onResult is called for every (host, task) outcome; it must
// be safe to call concurrently. Run returns every host that failed,
// keyed by name, mapped to the error that dropped it from the play (D7).
// A task failure removes that host from the remaining play; zero live
// hosts aborts the run. ctx cancellation stops dispatch of further tasks
// and marks any host not yet finished as failed with ctx.Err().
//
// With one fork in task order, first attempts start in inventory order.
// A sleeping retry lets the next host proceed before the retry finishes.
func Run(ctx context.Context, hosts []*Host, tasks []Task, opts Options, onResult func(TaskOutcome)) map[string]error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	var mu sync.Mutex
	failed := make(map[string]error)
	abort := func() { cancel(&abortedError{}) }

	forks := max(1, opts.Forks)
	sem := newCapacity(forks)

	runOne := func(h *Host, t Task) bool {
		t.abort = abort
		outcome := t.run(ctx, *h, opts.CheckMode, sem, onResult)
		onResult(outcome)
		if !outcome.Failed() {
			return true
		}
		err := outcome.Err
		if err == nil {
			err = &taskFailedError{Task: t.Name, Host: h.Name}
		}
		mu.Lock()
		failed[h.Name] = err
		mu.Unlock()
		return false
	}

	switch opts.Strategy {
	case HostOrder:
		runHostOrder(hosts, tasks, runOne)
	default:
		runTaskOrder(ctx, hosts, tasks, failed, forks, runOne)
	}

	if _, aborted := context.Cause(ctx).(*abortedError); aborted {
		// Every host still live when the abort fired - including one
		// never dispatched for this task round - drops from the play too,
		// so no later task or play sees a host that survived only because
		// it was never reached (D13, D35).
		for _, h := range hosts {
			if _, ok := failed[h.Name]; !ok {
				failed[h.Name] = &abortedError{}
			}
		}
	}

	return failed
}

// runTaskOrder runs every task across every still-live host before moving
// to the next task, so task N+1 never starts anywhere until task N has
// finished everywhere it is still running.
// failed is read here without Run's mutex and written under it by the
// workers. That is safe only because each round joins every worker before
// returning, so each task's writes happen-before the next task's reads.
// ctx is checked between rounds, not just within one: an abort fired by
// any host partway through a round must stop the next task entirely, even
// for a host that finished that same round with no failure of its own
// (D13).
func runTaskOrder(ctx context.Context, hosts []*Host, tasks []Task, failed map[string]error, forks int, runOne func(*Host, Task) bool) {
	for _, t := range tasks {
		if ctx.Err() != nil {
			return
		}
		live := make([]*Host, 0, len(hosts))
		for _, h := range hosts {
			if failed[h.Name] == nil {
				live = append(live, h)
			}
		}
		if len(live) == 0 {
			return
		}
		// Target waiters must not occupy workers needed by unrelated hosts.
		// Capacity bounds the active attempts in either order.
		var wg sync.WaitGroup
		for _, h := range live {
			if forks > 1 {
				wg.Go(func() { runOne(h, t) })
				continue
			}
			if t.Retries == 0 {
				runOne(h, t)
				continue
			}
			step := t
			next := make(chan struct{})
			step.onDelay = sync.OnceFunc(func() { close(next) })
			wg.Go(func() {
				defer step.onDelay()
				runOne(h, step)
			})
			<-next
		}
		wg.Wait()
	}
}

// runHostOrder runs each host through its full task list on its own
// schedule - one host can be on task 3 while another is still on task 1.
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

// run executes t against h. An ordinary, non-looping task (t.Items nil)
// runs exactly one item-less attempt sequence and that is also the
// returned outcome. A looping task (D15) resolves its items once here,
// at entry, then runs each one through the same attempt sequence as one
// scheduling unit (D34): no task barrier appears between items, only
// between whole loops. onItem is called once per completed item, purely
// to publish its event - never to decide whether the host survives,
// which only the single aggregate outcome this method returns controls.
func (t Task) run(ctx context.Context, h Host, check bool, sem capacity, onItem func(TaskOutcome)) TaskOutcome {
	if t.Items == nil {
		return t.runAttempts(ctx, h, check, sem, nil)
	}
	items, keyed, err := t.Items(ctx, &h)
	if err != nil {
		return TaskOutcome{Host: h.Name, Task: t.Name, Role: t.Role, Save: t.Save, Module: t.Module, Aggregate: true, Err: err}
	}
	return t.runLoop(ctx, h, check, sem, items, keyed, onItem)
}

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

	out.Response = &exchange.TaskResponse{Type: aggregateVerdict(changed, failed, allSkipped), Disposition: disposition, CheckMode: check}
	out.Result = exchange.BuildAggregate(keyed, entries, changed, failed, allSkipped)
	return out
}

// aggregateVerdict rolls every executed item's verdict into the single
// Response.Type a loop's aggregate outcome carries (D15): any failure,
// even one every item ignored, reports Failed so the saved result and
// outcome.Failed's Disposition check see it; outcome.Failed() itself
// still tells an ignored-only loop from one that must drop its host.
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
