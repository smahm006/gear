// Tests for D14/D35's retry lifecycle: the engine repeats preparation,
// query and dispatch per attempt, releases its fork during a retry delay
// so another eligible host can progress, and stamps and.errors only once
// every attempt is exhausted.

package engine

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/tasks/exchange"
)

func TestRetryRepeatsQueryPerAttempt(t *testing.T) {
	m := &failNTimesModule{fails: 2}
	hosts := newHosts("solo")
	tasks := []Task{{Name: "t", Module: m, Retries: 2}}

	failed := Run(context.Background(), hosts, tasks, Options{Forks: 1, Strategy: TaskOrder}, func(TaskOutcome) {})

	if len(failed) != 0 {
		t.Fatalf("failed = %v, want none", failed)
	}
	queries, dispatches := m.Counts()
	if queries != 3 {
		t.Fatalf("queries = %d, want 3 - every attempt must re-run Query, not reuse the first verdict", queries)
	}
	if dispatches != 3 {
		t.Fatalf("dispatches = %d, want 3 (1 original + 2 retries)", dispatches)
	}
}

// TestRetryFreshQueryObservesAPartialChange proves a retry's Query call is
// not just repeated but actually consulted: once Create partially applies
// real state, the next attempt's fresh Query reports the task already
// matched, so the engine never calls Create again.
func TestRetryFreshQueryObservesAPartialChange(t *testing.T) {
	m := &partialChangeModule{}
	hosts := newHosts("solo")
	tasks := []Task{{Name: "t", Module: m, Retries: 1}}

	var outcome TaskOutcome
	failed := Run(context.Background(), hosts, tasks, Options{Forks: 1, Strategy: TaskOrder}, func(o TaskOutcome) {
		outcome = o
	})

	if len(failed) != 0 {
		t.Fatalf("failed = %v, want none - the second attempt's fresh query should see a match", failed)
	}
	queries, creates := m.Counts()
	if queries != 2 {
		t.Fatalf("queries = %d, want 2", queries)
	}
	if creates != 1 {
		t.Fatalf("creates = %d, want 1 - the second attempt's query matched, so Create must not run again", creates)
	}
	if outcome.Response.Type != exchange.Validated {
		t.Fatalf("response type = %v, want Validated", outcome.Response.Type)
	}
}

func TestRetryAttemptsFieldCountsEveryAttempt(t *testing.T) {
	m := &failNTimesModule{fails: 2}
	hosts := newHosts("solo")
	tasks := []Task{{Name: "t", Module: m, Retries: 5}}

	var outcome TaskOutcome
	Run(context.Background(), hosts, tasks, Options{Forks: 1, Strategy: TaskOrder}, func(o TaskOutcome) {
		outcome = o
	})

	if outcome.Response.Attempts != 3 {
		t.Fatalf("Attempts = %d, want 3 (2 failures then success)", outcome.Response.Attempts)
	}
	if got, ok := outcome.Result["attempts"]; !ok || got != 3 {
		t.Fatalf("result[attempts] = %v, want 3", got)
	}
}

func TestRetryWithNoAndRetryNeverSetsAttempts(t *testing.T) {
	m := &alwaysFailsModule{}
	hosts := newHosts("solo")
	tasks := []Task{{Name: "t", Module: m}}

	var outcome TaskOutcome
	Run(context.Background(), hosts, tasks, Options{Forks: 1, Strategy: TaskOrder}, func(o TaskOutcome) {
		outcome = o
	})

	if _, ok := outcome.Result["attempts"]; ok {
		t.Fatalf("result[attempts] = %v, want absent - and.retry was never configured", outcome.Result["attempts"])
	}
}

func TestRetrySixAttemptsOnFiveRetriesThenAppliesErrorPolicy(t *testing.T) {
	m := &alwaysFailsModule{}
	hosts := newHosts("solo")
	tasks := []Task{{Name: "t", Module: m, Retries: 5, OnFailure: exchange.Ignore}}

	var outcome TaskOutcome
	failed := Run(context.Background(), hosts, tasks, Options{Forks: 1, Strategy: TaskOrder}, func(o TaskOutcome) {
		outcome = o
	})

	if len(failed) != 0 {
		t.Fatalf("failed = %v, want none - and.errors: ignore must keep the host in the play", failed)
	}
	if got := m.Calls(); got != 6 {
		t.Fatalf("Execute calls = %d, want 6 (1 original + 5 retries)", got)
	}
	if outcome.Response.Type != exchange.Failed {
		t.Fatalf("response type = %v, want Failed - ignore keeps the failure visible", outcome.Response.Type)
	}
	if outcome.Response.Disposition != exchange.Ignore {
		t.Fatalf("disposition = %v, want Ignore", outcome.Response.Disposition)
	}
	if outcome.Response.Attempts != 6 {
		t.Fatalf("Attempts = %d, want 6", outcome.Response.Attempts)
	}
}

func TestRetryExhaustionDropsHostUnderDefaultFailPolicy(t *testing.T) {
	m := &alwaysFailsModule{}
	hosts := newHosts("solo")
	tasks := []Task{{Name: "t", Module: m, Retries: 2}}

	failed := Run(context.Background(), hosts, tasks, Options{Forks: 1, Strategy: TaskOrder}, func(TaskOutcome) {})

	if _, ok := failed["solo"]; !ok {
		t.Fatalf("failed = %v, want \"solo\" present - the default fail policy drops the host once retries are exhausted", failed)
	}
	if got := m.Calls(); got != 3 {
		t.Fatalf("Execute calls = %d, want 3 (1 original + 2 retries)", got)
	}
}

func TestRetryAbortAfterExhaustionCancelsEveryHost(t *testing.T) {
	hosts := newHosts("good", "bad")
	m := &alwaysFailsModule{}
	second := &countingModule{}
	tasks := []Task{
		{Name: "first", Module: m, Retries: 1, OnFailure: exchange.Abort},
		{Name: "second", Module: second},
	}

	failed := Run(context.Background(), hosts, tasks, Options{Forks: 2, Strategy: TaskOrder}, func(TaskOutcome) {})

	if len(failed) != len(hosts) {
		t.Fatalf("failed = %v, want both hosts dropped by abort, exhausted independently", failed)
	}
	if got := second.Count(); got != 0 {
		t.Fatalf("second task ran %d times, want 0 - abort must prevent every later task", got)
	}
}

// TestRetryNoIntermediateNotifications proves onResult - the sole place a
// result becomes an event or a save - fires exactly once per host per
// task, no matter how many attempts it took.
func TestRetryNoIntermediateNotifications(t *testing.T) {
	m := &failNTimesModule{fails: 3}
	hosts := newHosts("solo")
	tasks := []Task{{Name: "t", Module: m, Retries: 3}}

	var mu sync.Mutex
	calls := 0
	Run(context.Background(), hosts, tasks, Options{Forks: 1, Strategy: TaskOrder}, func(TaskOutcome) {
		mu.Lock()
		calls++
		mu.Unlock()
	})

	if calls != 1 {
		t.Fatalf("onResult called %d times, want exactly 1 despite 4 attempts", calls)
	}
}

// TestRetryDelayIsCancellable proves a host waiting out and.delay is
// released by context cancellation rather than sleeping it out in full.
func TestRetryDelayIsCancellable(t *testing.T) {
	m := &alwaysFailsModule{}
	hosts := newHosts("solo")
	tasks := []Task{{Name: "t", Module: m, Retries: 5, Delay: time.Hour}}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan map[string]error, 1)
	go func() {
		done <- Run(ctx, hosts, tasks, Options{Forks: 1, Strategy: TaskOrder}, func(TaskOutcome) {})
	}()

	// Give the first attempt time to fail and enter its delay, then
	// cancel - Run must return promptly rather than after an hour.
	deadline := time.Now().Add(2 * time.Second)
	for m.Calls() < 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()

	select {
	case failed := <-done:
		if err := failed["solo"]; err != context.Canceled {
			t.Fatalf("failed[solo] = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after cancelling a host asleep in its retry delay")
	}
}

// TestRetryReleasesCapacityForAnotherHostDuringDelay proves D35: a host
// sleeping out its retry delay does not hold a fork a peer could use
// instead, even with forks == 1. It drives Task.run directly on a shared
// capacity of one, starting "slow" first and only starting "fast" once
// slow has had the chance to run to its own blocking point (synctest's
// virtual clock never advances while a goroutine still has non-blocking
// work left to do, so by the time our own short real sleep elapses, slow
// is already parked in its retry delay) - this pins down which host wins
// the only fork, which Run's own concurrent dispatch does not promise.
// If the fix regressed back to holding capacity through the sleep, fast
// would only run after slow's entire retry cycle finishes, at or after
// the 5-second delay, rather than during it.
// onceThenFailModule fails every call but records the moment its first
// one returned, so a test can pin a "before its retry delay elapses"
// deadline without depending on when the whole retry cycle finishes.
type onceThenFailModule struct {
	mu       sync.Mutex
	didFirst bool
	firstEnd time.Time
}

func (m *onceThenFailModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}

func (m *onceThenFailModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Failed
	m.mu.Lock()
	if !m.didFirst {
		m.didFirst = true
		m.firstEnd = time.Now()
	}
	m.mu.Unlock()
	return resp, nil
}

func (m *onceThenFailModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *onceThenFailModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *onceThenFailModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

func TestRetryReleasesCapacityForAnotherHostDuringDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sem := newCapacity(1)
		slowModule := &onceThenFailModule{}
		slow := Task{Name: "t", Module: slowModule, Retries: 1, Delay: 5 * time.Second}
		fast := Task{Name: "t", Module: &countingModule{}}

		var wg sync.WaitGroup
		var fastEnd time.Time
		wg.Add(1)
		go func() {
			defer wg.Done()
			slow.run(context.Background(), Host{Name: "slow"}, false, sem)
		}()

		// Nothing here is ready to run until slow has either finished or
		// blocked on its retry timer, so this sleep's virtual wakeup is
		// guaranteed to land after slow has already failed once and
		// entered its delay.
		time.Sleep(time.Millisecond)

		wg.Add(1)
		go func() {
			defer wg.Done()
			fast.run(context.Background(), Host{Name: "fast"}, false, sem)
			fastEnd = time.Now()
		}()
		wg.Wait()

		deadline := slowModule.firstEnd.Add(5 * time.Second)
		if !fastEnd.Before(deadline) {
			t.Fatalf("fast finished at %v, want strictly before slow's retry at %v - capacity must be released during the delay, not held through it", fastEnd, deadline)
		}
	})
}
