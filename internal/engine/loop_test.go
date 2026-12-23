// Tests for D15/D34's loop scheduling: with.items resolved once per host
// at task entry, a whole loop sharing one scheduling unit regardless of
// how many items it resolves to, per-item retry and condition handling,
// and one rolled-up aggregate outcome per host.

package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/tasks/exchange"
)

// itemRecordingModule logs every item it was called with, per host, and
// reports Failed for any item listed in failItems.
type itemRecordingModule struct {
	mu        sync.Mutex
	calls     []string
	failItems map[string]bool
}

func (m *itemRecordingModule) record(vars map[string]interface{}) {
	m.mu.Lock()
	defer m.mu.Unlock()
	host, _ := vars["host"].(string)
	item := fmt.Sprintf("%v", vars["item"])
	m.calls = append(m.calls, host+":"+item)
}

func (m *itemRecordingModule) Calls() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.calls)
}

func (m *itemRecordingModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}

func (m *itemRecordingModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	m.record(vars)
	resp := exchange.NewTaskResponse()
	item := fmt.Sprintf("%v", vars["item"])
	if m.failItems[item] {
		resp.Type = exchange.Failed
		resp.Message = "boom: " + item
		return resp, nil
	}
	resp.Type = exchange.Executed
	return resp, nil
}

func (m *itemRecordingModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Execute(ctx, conn, req, vars)
}
func (m *itemRecordingModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Execute(ctx, conn, req, vars)
}
func (m *itemRecordingModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.Execute(ctx, conn, req, vars)
}

// loopItems builds an engine.Task.Items resolver from a fixed, per-host
// item map - the production resolver instead reads with.items against a
// host's own variables, but the scheduling contract under test here does
// not depend on how items were sourced.
func loopItems(byHost map[string][]string, keyed bool) func(context.Context, *Host) ([]LoopItem, bool, error) {
	return func(_ context.Context, h *Host) ([]LoopItem, bool, error) {
		values := byHost[h.Name]
		items := make([]LoopItem, len(values))
		for i, v := range values {
			items[i] = LoopItem{Value: v, Key: v}
		}
		return items, keyed, nil
	}
}

// bindItemAdmit is a minimal Admit that binds vars["item"] the way
// package tasks does for a real loop attempt, without any target or
// delegation machinery to get in the way of the scheduling assertions.
func bindItemAdmit(ctx context.Context, h *Host, item any) (func(), error) {
	h.Vars = map[string]interface{}{"host": h.Name, "item": item}
	return func() {}, nil
}

func TestLoopResolvesDifferentItemCountsPerHost(t *testing.T) {
	m := &itemRecordingModule{}
	hosts := newHosts("short", "long")
	task := Task{
		Name:   "fan out",
		Module: m,
		Save:   "out",
		Admit:  bindItemAdmit,
		Items: loopItems(map[string][]string{
			"short": {"a", "b"},
			"long":  {"a", "b", "c", "d"},
		}, false),
	}

	var results []TaskOutcome
	var mu sync.Mutex
	failed := Run(context.Background(), hosts, []Task{task}, Options{Forks: 2, Strategy: TaskOrder}, collectResults(&results, &mu))

	if len(failed) != 0 {
		t.Fatalf("failed = %v, want none", failed)
	}
	// Each item publishes its own outcome, plus one rolled-up aggregate
	// per host: 2 items + 4 items + 2 aggregates = 8.
	if len(results) != 8 {
		t.Fatalf("onResult fired %d times, want 8 (2+4 items plus one aggregate per host)", len(results))
	}
	aggregates := 0
	for _, out := range results {
		if out.Aggregate {
			aggregates++
		}
	}
	if aggregates != 2 {
		t.Fatalf("aggregate outcomes = %d, want exactly 2 - one per host", aggregates)
	}
	calls := m.Calls()
	wantShort, wantLong := 2, 4
	gotShort, gotLong := 0, 0
	for _, c := range calls {
		switch {
		case strings.HasPrefix(c, "short:"):
			gotShort++
		case strings.HasPrefix(c, "long:"):
			gotLong++
		}
	}
	if gotShort != wantShort || gotLong != wantLong {
		t.Fatalf("calls = %v, want %d short and %d long executions - loops resolve independently per host", calls, wantShort, wantLong)
	}
}

func TestLoopIsOneSchedulingUnitNotOnePerItem(t *testing.T) {
	// With the old pre-expansion design, a loop became N separate
	// schedulers, so onResult's host-drop decision ran N times. One
	// engine.Task, however many items it resolves to, must still produce
	// exactly one host-drop decision: one aggregate outcome.
	m := &itemRecordingModule{}
	hosts := newHosts("solo")
	task := Task{
		Name:   "fan out",
		Module: m,
		Save:   "out",
		Admit:  bindItemAdmit,
		Items:  loopItems(map[string][]string{"solo": {"a", "b", "c", "d", "e"}}, false),
	}

	var results []TaskOutcome
	var mu sync.Mutex
	Run(context.Background(), hosts, []Task{task}, Options{Forks: 1, Strategy: TaskOrder}, collectResults(&results, &mu))

	var aggregate *TaskOutcome
	for i := range results {
		if results[i].Aggregate {
			if aggregate != nil {
				t.Fatalf("more than one aggregate outcome delivered: %+v and %+v", *aggregate, results[i])
			}
			aggregate = &results[i]
		}
	}
	if aggregate == nil {
		t.Fatal("no aggregate outcome delivered")
	}
	list, ok := aggregate.Result["results"].([]interface{})
	if !ok || len(list) != 5 {
		t.Fatalf("results[results] = %#v, want 5 entries, one per item", aggregate.Result["results"])
	}
}

func TestLoopUnhandledFailureStopsRemainingItemsRetainingCompleted(t *testing.T) {
	m := &itemRecordingModule{failItems: map[string]bool{"b": true}}
	hosts := newHosts("solo")
	task := Task{
		Name:   "fan out",
		Module: m,
		Save:   "out",
		Admit:  bindItemAdmit,
		Items:  loopItems(map[string][]string{"solo": {"a", "b", "c"}}, false),
	}

	var out TaskOutcome
	failed := Run(context.Background(), hosts, []Task{task}, Options{Forks: 1, Strategy: TaskOrder}, func(o TaskOutcome) {
		if o.Aggregate {
			out = o
		}
	})

	if _, ok := failed["solo"]; !ok {
		t.Fatalf("failed = %v, want solo dropped - the default fail policy applies to the aggregate", failed)
	}
	if calls := m.Calls(); len(calls) != 2 {
		t.Fatalf("calls = %v, want exactly 2 - item c must never run after b's unhandled failure", calls)
	}
	list := out.Result["results"].([]interface{})
	if len(list) != 2 {
		t.Fatalf("results = %#v, want 2 retained entries (a and the failing b)", list)
	}
	if out.Result["failed"] != true {
		t.Fatalf("result[failed] = %v, want true", out.Result["failed"])
	}
}

func TestLoopIgnoredFailureContinuesToNextItem(t *testing.T) {
	m := &itemRecordingModule{failItems: map[string]bool{"b": true}}
	hosts := newHosts("solo")
	task := Task{
		Name:      "fan out",
		Module:    m,
		Save:      "out",
		Admit:     bindItemAdmit,
		OnFailure: exchange.Ignore,
		Items:     loopItems(map[string][]string{"solo": {"a", "b", "c"}}, false),
	}

	var out TaskOutcome
	failed := Run(context.Background(), hosts, []Task{task}, Options{Forks: 1, Strategy: TaskOrder}, func(o TaskOutcome) {
		if o.Aggregate {
			out = o
		}
	})

	if len(failed) != 0 {
		t.Fatalf("failed = %v, want none - and.errors: ignore keeps the host in the play", failed)
	}
	if calls := m.Calls(); len(calls) != 3 {
		t.Fatalf("calls = %v, want all 3 items to run despite b's ignored failure", calls)
	}
	if out.Result["failed"] != true {
		t.Fatalf("result[failed] = %v, want true - an ignored failure still reports failed", out.Result["failed"])
	}
	if !out.Aggregate {
		t.Fatalf("Aggregate = %v, want true", out.Aggregate)
	}
}

func TestLoopAllSkippedAggregatesSkipped(t *testing.T) {
	hosts := newHosts("solo")
	task := Task{
		Name:   "fan out",
		Module: &itemRecordingModule{},
		Admit: func(ctx context.Context, h *Host, item any) (func(), error) {
			h.Vars = nil // never ready, so every item is skipped by condition
			return func() {}, nil
		},
		Prepare: func(ctx context.Context, h *Host) (bool, error) {
			return h.Vars != nil, nil
		},
		Items: loopItems(map[string][]string{"solo": {"a", "b"}}, false),
	}

	var out TaskOutcome
	failed := Run(context.Background(), hosts, []Task{task}, Options{Forks: 1, Strategy: TaskOrder}, func(o TaskOutcome) { out = o })

	if len(failed) != 0 {
		t.Fatalf("failed = %v, want none - a skipped item is never a failure", failed)
	}
	if out.Result["skipped"] != true {
		t.Fatalf("result[skipped] = %v, want true - every item skipped", out.Result["skipped"])
	}
}

func TestLoopEmptyItemsSkipsWithoutAnyAttempt(t *testing.T) {
	m := &itemRecordingModule{}
	hosts := newHosts("solo")
	task := Task{
		Name:   "fan out",
		Module: m,
		Admit:  bindItemAdmit,
		Items:  loopItems(map[string][]string{}, true),
	}

	var out TaskOutcome
	Run(context.Background(), hosts, []Task{task}, Options{Forks: 1, Strategy: TaskOrder}, func(o TaskOutcome) { out = o })

	if len(m.Calls()) != 0 {
		t.Fatalf("module was called %d times, want 0 - an explicit empty collection never queries", len(m.Calls()))
	}
	if out.Response.SkipReason != exchange.SkipEmptyItems {
		t.Fatalf("SkipReason = %q, want %q", out.Response.SkipReason, exchange.SkipEmptyItems)
	}
	m2, ok := out.Result["results"].(map[string]interface{})
	if !ok || len(m2) != 0 {
		t.Fatalf("results = %#v, want a non-nil empty mapping - this loop was keyed", out.Result["results"])
	}
}

func TestLoopPerItemRetrySucceedsAfterTransientFailures(t *testing.T) {
	m := &failNTimesModule{fails: 2}
	hosts := newHosts("solo")
	task := Task{
		Name:    "fan out",
		Module:  m,
		Retries: 2,
		Admit:   bindItemAdmit,
		Items:   loopItems(map[string][]string{"solo": {"only"}}, false),
	}

	failed := Run(context.Background(), hosts, []Task{task}, Options{Forks: 1, Strategy: TaskOrder}, func(TaskOutcome) {})
	if len(failed) != 0 {
		t.Fatalf("failed = %v, want none - the item recovers within its retry budget", failed)
	}
	if _, dispatches := m.Counts(); dispatches != 3 {
		t.Fatalf("dispatches = %d, want 3 (1 original + 2 retries), all scoped to the one item", dispatches)
	}
}

func TestLoopIndependentHostProgress(t *testing.T) {
	for _, order := range []Strategy{TaskOrder, HostOrder} {
		t.Run(order.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gate := make(chan struct{})
				m := &itemRecordingModule{}
				task := Task{
					Name: "fan out", Module: m,
					Admit: func(ctx context.Context, h *Host, item any) (func(), error) {
						if h.Name == "blocked" {
							<-gate
						}
						return bindItemAdmit(ctx, h, item)
					},
					Items: loopItems(map[string][]string{"blocked": {"a", "b"}, "free": {"x", "y", "z"}}, false),
				}
				next := &countingModule{}
				go Run(t.Context(), newHosts("blocked", "free"), []Task{task, {Name: "after", Module: next}}, Options{Forks: 2, Strategy: order}, func(TaskOutcome) {})
				synctest.Wait()
				if got := m.Calls(); !slices.Equal(got, []string{"free:x", "free:y", "free:z"}) {
					t.Errorf("calls before release = %v, want free host's whole loop", got)
				}
				want := 0
				if order == HostOrder {
					want = 1
				}
				if got := next.Count(); got != want {
					t.Errorf("next task before release = %d, want %d", got, want)
				}
				close(gate)
				synctest.Wait()
				if got := next.Count(); got != 2 {
					t.Errorf("next task after release = %d, want 2", got)
				}
			})
		})
	}
}

// hostRoutedModule dispatches to a different Module per host, so two
// hosts in one Task can be told apart without a data race on one fake's
// own call log.
type hostRoutedModule struct {
	byHost map[string]Module
}

func (m *hostRoutedModule) pick(vars map[string]interface{}) Module {
	host, _ := vars["host"].(string)
	return m.byHost[host]
}
func (m *hostRoutedModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return m.pick(vars).Query(ctx, conn, vars)
}
func (m *hostRoutedModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.pick(vars).Create(ctx, conn, req, vars)
}
func (m *hostRoutedModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.pick(vars).Modify(ctx, conn, req, vars)
}
func (m *hostRoutedModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.pick(vars).Remove(ctx, conn, req, vars)
}
func (m *hostRoutedModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.pick(vars).Execute(ctx, conn, req, vars)
}

// TestLoopCancellationStopsPromptlyMidItem proves a loop sleeping out a
// per-item retry delay is released by context cancellation rather than
// waiting out the remaining items or the full delay.
func TestLoopCancellationStopsPromptlyMidItem(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m := &alwaysFailsModule{}
		hosts := newHosts("solo")
		task := Task{
			Name:    "fan out",
			Module:  m,
			Retries: 5,
			Delay:   time.Hour,
			Admit:   bindItemAdmit,
			Items:   loopItems(map[string][]string{"solo": {"a", "b", "c"}}, false),
		}

		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan map[string]error, 1)
		go func() {
			done <- Run(ctx, hosts, []Task{task}, Options{Forks: 1, Strategy: TaskOrder}, func(TaskOutcome) {})
		}()

		synctest.Wait()
		if got := m.Calls(); got != 1 {
			t.Errorf("calls before cancellation = %d, want 1", got)
		}
		cancel()
		if failed := <-done; failed["solo"] != context.Canceled {
			t.Errorf("failure = %v, want context.Canceled", failed)
		}
	})
}

func TestLoopUnsavedStreamsItemsWithoutHistory(t *testing.T) {
	const n = 10000
	task := Task{Name: "stream", Module: &countingModule{}, Items: loopItems(map[string][]string{"solo": make([]string, n)}, false)}
	var items, aggregates int
	failed := Run(t.Context(), newHosts("solo"), []Task{task}, Options{Forks: 1}, func(out TaskOutcome) {
		if !out.Aggregate {
			items++
			return
		}
		aggregates++
		if _, ok := out.Result["results"]; ok {
			t.Error("unsaved loop retained item history")
		}
	})
	if len(failed) != 0 || items != n || aggregates != 1 {
		t.Errorf("Run() failures=%v, items=%d, aggregates=%d, want no failures, %d items and one aggregate", failed, items, aggregates, n)
	}
}
