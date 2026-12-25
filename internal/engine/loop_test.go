package engine

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/smahm006/gear/internal/exchange"
)

func TestLoopAggregation(t *testing.T) {
	t.Run("unequal hosts", func(t *testing.T) {
		m := &itemModuleSpy{}
		hosts := newHosts("short", "long")
		items := map[string][]string{"short": {"a", "b"}, "long": {"a", "b", "c", "d"}}
		task := Task{Name: "fan out", Module: m, Save: "out", Admit: bindItemAdmit, Items: loopItems(items, false)}
		var results []TaskOutcome
		var mu sync.Mutex

		failed := Run(t.Context(), hosts, []Task{task}, Options{Forks: 2, Strategy: TaskOrder}, collectResults(&results, &mu))

		if len(failed) != 0 {
			t.Fatalf("failed = %v, want none", failed)
		}
		// Each item publishes its own outcome, plus one aggregate per host.
		if len(results) != 8 {
			t.Fatalf("outcomes = %d, want 8 (2+4 items plus one aggregate per host)", len(results))
		}
		saved := map[string][]string{}
		for _, out := range results {
			if !out.Aggregate {
				if out.Save != "" {
					t.Errorf("host %s item Save = %q, want empty", out.Host, out.Save)
				}
				continue
			}
			if _, ok := saved[out.Host]; ok {
				t.Errorf("host %s delivered a second aggregate: %+v", out.Host, out)
			}
			list, ok := out.Result["results"].([]interface{})
			if !ok {
				t.Fatalf("host %s results = %#v, want a list", out.Host, out.Result["results"])
			}
			for _, entry := range list {
				saved[out.Host] = append(saved[out.Host], fmt.Sprint(entry.(exchange.Result)["item"]))
			}
		}
		if !maps.EqualFunc(saved, items, slices.Equal[[]string]) {
			t.Errorf("aggregated items = %v, want %v", saved, items)
		}
	})

	t.Run("all skipped", func(t *testing.T) {
		hosts := newHosts("solo")
		task := Task{
			Name:   "fan out",
			Module: &itemModuleSpy{},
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

		failed := Run(t.Context(), hosts, []Task{task}, Options{Forks: 1, Strategy: TaskOrder}, func(o TaskOutcome) { out = o })

		if len(failed) != 0 {
			t.Fatalf("failed = %v, want none - a skipped item is never a failure", failed)
		}
		if out.Result["skipped"] != true {
			t.Fatalf("result[skipped] = %v, want true - every item skipped", out.Result["skipped"])
		}
	})

	t.Run("empty", func(t *testing.T) {
		m := &itemModuleSpy{}
		hosts := newHosts("solo")
		task := Task{
			Name:   "fan out",
			Module: m,
			Admit:  bindItemAdmit,
			Items:  loopItems(map[string][]string{}, true),
		}

		var out TaskOutcome

		Run(t.Context(), hosts, []Task{task}, Options{Forks: 1, Strategy: TaskOrder}, func(o TaskOutcome) { out = o })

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
	})

	t.Run("unsaved history", func(t *testing.T) {
		const n = 10000
		task := Task{Name: "stream", Module: &countingModuleSpy{}, Items: loopItems(map[string][]string{"solo": make([]string, n)}, false)}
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
	})
}

func TestLoopFailure(t *testing.T) {
	t.Run("stops", func(t *testing.T) {
		m := &itemModuleSpy{failItems: map[string]bool{"b": true}}
		hosts := newHosts("solo")
		task := Task{
			Name:   "fan out",
			Module: m,
			Save:   "out",
			Admit:  bindItemAdmit,
			Items:  loopItems(map[string][]string{"solo": {"a", "b", "c"}}, false),
		}

		var out TaskOutcome

		failed := Run(t.Context(), hosts, []Task{task}, Options{Forks: 1, Strategy: TaskOrder}, func(o TaskOutcome) {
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
	})

	t.Run("ignored", func(t *testing.T) {
		m := &itemModuleSpy{failItems: map[string]bool{"b": true}}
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

		failed := Run(t.Context(), hosts, []Task{task}, Options{Forks: 1, Strategy: TaskOrder}, func(o TaskOutcome) {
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
	})
}

func TestLoopScheduling(t *testing.T) {
	t.Run("item retry", func(t *testing.T) {
		m := &itemModuleSpy{transient: map[string]int{"b": 2}}
		task := Task{
			Name:    "fan out",
			Module:  m,
			Retries: 2,
			Admit:   bindItemAdmit,
			Items:   loopItems(map[string][]string{"solo": {"a", "b"}}, false),
		}

		failed := Run(t.Context(), newHosts("solo"), []Task{task}, Options{Forks: 1, Strategy: TaskOrder}, func(TaskOutcome) {})

		if len(failed) != 0 {
			t.Fatalf("failed = %v, want none - the item recovers within its retry budget", failed)
		}
		if got, want := m.Calls(), []string{"solo:a", "solo:b", "solo:b", "solo:b"}; !slices.Equal(got, want) {
			t.Errorf("calls = %v, want %v - only the failing item repeats", got, want)
		}
	})

	for _, order := range []Strategy{TaskOrder, HostOrder} {
		t.Run(order.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				gate := make(chan struct{})
				m := &itemModuleSpy{}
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
				next := &countingModuleSpy{}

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

	t.Run("cancellation", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			m := &failNTimesModuleSpy{fails: math.MaxInt}
			hosts := newHosts("solo")
			task := Task{
				Name:    "fan out",
				Module:  m,
				Retries: 5,
				Delay:   time.Hour,
				Admit:   bindItemAdmit,
				Items:   loopItems(map[string][]string{"solo": {"a", "b", "c"}}, false),
			}

			ctx, cancel := context.WithCancel(t.Context())
			done := make(chan map[string]error, 1)
			go func() {
				done <- Run(ctx, hosts, []Task{task}, Options{Forks: 1, Strategy: TaskOrder}, func(TaskOutcome) {})
			}()

			synctest.Wait()
			if _, got := m.Counts(); got != 1 {
				t.Errorf("calls before cancellation = %d, want 1", got)
			}

			start := time.Now()
			cancel()
			if failed := <-done; failed["solo"] != context.Canceled {
				t.Errorf("failure = %v, want context.Canceled", failed)
			}
			if waited := time.Since(start); waited != 0 {
				t.Errorf("cancellation took %v of virtual time, want none", waited)
			}
		})
	})
}
