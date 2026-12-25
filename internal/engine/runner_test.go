package engine

import (
	"context"
	"errors"
	"maps"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/smahm006/gear/internal/exchange"
)

func TestRunFailurePolicy(t *testing.T) {
	t.Run("drop", func(t *testing.T) {
		for _, order := range []Strategy{TaskOrder, HostOrder} {
			t.Run(order.String(), func(t *testing.T) {
				first := &perHostModuleSpy{verdict: exchange.NeedsCreation, failHost: "bad", failErr: errors.New("boom"), succeeded: exchange.Created}
				second, third := &countingModuleSpy{}, &countingModuleSpy{}
				tasks := []Task{{Name: "first", Module: first}, {Name: "second", Module: second}, {Name: "third", Module: third}}

				failed := Run(t.Context(), newHosts("good", "bad"), tasks, Options{Forks: 2, Strategy: order}, func(TaskOutcome) {})

				if _, ok := failed["bad"]; !ok || len(failed) != 1 {
					t.Errorf("failed = %v, want only bad", failed)
				}
				if got, want := [2]int{second.Count(), third.Count()}, [2]int{1, 1}; got != want {
					t.Errorf("later task runs = %v, want %v - only the surviving host continues", got, want)
				}
			})
		}
	})

	t.Run("ignore", func(t *testing.T) {
		for _, order := range []Strategy{TaskOrder, HostOrder} {
			t.Run(order.String(), func(t *testing.T) {
				first := &dispositionModuleStub{failHost: "bad", disposition: exchange.Ignore}
				tasks := []Task{{Name: "first", Module: first}, {Name: "second", Module: &countingModuleSpy{}}}
				var mu sync.Mutex
				var results []TaskOutcome

				failed := Run(t.Context(), newHosts("good", "bad"), tasks, Options{Forks: 2, Strategy: order}, collectResults(&results, &mu))

				if len(failed) != 0 {
					t.Fatalf("failed = %v, want none - an ignored failure must not drop its host", failed)
				}
				seen := map[string]int{}
				for _, out := range results {
					key := out.Host + "/" + out.Task
					seen[key]++
					if key != "bad/first" {
						continue
					}
					if out.Response.Type != exchange.Failed {
						t.Errorf("bad/first response type = %v, want Failed - ignore keeps the failure visible", out.Response.Type)
					}
					if got, ok := out.Result["attempts"]; ok {
						t.Errorf("bad/first result[attempts] = %v, want absent without retries", got)
					}
				}
				want := map[string]int{"good/first": 1, "good/second": 1, "bad/first": 1, "bad/second": 1}
				if !maps.Equal(seen, want) {
					t.Errorf("outcomes = %v, want %v", seen, want)
				}
			})
		}
	})

	// Host order lets peers advance before cancellation reaches them. Virtual
	// time holds the surviving host until the abort has happened.
	t.Run("abort", func(t *testing.T) {
		t.Run(HostOrder.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				first := &dispositionModuleStub{failHost: "bad", disposition: exchange.Abort, survivorDelay: time.Second}
				second := &countingModuleSpy{}
				tasks := []Task{{Name: "first", Module: first}, {Name: "second", Module: second}}

				failed := Run(t.Context(), newHosts("good", "bad"), tasks, Options{Forks: 2, Strategy: HostOrder}, func(TaskOutcome) {})

				if len(failed) != 2 {
					t.Errorf("failed = %v, want both hosts dropped by the abort", failed)
				}
				if got := second.Count(); got != 0 {
					t.Errorf("second task ran %d times, want 0 - abort must prevent every later task on every host", got)
				}
			})
		})
	})
}

func TestRunCancellation(t *testing.T) {
	t.Run("stops every host", func(t *testing.T) {
		hosts := numberedHosts(4)
		module := &blockingModuleStub{release: make(chan struct{})}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan map[string]error, 1)
		go func() {
			done <- Run(ctx, hosts, []Task{{Name: "block", Module: module}}, Options{Forks: 4, Strategy: HostOrder}, func(TaskOutcome) {})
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
				t.Errorf("host %s failed with %v, want context.Canceled", host, err)
			}
		}
	})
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
			tasks := []Task{{Name: "only", Module: &concurrencyModuleSpy{enter: enter, leave: leave, delay: 15 * time.Millisecond}}}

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

// Task order has an explicit round barrier between tasks, so the next
// round can never start until the aborting host's cancellation has
// already happened - this assertion is exact, not timing-dependent.
func TestRun_AbortDropsEveryHostAndStopsFurtherTasks_TaskOrder(t *testing.T) {
	hosts := newHosts("good", "bad")
	first := &dispositionModuleStub{failHost: "bad", disposition: exchange.Abort}
	second := &countingModuleSpy{}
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
