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
	Name   string
	Role   string
	Module Module
	// Save is this task's save: name (D1), opaque to the engine - it is
	// copied onto every TaskOutcome purely for the caller to key its own
	// variable write, same as Role.
	Save string
	// Prepare binds task-local variables and a connection under the forks cap.
	// It receives a copy of the host. Returning false skips the query.
	Prepare func(context.Context, *Host) (bool, error)
	// Retries is and.retry (D14): the number of attempts allowed beyond
	// the first. Zero means a Failed response is final on the first
	// attempt, subject only to OnFailure.
	Retries int
	// Delay is and.delay: how long a failed attempt waits, cancellably
	// and without holding a fork, before the next one.
	Delay time.Duration
	// OnFailure is and.errors resolved to the disposition a response
	// still Failed after every attempt is stamped with (D13) - the zero
	// value, exchange.Drop, drops the host.
	OnFailure exchange.Disposition
	// Admit resolves and serializes access to this attempt's target
	// before a fork is requested (D35, D10): ordinary and delegated work
	// sharing one target queue here instead of racing for forks while
	// blocked on each other. The returned release must run before the
	// next retry's delay, never during it. nil admits unconditionally -
	// callers with no shared target to protect need not supply one.
	Admit func(ctx context.Context, h *Host) (release func(), err error)
}

// Host is one target of a play: its connection and the per-host variable
// map passed to every module call.
type Host struct {
	Name string
	Conn connection.Connection
	Vars map[string]interface{}
}

// TaskOutcome is one host's result for one task. Results are delivered to
// Run's onResult as they complete, from whichever goroutine produced
// them - a caller that needs a stable order sorts by (Task, Host) itself.
type TaskOutcome struct {
	Host     string
	Task     string
	Role     string
	Save     string
	Request  *exchange.TaskRequest
	Response *exchange.TaskResponse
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
	// CheckMode, when set, runs Query alone - no Create, Modify, Remove
	// or Execute call ever happens (D8).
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
// --forks 1 --execution-order task is the one configuration with no
// concurrency at all: each task dispatches to hosts strictly in the order
// hosts was given, so the same play against the same hosts produces a
// byte-identical transcript every run. Every other combination of forks
// and strategy makes no ordering promise.
func Run(ctx context.Context, hosts []*Host, tasks []Task, opts Options, onResult func(TaskOutcome)) map[string]error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var mu sync.Mutex
	failed := make(map[string]error)
	aborted := false

	forks := max(1, opts.Forks)
	sem := newCapacity(forks)

	runOne := func(h *Host, t Task) bool {
		outcome := t.run(ctx, *h, opts.CheckMode, sem)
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
		if outcome.Response != nil && outcome.Response.Disposition == exchange.Abort {
			aborted = true
			cancel()
		}
		mu.Unlock()
		return false
	}

	switch opts.Strategy {
	case HostOrder:
		runHostOrder(ctx, hosts, tasks, runOne)
	default:
		runTaskOrder(ctx, hosts, tasks, failed, forks, runOne)
	}

	if aborted {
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
// workers. That is safe only because runBounded joins every worker before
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
		// A task with no retry configured never sleeps, so the ordered,
		// fixed-size worker pool below is both sufficient and - at
		// --forks 1 - the one configuration with a byte-identical
		// transcript every run. A retrying task needs a goroutine per
		// host instead: a fixed pool's worker stays blocked on one host
		// for its entire retry delay, which would leave every other
		// queued host waiting on a slot the semaphore itself has
		// already freed (D35).
		if t.Retries > 0 {
			runUnordered(live, func(h *Host) { runOne(h, t) })
		} else {
			runBounded(live, forks, func(h *Host) { runOne(h, t) })
		}
	}
}

// runBounded runs fn for every host through a fixed pool of
// min(forks, len(hosts)) workers pulling from one ordered queue - with
// forks == 1 that pool is a single worker, so every host runs strictly in
// the order hosts was given.
func runBounded(hosts []*Host, forks int, fn func(*Host)) {
	workers := min(forks, len(hosts))
	queue := make(chan *Host)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for h := range queue {
				fn(h)
			}
		})
	}
	for _, h := range hosts {
		queue <- h
	}
	close(queue)
	wg.Wait()
}

// runUnordered runs fn for every host concurrently on its own goroutine,
// with no ordering promise: concurrent admission is bounded entirely by
// the capacity fn acquires internally (D35), not by the number of
// goroutines started here, so a host waiting out a retry delay never
// occupies a slot another eligible host could use instead.
func runUnordered(hosts []*Host, fn func(*Host)) {
	var wg sync.WaitGroup
	for _, h := range hosts {
		wg.Go(func() { fn(h) })
	}
	wg.Wait()
}

// runHostOrder runs each host through its full task list on its own
// schedule - one host can be on task 3 while another is still on task 1.
func runHostOrder(ctx context.Context, hosts []*Host, tasks []Task, runOne func(*Host, Task) bool) {
	var wg sync.WaitGroup
	for _, h := range hosts {
		wg.Go(func() {
			for _, t := range tasks {
				if ctx.Err() != nil {
					runOne(h, t) // Record cancellation for this host.
					return
				}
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

// run executes t against h, repeating preparation, query and dispatch for
// as many attempts as and.retry allows (D14, D35): a fork is acquired
// fresh for each attempt and released before any retry delay, so a host
// waiting out and.delay never holds capacity another eligible host could
// use. Only a Failed response - never a Go error, always one of the fatal
// classes D13 carves out - is eligible for another attempt. Exhausting
// every attempt still Failed stamps t.OnFailure; nothing about an
// intermediate attempt is ever reported to the caller.
func (t Task) run(ctx context.Context, h Host, check bool, sem capacity) TaskOutcome {
	out := TaskOutcome{Host: h.Name, Task: t.Name, Role: t.Role, Save: t.Save}
	if err := ctx.Err(); err != nil {
		out.Err = err
		return out
	}

	attempts := 0
	for {
		attempts++
		release, err := t.admit(ctx, &h)
		if err != nil {
			out.Err = err
			return out
		}
		if err := sem.acquire(ctx); err != nil {
			release()
			out.Err = err
			return out
		}
		skipped, err := t.attempt(ctx, &h, check, &out)
		sem.release()
		release()
		if skipped || err != nil {
			return out
		}
		if out.Response == nil || out.Response.Type != exchange.Failed || attempts > t.Retries {
			break
		}
		sleep(ctx, t.Delay)
	}

	if out.Response != nil {
		if t.Retries > 0 {
			out.Response.Attempts = attempts
		}
		if out.Response.Type == exchange.Failed && out.Response.Disposition == exchange.Drop {
			out.Response.Disposition = t.OnFailure
		}
		out.Result, out.Err = exchange.BuildResult(out.Request, out.Response)
	}
	return out
}

// admit resolves and locks this attempt's target ahead of fork
// acquisition (D35), or no-ops when t.Admit is nil.
func (t Task) admit(ctx context.Context, h *Host) (func(), error) {
	if t.Admit == nil {
		return func() {}, nil
	}
	return t.Admit(ctx, h)
}

// attempt runs one prepare/query/dispatch cycle into out, reporting
// skipped for a false condition (never retried) and any error that ends
// the attempt loop outright (an infrastructure failure, never retried;
// ctx cancellation).
func (t Task) attempt(ctx context.Context, h *Host, check bool, out *TaskOutcome) (skipped bool, err error) {
	if t.Prepare != nil {
		ready, prepErr := t.Prepare(ctx, h)
		if prepErr != nil {
			out.Err = prepErr
			return false, prepErr
		}
		if !ready {
			out.Response = exchange.NewTaskResponse()
			out.Response.Type = exchange.Skipped
			out.Response.SkipReason = exchange.SkipCondition
			out.Result, out.Err = exchange.BuildResult(nil, out.Response)
			return true, nil
		}
	}
	out.Request, out.Response, out.Err = RunTask(ctx, h.Conn, t.Module, h.Vars, check)
	return false, out.Err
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
