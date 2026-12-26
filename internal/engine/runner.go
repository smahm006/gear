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
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/secrets"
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
	// Kind names the module in parameter diagnostics.
	Kind string
	// Secrets receives the sensitive values that evaluation resolves.
	Secrets *secrets.Registry
	// Sensitive asks the caller to withhold this task's payloads from output.
	Sensitive bool
	// Report classifies the raw result before retry and failure policy.
	Report func(*TaskOutcome, map[string]any) error
	// Save names the host variable the caller binds to the final outcome.
	Save string
	// Prepare binds task-local variables under the forks cap. It receives a copy
	// of the host. Returning false skips the module without evaluating it.
	Prepare func(context.Context, *Host) (bool, error)
	// Connect binds the connection once the module has evaluated, so invalid
	// parameters never reach a target.
	Connect func(context.Context, *Host) error
	// Retries counts extra attempts per host and item. Blocks cannot retry.
	Retries int
	// Delay is and.delay: how long a failed attempt waits, cancellably
	// and without holding a fork, before the next one.
	Delay time.Duration
	// OnFailure applies after retries or when a child propagates a failure. The
	// default drops the host.
	OnFailure exchange.Disposition
	// Admit locks the target before acquiring a fork. Release it before retry
	// delays or handler dispatch. A nil hook permits all attempts.
	Admit func(ctx context.Context, h *Host, item any) (release func(), err error)
	// Items snapshots the loop once per host. The keyed flag determines the result
	// shape even for an empty loop.
	Items func(ctx context.Context, h *Host) (items []LoopItem, keyed bool, err error)
	// Children holds a block's steps. Task order synchronizes each child unless a
	// loop wraps the block.
	Children []Task
	// Enter evaluates the block condition and prepares child variables once per
	// host and iteration.
	Enter func(ctx context.Context, h *Host, item any) (bool, error)
	// Handlers resolves a successful change or potential preview once,
	// after the trigger's save and before the next task on this host.
	Handlers func(ctx context.Context, h *Host, trigger TaskOutcome) ([]Task, error)
}

// Host is one target of a play: its connection and the per-host variable
// map each attempt evaluates against.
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
	// Sensitive is set for a sensitive task, and for an aggregate that holds
	// the result of one.
	Sensitive bool
	// Diagnostic identifies a failure in structural work (loop resolution,
	// block evaluation or reporting, notification routing) without
	// counting a leaf.
	Diagnostic bool
	Request    *exchange.TaskRequest
	Response   *exchange.TaskResponse
	// Result holds the saved fields unless Err is set.
	Result exchange.Result
	Err    error
}

// Options configures one play's run.
type Options struct {
	// Forks limits concurrent attempts across all hosts.
	Forks int
	// Strategy selects the scheduler.
	Strategy Strategy
	// CheckMode suppresses actions except for passive verdicts.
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

// abortedError indicates that another host aborted the play.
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

// Run executes tasks in order per host and returns the errors that dropped hosts
// from the play. The onResult callback must allow concurrent calls, including for
// nested tasks. Cancellation fails unfinished hosts. In task order with one fork,
// first attempts start in inventory order even when retries sleep.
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
		// An abort also drops hosts that have yet to start this round.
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

// startHosts gives each host a worker so target waiters cannot block unrelated
// work. With one fork, a retry delay lets the next host start.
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

// runHostOrder lets each host advance independently through the play.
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

// runBlockTaskOrder finalizes each block on its last child's worker so handlers can
// start before slower peers finish. Release capacity before recursion.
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

// Failed reports whether the host must stop. Ignored failures remain visible in the
// result.
func (o TaskOutcome) Failed() bool {
	if o.Err != nil {
		return true
	}
	return o.Response != nil && o.Response.Type == exchange.Failed && o.Response.Disposition != exchange.Ignore
}

// run publishes one completed task and returns its scheduling outcome,
// including any subsequent handler failure.
func (t Task) run(ctx context.Context, h Host, check bool, sem capacity, publish func(TaskOutcome)) TaskOutcome {
	var out TaskOutcome
	switch {
	case t.Items != nil:
		out = t.runLoop(ctx, h, check, sem, publish)
	case t.Children != nil:
		out = t.runBlockOnce(ctx, h, check, sem, nil, publish)
	default:
		out = t.runAttempts(ctx, h, check, sem, nil)
	}
	return t.deliver(ctx, h, check, sem, publish, out)
}

// aggregateVerdict preserves ignored failures in the result even when the host can
// continue.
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
