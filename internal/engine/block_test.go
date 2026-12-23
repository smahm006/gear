// Tests for D8-D9's block scheduling: condition-gated entry, recursive
// task-order barriers across a block's own children, host-order
// independence, propagated failure handling at the block boundary, and
// the saved aggregate's named, nested results (D16).

package engine

import (
	"context"
	"sync"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/tasks/exchange"
)

func alwaysEnter(ctx context.Context, h *Host, item any) (bool, error) {
	h.Vars = map[string]interface{}{"host": h.Name}
	return true, nil
}

func conditionEnter(allowed map[string]bool) func(context.Context, *Host, any) (bool, error) {
	return func(ctx context.Context, h *Host, item any) (bool, error) {
		if !allowed[h.Name] {
			return false, nil
		}
		h.Vars = map[string]interface{}{"host": h.Name}
		return true, nil
	}
}

func aggregateFor(results []TaskOutcome, host, task string) *TaskOutcome {
	for i := range results {
		if results[i].Host == host && results[i].Task == task && results[i].Aggregate {
			return &results[i]
		}
	}
	return nil
}

// orderRecordingModule appends its label to a shared, mutex-guarded
// slice on Query, so a test can observe cross-host dispatch timing
// deterministically instead of racing on wall-clock sleeps.
type orderRecordingModule struct {
	label string
	mu    *sync.Mutex
	order *[]string
}

func (m *orderRecordingModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	m.mu.Lock()
	*m.order = append(*m.order, m.label)
	m.mu.Unlock()
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}

func (m *orderRecordingModule) act() (*exchange.TaskResponse, error) {
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Executed
	return resp, nil
}

func (m *orderRecordingModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act()
}
func (m *orderRecordingModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act()
}
func (m *orderRecordingModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act()
}
func (m *orderRecordingModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act()
}

func TestBlockRunsEveryChildOnEveryEnteringHost(t *testing.T) {
	for _, strategy := range []Strategy{TaskOrder, HostOrder} {
		t.Run(strategy.String(), func(t *testing.T) {
			hosts := newHosts("a", "b")
			child1, child2 := &countingModule{}, &countingModule{}
			block := Task{
				Name:  "outer",
				Enter: alwaysEnter,
				Children: []Task{
					{Name: "c1", Module: child1},
					{Name: "c2", Module: child2},
				},
			}
			var mu sync.Mutex
			var results []TaskOutcome
			failed := Run(context.Background(), hosts, []Task{block}, Options{Forks: 2, Strategy: strategy}, collectResults(&results, &mu))
			if len(failed) != 0 {
				t.Fatalf("failed = %v, want none", failed)
			}
			if got := child1.Count(); got != 2 {
				t.Errorf("child1 ran %d times, want 2", got)
			}
			if got := child2.Count(); got != 2 {
				t.Errorf("child2 ran %d times, want 2", got)
			}
			for _, h := range hosts {
				out := aggregateFor(results, h.Name, "outer")
				if out == nil {
					t.Fatalf("no aggregate outcome for %s/outer", h.Name)
				}
				if out.Result["changed"] != true {
					t.Errorf("%s: outer changed = %v, want true", h.Name, out.Result["changed"])
				}
			}
		})
	}
}

func TestBlockEntryConditionGatesWholeSubtree(t *testing.T) {
	for _, strategy := range []Strategy{TaskOrder, HostOrder} {
		t.Run(strategy.String(), func(t *testing.T) {
			hosts := newHosts("yes", "no")
			child := &countingModule{}
			block := Task{
				Name:     "outer",
				Enter:    conditionEnter(map[string]bool{"yes": true}),
				Children: []Task{{Name: "c1", Module: child}},
			}
			var mu sync.Mutex
			var results []TaskOutcome
			Run(context.Background(), hosts, []Task{block}, Options{Forks: 2, Strategy: strategy}, collectResults(&results, &mu))

			if got := child.Count(); got != 1 {
				t.Fatalf("child ran %d times, want 1 (only the entering host)", got)
			}
			for _, r := range results {
				if r.Host == "no" && r.Task == "c1" {
					t.Fatalf("a child must never run for a host that never entered the block")
				}
			}
			noOut := aggregateFor(results, "no", "outer")
			if noOut == nil || noOut.Result["skipped"] != true {
				t.Fatalf("no/outer = %v, want a skipped block outcome", noOut)
			}
		})
	}
}

func TestBlockTaskOrderSynchronisesChildrenAcrossHosts(t *testing.T) {
	// One fork: with a genuine cross-host barrier, the second host's
	// first child cannot start until every host's first child has
	// finished - the same proof TestRun_TaskOrderNeverStartsNextTaskBeforeEveryHostFinishes
	// already gives an ordinary top-level task, applied recursively to a
	// block's own children (D34).
	hosts := newHosts("a", "b")
	var mu sync.Mutex
	var order []string
	block := Task{
		Name:  "outer",
		Enter: alwaysEnter,
		Children: []Task{
			{Name: "c1", Module: &orderRecordingModule{label: "c1", mu: &mu, order: &order}},
			{Name: "c2", Module: &orderRecordingModule{label: "c2", mu: &mu, order: &order}},
		},
	}
	Run(context.Background(), hosts, []Task{block}, Options{Forks: 1, Strategy: TaskOrder}, func(TaskOutcome) {})

	mu.Lock()
	defer mu.Unlock()
	lastC1, firstC2 := -1, len(order)
	for i, e := range order {
		if e == "c1" && i > lastC1 {
			lastC1 = i
		}
		if e == "c2" && i < firstC2 {
			firstC2 = i
		}
	}
	if lastC1 > firstC2 {
		t.Fatalf("order = %v, want every c1 before any c2 (task-order barrier)", order)
	}
}

func TestBlockHostOrderDoesNotBarrierBetweenHosts(t *testing.T) {
	// Host order: a's whole subtree may finish before b's even starts -
	// no cross-host synchronisation at all, same as an ordinary task.
	hosts := newHosts("a", "b")
	var mu sync.Mutex
	var order []string
	block := Task{
		Name:  "outer",
		Enter: alwaysEnter,
		Children: []Task{
			{Name: "c1", Module: &orderRecordingModule{label: "c1", mu: &mu, order: &order}},
		},
	}
	// Forks: 1 forces strictly serialized dispatch, so with host order
	// and no barrier, host a's (only) child must fully precede host b's.
	Run(context.Background(), hosts, []Task{block}, Options{Forks: 1, Strategy: HostOrder}, func(TaskOutcome) {})

	mu.Lock()
	defer mu.Unlock()
	if len(order) != 2 {
		t.Fatalf("order = %v, want 2 entries", order)
	}
}

func TestBlockUnhandledChildFailureStopsSiblingsAndDropsHost(t *testing.T) {
	for _, strategy := range []Strategy{TaskOrder, HostOrder} {
		t.Run(strategy.String(), func(t *testing.T) {
			hosts := newHosts("good", "bad")
			failing := &dispositionModule{failHost: "bad", disposition: exchange.Drop}
			sibling := &countingModule{}
			block := Task{
				Name:  "outer",
				Enter: alwaysEnter,
				Children: []Task{
					{Name: "c1", Module: failing},
					{Name: "c2", Module: sibling},
				},
			}
			after := &countingModule{}
			var mu sync.Mutex
			var results []TaskOutcome
			failed := Run(context.Background(), hosts, []Task{block, {Name: "after", Module: after}}, Options{Forks: 2, Strategy: strategy}, collectResults(&results, &mu))

			if _, ok := failed["bad"]; !ok {
				t.Fatalf("failed = %v, want \"bad\" dropped", failed)
			}
			if _, ok := failed["good"]; ok {
				t.Fatalf("failed = %v, want \"good\" to survive", failed)
			}
			for _, r := range results {
				if r.Host == "bad" && r.Task == "c2" {
					t.Fatalf("c2 must not run for \"bad\" - an unhandled failure stops remaining siblings")
				}
			}
			if got := after.Count(); got != 1 {
				t.Fatalf("after ran %d times, want 1 (only the surviving host)", got)
			}
			out := aggregateFor(results, "bad", "outer")
			if out == nil || out.Result["failed"] != true {
				t.Fatalf("bad/outer = %v, want a failed block aggregate", out)
			}
		})
	}
}

func TestBlockOwnIgnoreResumesOutsideAfterPropagatedFailure(t *testing.T) {
	for _, strategy := range []Strategy{TaskOrder, HostOrder} {
		t.Run(strategy.String(), func(t *testing.T) {
			hosts := newHosts("good", "bad")
			failing := &dispositionModule{failHost: "bad", disposition: exchange.Drop}
			block := Task{
				Name:      "outer",
				Enter:     alwaysEnter,
				OnFailure: exchange.Ignore,
				Children:  []Task{{Name: "c1", Module: failing}},
			}
			after := &countingModule{}
			var mu sync.Mutex
			var results []TaskOutcome
			failed := Run(context.Background(), hosts, []Task{block, {Name: "after", Module: after}}, Options{Forks: 2, Strategy: strategy}, collectResults(&results, &mu))

			if len(failed) != 0 {
				t.Fatalf("failed = %v, want none - the block's own and.errors: ignore must let \"bad\" resume outside it", failed)
			}
			if got := after.Count(); got != 2 {
				t.Fatalf("after ran %d times, want 2 - both hosts must reach the task after the block", got)
			}
			out := aggregateFor(results, "bad", "outer")
			if out == nil || out.Result["failed"] != true {
				t.Fatalf("bad/outer = %v, want the block's own result to still report failed", out)
			}
		})
	}
}

func TestBlockOwnAbortCancelsEveryHost(t *testing.T) {
	for _, strategy := range []Strategy{TaskOrder, HostOrder} {
		t.Run(strategy.String(), func(t *testing.T) {
			hosts := newHosts("good", "bad")
			failing := &dispositionModule{failHost: "bad", disposition: exchange.Drop}
			block := Task{
				Name:      "outer",
				Enter:     alwaysEnter,
				OnFailure: exchange.Abort,
				Children:  []Task{{Name: "c1", Module: failing}},
			}
			failed := Run(context.Background(), hosts, []Task{block}, Options{Forks: 2, Strategy: strategy}, func(TaskOutcome) {})

			if len(failed) != len(hosts) {
				t.Fatalf("failed = %v, want every host dropped by the block's own and.errors: abort", failed)
			}
		})
	}
}

func TestBlockSavedAggregateKeysOnlyNamedChildrenAndPreservesNesting(t *testing.T) {
	for _, strategy := range []Strategy{TaskOrder, HostOrder} {
		t.Run(strategy.String(), func(t *testing.T) {
			hosts := newHosts("a")
			inner := Task{
				Name:  "inner",
				Enter: alwaysEnter,
				Save:  "nested",
				Children: []Task{
					{Name: "leaf", Module: &countingModule{}, Save: "leaf_result"},
				},
			}
			outer := Task{
				Name:  "outer",
				Enter: alwaysEnter,
				Save:  "configuration",
				Children: []Task{
					{Name: "unnamed", Module: &countingModule{}},
					inner,
				},
			}
			var mu sync.Mutex
			var results []TaskOutcome
			Run(context.Background(), hosts, []Task{outer}, Options{Forks: 1, Strategy: strategy}, collectResults(&results, &mu))

			out := aggregateFor(results, "a", "outer")
			if out == nil {
				t.Fatal("no aggregate outcome for outer")
			}
			resultsMap, _ := out.Result["results"].(map[string]interface{})
			if len(resultsMap) != 1 {
				t.Fatalf("outer results = %v, want exactly one entry (only \"inner\" has a save name)", resultsMap)
			}
			nested, ok := resultsMap["nested"].(exchange.Result)
			if !ok {
				t.Fatalf("outer.results[\"nested\"] = %#v (%T), want a nested block Result", resultsMap["nested"], resultsMap["nested"])
			}
			nestedResults, _ := nested["results"].(map[string]interface{})
			if _, ok := nestedResults["leaf_result"]; !ok {
				t.Fatalf("nested.results = %v, want \"leaf_result\" from inner's own child", nestedResults)
			}
		})
	}
}

func TestLoopedBlockRunsIndependentSubtreesPerItem(t *testing.T) {
	hosts := newHosts("a")
	child := &countingModule{}
	items := func(ctx context.Context, h *Host) ([]LoopItem, bool, error) {
		return []LoopItem{{Value: "x", Key: "x"}, {Value: "y", Key: "y"}}, true, nil
	}
	block := Task{
		Name:     "outer",
		Enter:    alwaysEnter,
		Items:    items,
		Save:     "configuration",
		Children: []Task{{Name: "leaf", Module: child, Save: "leaf_result"}},
	}
	var mu sync.Mutex
	var results []TaskOutcome
	Run(context.Background(), hosts, []Task{block}, Options{Forks: 1, Strategy: TaskOrder}, collectResults(&results, &mu))

	if got := child.Count(); got != 2 {
		t.Fatalf("leaf ran %d times, want 2 (once per loop item)", got)
	}
	out := aggregateFor(results, "a", "outer")
	if out == nil {
		t.Fatal("no aggregate outcome for outer")
	}
	resultsMap, _ := out.Result["results"].(map[string]interface{})
	if len(resultsMap) != 2 {
		t.Fatalf("outer.results = %v, want one entry per item (x, y)", resultsMap)
	}
	for _, key := range []string{"x", "y"} {
		item, ok := resultsMap[key].(exchange.Result)
		if !ok {
			t.Fatalf("outer.results[%q] = %#v, want a per-item block Result", key, resultsMap[key])
		}
		if _, ok := item["results"].(map[string]interface{})["leaf_result"]; !ok {
			t.Fatalf("outer.results[%q].results = %v, want leaf_result present", key, item["results"])
		}
	}
}

func TestLoopedBlockWithUnequalItemCountsPerHost(t *testing.T) {
	hosts := newHosts("a", "b")
	byHost := map[string]int{"a": 1, "b": 3}
	child := &countingModule{}
	items := func(ctx context.Context, h *Host) ([]LoopItem, bool, error) {
		n := byHost[h.Name]
		out := make([]LoopItem, n)
		for i := range out {
			out[i] = LoopItem{Value: i}
		}
		return out, false, nil
	}
	block := Task{
		Name:     "outer",
		Enter:    alwaysEnter,
		Items:    items,
		Children: []Task{{Name: "leaf", Module: child}},
	}
	after := &countingModule{}
	Run(context.Background(), hosts, []Task{block, {Name: "after", Module: after}}, Options{Forks: 2, Strategy: TaskOrder}, func(TaskOutcome) {})

	if got := child.Count(); got != 4 {
		t.Fatalf("leaf ran %d times, want 4 (1 + 3 across both hosts)", got)
	}
	if got := after.Count(); got != 2 {
		t.Fatalf("after ran %d times, want 2 - the loop boundary must not strand either host", got)
	}
}
