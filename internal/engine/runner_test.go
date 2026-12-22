package engine

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/tasks/exchange"
)

func newHosts(names ...string) []*Host {
	conn := connection.NewAbsent()
	hosts := make([]*Host, len(names))
	for i, name := range names {
		hosts[i] = &Host{Name: name, Conn: conn, Vars: map[string]interface{}{"host": name}}
	}
	return hosts
}

func numberedHosts(n int) []*Host {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("host-%d", i)
	}
	return newHosts(names...)
}

func collectResults(results *[]TaskOutcome, mu *sync.Mutex) func(TaskOutcome) {
	return func(o TaskOutcome) {
		mu.Lock()
		*results = append(*results, o)
		mu.Unlock()
	}
}

func TestRun_BothStrategiesExecuteEveryTaskOnEveryHost(t *testing.T) {
	for _, strategy := range []Strategy{TaskOrder, HostOrder} {
		t.Run(strategy.String(), func(t *testing.T) {
			hosts := numberedHosts(3)
			tasks := []Task{
				{Name: "one", Module: &countingModule{}},
				{Name: "two", Module: &countingModule{}},
				{Name: "three", Module: &countingModule{}},
			}
			var mu sync.Mutex
			var results []TaskOutcome

			failed := Run(context.Background(), hosts, tasks, Options{Forks: 4, Strategy: strategy}, collectResults(&results, &mu))

			if len(failed) != 0 {
				t.Fatalf("failed = %v, want none", failed)
			}
			if len(results) != len(hosts)*len(tasks) {
				t.Fatalf("got %d outcomes, want %d (every task on every host)", len(results), len(hosts)*len(tasks))
			}
			seen := make(map[string]int)
			for _, r := range results {
				seen[r.Host+"/"+r.Task]++
			}
			for _, h := range hosts {
				for _, task := range tasks {
					key := h.Name + "/" + task.Name
					if seen[key] != 1 {
						t.Fatalf("%s ran %d times, want exactly 1", key, seen[key])
					}
				}
			}
		})
	}
}

// timelineEntry records when one host executed one task, so the task-order
// and host-order tests can assert the presence or absence of a barrier
// between task rounds without racing on a side channel of their own.
type timelineEntry struct {
	task       int
	host       string
	start, end time.Time
}

type timeline struct {
	mu      sync.Mutex
	entries []timelineEntry
}

func (tl *timeline) add(e timelineEntry) {
	tl.mu.Lock()
	tl.entries = append(tl.entries, e)
	tl.mu.Unlock()
}

func (tl *timeline) forTask(task int) []timelineEntry {
	tl.mu.Lock()
	defer tl.mu.Unlock()
	var out []timelineEntry
	for _, e := range tl.entries {
		if e.task == task {
			out = append(out, e)
		}
	}
	return out
}

func (tl *timeline) latestEnd(task int) time.Time {
	var latest time.Time
	for _, e := range tl.forTask(task) {
		if e.end.After(latest) {
			latest = e.end
		}
	}
	return latest
}

func (tl *timeline) earliestStart(task int) time.Time {
	var earliest time.Time
	for _, e := range tl.forTask(task) {
		if earliest.IsZero() || e.start.Before(earliest) {
			earliest = e.start
		}
	}
	return earliest
}

// timedModule is one task's module. Execute sleeps only for the "slow"
// host, on task index 0 - every other call returns immediately - so
// tests can tell whether a faster host was let into the next task before
// the slow host finished this one.
type timedModule struct {
	index int
	tl    *timeline
}

func (m *timedModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}

func (m *timedModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *timedModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}
func (m *timedModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("not used")
}

func (m *timedModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	host, _ := vars["host"].(string)
	start := time.Now()
	if host == "slow" && m.index == 0 {
		time.Sleep(100 * time.Millisecond)
	}
	end := time.Now()
	m.tl.add(timelineEntry{task: m.index, host: host, start: start, end: end})
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Executed
	return resp, nil
}

func TestRun_TaskOrderNeverStartsNextTaskBeforeEveryHostFinishes(t *testing.T) {
	tl := &timeline{}
	hosts := newHosts("slow", "fast")
	tasks := []Task{
		{Name: "zero", Module: &timedModule{index: 0, tl: tl}},
		{Name: "one", Module: &timedModule{index: 1, tl: tl}},
	}

	failed := Run(context.Background(), hosts, tasks, Options{Forks: 2, Strategy: TaskOrder}, func(TaskOutcome) {})

	if len(failed) != 0 {
		t.Fatalf("failed = %v, want none", failed)
	}
	taskZeroEnd := tl.latestEnd(0)
	taskOneStart := tl.earliestStart(1)
	if taskOneStart.Before(taskZeroEnd) {
		t.Fatalf("task 1 started at %v before task 0's slowest host finished at %v - task order must insert a barrier", taskOneStart, taskZeroEnd)
	}
}

func TestRun_HostOrderDoesNotBarrier(t *testing.T) {
	tl := &timeline{}
	hosts := newHosts("slow", "fast")
	tasks := []Task{
		{Name: "zero", Module: &timedModule{index: 0, tl: tl}},
		{Name: "one", Module: &timedModule{index: 1, tl: tl}},
	}

	failed := Run(context.Background(), hosts, tasks, Options{Forks: 2, Strategy: HostOrder}, func(TaskOutcome) {})

	if len(failed) != 0 {
		t.Fatalf("failed = %v, want none", failed)
	}
	taskZeroSlowEnd := tl.latestEnd(0)
	taskOneStart := tl.earliestStart(1)
	if !taskOneStart.Before(taskZeroSlowEnd) {
		t.Fatalf("expected the fast host to start task 1 (at %v) before the slow host finished task 0 (at %v) - host order must not barrier", taskOneStart, taskZeroSlowEnd)
	}
}

func TestRun_ForksCapIsNeverExceeded(t *testing.T) {
	for _, strategy := range []Strategy{TaskOrder, HostOrder} {
		t.Run(strategy.String(), func(t *testing.T) {
			const forks = 3
			const hostCount = 10

			var mu sync.Mutex
			current, peak := 0, 0
			enter := func() {
				mu.Lock()
				current++
				if current > peak {
					peak = current
				}
				mu.Unlock()
			}
			leave := func() {
				mu.Lock()
				current--
				mu.Unlock()
			}

			hosts := numberedHosts(hostCount)
			tasks := []Task{{Name: "only", Module: &concurrencyModule{enter: enter, leave: leave, delay: 15 * time.Millisecond}}}

			failed := Run(context.Background(), hosts, tasks, Options{Forks: forks, Strategy: strategy}, func(TaskOutcome) {})

			if len(failed) != 0 {
				t.Fatalf("failed = %v, want none", failed)
			}
			mu.Lock()
			gotPeak := peak
			mu.Unlock()
			if gotPeak > forks {
				t.Fatalf("peak concurrent executions = %d, want <= %d (the forks cap)", gotPeak, forks)
			}
			if gotPeak < forks {
				t.Fatalf("peak concurrent executions = %d, want exactly %d - otherwise this test cannot tell the cap from an accident of scheduling", gotPeak, forks)
			}
		})
	}
}

func TestRun_FailedHostReceivesNoFurtherTasks(t *testing.T) {
	for _, strategy := range []Strategy{TaskOrder, HostOrder} {
		t.Run(strategy.String(), func(t *testing.T) {
			hosts := newHosts("good", "bad")
			first := &perHostModule{verdict: exchange.NeedsCreation, failHost: "bad", failErr: fmt.Errorf("boom"), succeeded: exchange.Created}
			second := &countingModule{}
			third := &countingModule{}
			tasks := []Task{
				{Name: "first", Module: first},
				{Name: "second", Module: second},
				{Name: "third", Module: third},
			}

			failed := Run(context.Background(), hosts, tasks, Options{Forks: 2, Strategy: strategy}, func(TaskOutcome) {})

			if _, ok := failed["bad"]; !ok {
				t.Fatalf("failed = %v, want \"bad\" present", failed)
			}
			if _, ok := failed["good"]; ok {
				t.Fatalf("failed = %v, want \"good\" absent", failed)
			}
			// second and third ran once per surviving host only ("good"),
			// never for "bad".
			if got := second.Count(); got != 1 {
				t.Fatalf("second task ran %d times, want 1 (only the surviving host)", got)
			}
			if got := third.Count(); got != 1 {
				t.Fatalf("third task ran %d times, want 1 (only the surviving host)", got)
			}
		})
	}
}

func TestRun_AllHostsFailingAborts(t *testing.T) {
	hosts := numberedHosts(3)
	first := &alwaysFailModule{failErr: fmt.Errorf("boom")}
	second := &countingModule{}
	tasks := []Task{
		{Name: "first", Module: first},
		{Name: "second", Module: second},
	}

	failed := Run(context.Background(), hosts, tasks, Options{Forks: 3, Strategy: TaskOrder}, func(TaskOutcome) {})

	if len(failed) != len(hosts) {
		t.Fatalf("failed = %v, want all %d hosts", failed, len(hosts))
	}
	if got := second.Count(); got != 0 {
		t.Fatalf("second task ran %d times, want 0 - the playbook must abort once no host is live", got)
	}
}

func TestRun_IgnoredFailureStaysInThePlayAndIsReportedFailed(t *testing.T) {
	for _, strategy := range []Strategy{TaskOrder, HostOrder} {
		t.Run(strategy.String(), func(t *testing.T) {
			hosts := newHosts("good", "bad")
			first := &dispositionModule{failHost: "bad", disposition: exchange.Ignore}
			second := &countingModule{}
			tasks := []Task{
				{Name: "first", Module: first},
				{Name: "second", Module: second},
			}
			var mu sync.Mutex
			var results []TaskOutcome

			failed := Run(context.Background(), hosts, tasks, Options{Forks: 2, Strategy: strategy}, collectResults(&results, &mu))

			if len(failed) != 0 {
				t.Fatalf("failed = %v, want none - an ignored failure must not drop its host", failed)
			}
			if got := second.Count(); got != 2 {
				t.Fatalf("second task ran %d times, want 2 - both hosts, including the one that failed, must continue", got)
			}
			var badFirst *TaskOutcome
			for i := range results {
				if results[i].Host == "bad" && results[i].Task == "first" {
					badFirst = &results[i]
				}
			}
			if badFirst == nil {
				t.Fatal("no outcome recorded for bad/first")
			}
			if badFirst.Response.Type != exchange.Failed {
				t.Fatalf("bad/first response type = %v, want Failed - ignore keeps the failure visible", badFirst.Response.Type)
			}
		})
	}
}

// Task order has an explicit round barrier between tasks, so the next
// round can never start until the aborting host's cancellation has
// already happened - this assertion is exact, not timing-dependent.
func TestRun_AbortDropsEveryHostAndStopsFurtherTasks_TaskOrder(t *testing.T) {
	hosts := newHosts("good", "bad")
	first := &dispositionModule{failHost: "bad", disposition: exchange.Abort}
	second := &countingModule{}
	tasks := []Task{
		{Name: "first", Module: first},
		{Name: "second", Module: second},
	}

	failed := Run(context.Background(), hosts, tasks, Options{Forks: 2, Strategy: TaskOrder}, func(TaskOutcome) {})

	if len(failed) != len(hosts) {
		t.Fatalf("failed = %v, want all %d hosts dropped by the abort", failed, len(hosts))
	}
	if got := second.Count(); got != 0 {
		t.Fatalf("second task ran %d times, want 0 - abort must prevent every later task on every host", got)
	}
}

// Host order has no round barrier - a surviving host races the aborting
// one into its next task. survivorDelay gives cancellation a wide head
// start, so in practice the surviving host observes it before trying to
// start "second"; D35 only promises "where supported", not an airtight
// guarantee.
func TestRun_AbortDropsEveryHostAndStopsFurtherTasks_HostOrder(t *testing.T) {
	hosts := newHosts("good", "bad")
	first := &dispositionModule{failHost: "bad", disposition: exchange.Abort, survivorDelay: 50 * time.Millisecond}
	second := &countingModule{}
	tasks := []Task{
		{Name: "first", Module: first},
		{Name: "second", Module: second},
	}

	failed := Run(context.Background(), hosts, tasks, Options{Forks: 2, Strategy: HostOrder}, func(TaskOutcome) {})

	if len(failed) != len(hosts) {
		t.Fatalf("failed = %v, want all %d hosts dropped by the abort", failed, len(hosts))
	}
	if got := second.Count(); got != 0 {
		t.Fatalf("second task ran %d times, want 0 - abort must prevent every later task on every host", got)
	}
}

func TestRun_ContextCancellationStopsRunners(t *testing.T) {
	hosts := numberedHosts(4)
	module := &blockingModule{release: make(chan struct{})}
	tasks := []Task{{Name: "block", Module: module}}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan map[string]error, 1)
	go func() {
		done <- Run(ctx, hosts, tasks, Options{Forks: 4, Strategy: HostOrder}, func(TaskOutcome) {})
	}()

	module.waitUntilAllBlocked(t, len(hosts))
	cancel()

	var failed map[string]error
	select {
	case failed = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after context cancellation")
	}

	if len(failed) != len(hosts) {
		t.Fatalf("failed = %v, want all %d hosts recorded as failed by cancellation", failed, len(hosts))
	}
	for host, err := range failed {
		if err != context.Canceled {
			t.Fatalf("host %s failed with %v, want context.Canceled", host, err)
		}
	}
}
