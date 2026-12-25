package engine

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/smahm006/gear/internal/exchange"
)

func TestBlockExecution(t *testing.T) {
	t.Run("entry condition gates the whole subtree", func(t *testing.T) {
		for _, strategy := range []Strategy{TaskOrder, HostOrder} {
			t.Run(strategy.String()+" order", func(t *testing.T) {
				child := &countingModuleSpy{}
				block := Task{
					Name:     "outer",
					Enter:    conditionEnter(map[string]bool{"yes": true}),
					Children: []Task{{Name: "c1", Module: child}},
				}
				var mu sync.Mutex
				var results []TaskOutcome

				Run(t.Context(), newHosts("yes", "no"), []Task{block}, Options{Forks: 2, Strategy: strategy}, collectResults(&results, &mu))

				if got := child.Count(); got != 1 {
					t.Errorf("child ran %d times, want 1 (only the entering host)", got)
				}
				for _, r := range results {
					if r.Host == "no" && r.Task == "c1" {
						t.Errorf("child outcome = %+v, want none for a host that never entered the block", r)
					}
				}
				out := aggregateFor(results, "no", "outer")
				if out == nil || out.Result["skipped"] != true {
					t.Errorf("no/outer = %v, want a skipped block outcome", out)
				}
			})
		}
	})

	t.Run("task order finishes each child across hosts", func(t *testing.T) {
		var mu sync.Mutex
		var order []string
		block := Task{
			Name:  "outer",
			Enter: alwaysEnter,
			Children: []Task{
				{Name: "c1", Module: &orderModuleSpy{label: "c1", mu: &mu, order: &order}},
				{Name: "c2", Module: &orderModuleSpy{label: "c2", mu: &mu, order: &order}},
			},
		}

		Run(t.Context(), newHosts("a", "b"), []Task{block}, Options{Forks: 1, Strategy: TaskOrder}, func(TaskOutcome) {})

		if want := []string{"c1", "c1", "c2", "c2"}; !slices.Equal(order, want) {
			t.Errorf("order = %v, want %v", order, want)
		}
	})

	t.Run("saves nest named child results", func(t *testing.T) {
		for _, strategy := range []Strategy{TaskOrder, HostOrder} {
			t.Run(strategy.String()+" order", func(t *testing.T) {
				inner := Task{
					Name:     "inner",
					Enter:    alwaysEnter,
					Save:     "nested",
					Children: []Task{{Name: "leaf", Module: &countingModuleSpy{}, Save: "leaf_result"}},
				}
				outer := Task{
					Name:  "outer",
					Enter: alwaysEnter,
					Save:  "configuration",
					Children: []Task{
						{Name: "unnamed", Module: &countingModuleSpy{}},
						inner,
					},
				}
				var mu sync.Mutex
				var results []TaskOutcome

				Run(t.Context(), newHosts("a"), []Task{outer}, Options{Forks: 1, Strategy: strategy}, collectResults(&results, &mu))

				out := aggregateFor(results, "a", "outer")
				if out == nil {
					t.Fatal("no aggregate outcome for outer")
				}
				saved, _ := out.Result["results"].(map[string]interface{})
				if len(saved) != 1 {
					t.Errorf("outer results = %v, want only \"nested\", the one child with a save name", saved)
				}
				nested, ok := saved["nested"].(exchange.Result)
				if !ok {
					t.Fatalf("outer.results[\"nested\"] = %#v, want a nested block Result", saved["nested"])
				}
				leaves, _ := nested["results"].(map[string]interface{})
				if _, ok := leaves["leaf_result"]; !ok {
					t.Errorf("nested.results = %v, want \"leaf_result\"", leaves)
				}
			})
		}
	})
}

func TestBlockFailure(t *testing.T) {
	t.Run("drop stops siblings and removes the host", func(t *testing.T) {
		for _, strategy := range []Strategy{TaskOrder, HostOrder} {
			t.Run(strategy.String()+" order", func(t *testing.T) {
				block := Task{
					Name:  "outer",
					Enter: alwaysEnter,
					Children: []Task{
						{Name: "c1", Module: &dispositionModuleStub{failHost: "bad", disposition: exchange.Drop}},
						{Name: "c2", Module: &countingModuleSpy{}},
					},
				}
				tasks := []Task{block, {Name: "after", Module: &countingModuleSpy{}}}
				var mu sync.Mutex
				var results []TaskOutcome

				failed := Run(t.Context(), newHosts("good", "bad"), tasks, Options{Forks: 2, Strategy: strategy}, collectResults(&results, &mu))

				if _, ok := failed["bad"]; !ok || len(failed) != 1 {
					t.Errorf("failed = %v, want only \"bad\"", failed)
				}
				ran := map[string]int{}
				for _, r := range results {
					ran[r.Host+"/"+r.Task]++
				}
				for key, want := range map[string]int{"good/c1": 1, "good/c2": 1, "good/after": 1, "bad/c2": 0, "bad/after": 0} {
					if got := ran[key]; got != want {
						t.Errorf("%s ran %d times, want %d", key, got, want)
					}
				}
				good := aggregateFor(results, "good", "outer")
				if good == nil || good.Result["changed"] != true {
					t.Errorf("good/outer = %v, want a changed block aggregate", good)
				}
				bad := aggregateFor(results, "bad", "outer")
				if bad == nil || bad.Result["failed"] != true {
					t.Errorf("bad/outer = %v, want a failed block aggregate", bad)
				}
			})
		}
	})

	t.Run("ignore resumes after the block", func(t *testing.T) {
		for _, strategy := range []Strategy{TaskOrder, HostOrder} {
			t.Run(strategy.String()+" order", func(t *testing.T) {
				block := Task{
					Name:      "outer",
					Enter:     alwaysEnter,
					OnFailure: exchange.Ignore,
					Children:  []Task{{Name: "c1", Module: &dispositionModuleStub{failHost: "bad", disposition: exchange.Drop}}},
				}
				after := &countingModuleSpy{}
				var mu sync.Mutex
				var results []TaskOutcome

				failed := Run(t.Context(), newHosts("good", "bad"), []Task{block, {Name: "after", Module: after}}, Options{Forks: 2, Strategy: strategy}, collectResults(&results, &mu))

				if len(failed) != 0 {
					t.Errorf("failed = %v, want none", failed)
				}
				if got := after.Count(); got != 2 {
					t.Errorf("after ran %d times, want 2", got)
				}
				out := aggregateFor(results, "bad", "outer")
				if out == nil || out.Result["failed"] != true {
					t.Errorf("bad/outer = %v, want the block result to still report failed", out)
				}
			})
		}
	})

	t.Run("abort drops every host", func(t *testing.T) {
		for _, strategy := range []Strategy{TaskOrder, HostOrder} {
			t.Run(strategy.String()+" order", func(t *testing.T) {
				block := Task{
					Name:      "outer",
					Enter:     alwaysEnter,
					OnFailure: exchange.Abort,
					Children:  []Task{{Name: "c1", Module: &dispositionModuleStub{failHost: "bad", disposition: exchange.Drop}}},
				}

				failed := Run(t.Context(), newHosts("good", "bad"), []Task{block}, Options{Forks: 2, Strategy: strategy}, func(TaskOutcome) {})

				if len(failed) != 2 {
					t.Errorf("failed = %v, want both hosts", failed)
				}
			})
		}
	})
}

func TestBlockLoop(t *testing.T) {
	t.Run("keys unequal item results per host", func(t *testing.T) {
		keys := map[string][]string{"a": {"x"}, "b": {"x", "y", "z"}}
		child := &countingModuleSpy{}
		block := Task{
			Name:  "outer",
			Enter: alwaysEnter,
			Items: func(_ context.Context, h *Host) ([]LoopItem, bool, error) {
				var items []LoopItem
				for _, key := range keys[h.Name] {
					items = append(items, LoopItem{Value: key, Key: key})
				}
				return items, true, nil
			},
			Save:     "configuration",
			Children: []Task{{Name: "leaf", Module: child, Save: "leaf_result"}},
		}
		after := &countingModuleSpy{}
		var mu sync.Mutex
		var results []TaskOutcome

		Run(t.Context(), newHosts("a", "b"), []Task{block, {Name: "after", Module: after}}, Options{Forks: 2, Strategy: TaskOrder}, collectResults(&results, &mu))

		if got := child.Count(); got != 4 {
			t.Errorf("leaf ran %d times, want 4", got)
		}
		if got := after.Count(); got != 2 {
			t.Errorf("after ran %d times, want 2 - the loop boundary must not strand either host", got)
		}
		for host, want := range keys {
			out := aggregateFor(results, host, "outer")
			if out == nil {
				t.Fatalf("no aggregate outcome for %s/outer", host)
			}
			saved, _ := out.Result["results"].(map[string]interface{})
			if len(saved) != len(want) {
				t.Errorf("%s: outer.results = %v, want items %v", host, saved, want)
			}
			for _, key := range want {
				item, _ := saved[key].(exchange.Result)
				leaves, _ := item["results"].(map[string]interface{})
				if _, ok := leaves["leaf_result"]; !ok {
					t.Errorf("%s: outer.results[%q] = %v, want leaf_result", host, key, saved[key])
				}
			}
		}
	})
}
