package engine

import (
	"context"
	"errors"
	"maps"
	"math"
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

func TestAdmission(t *testing.T) {
	t.Run("serialises the attempt", func(t *testing.T) {
		var lock, mu sync.Mutex
		inside, maxInside := 0, 0
		module := &concurrencyModuleSpy{
			enter: func() {
				mu.Lock()
				defer mu.Unlock()
				inside++
				maxInside = max(maxInside, inside)
			},
			leave: func() {
				mu.Lock()
				defer mu.Unlock()
				inside--
			},
			delay: 10 * time.Millisecond,
		}
		shared := func(context.Context, *Host, any) (func(), error) {
			lock.Lock()
			return lock.Unlock, nil
		}
		task := Task{Name: "t", Module: module, Admit: shared}
		sem := newCapacity(2)

		var wg sync.WaitGroup
		for _, name := range []string{"a", "b", "c", "d"} {
			wg.Go(func() {
				task.run(t.Context(), Host{Name: name}, false, sem, nil)
			})
		}
		wg.Wait()

		if maxInside != 1 {
			t.Errorf("max concurrent executions = %d, want 1 on a shared target", maxInside)
		}
	})

	t.Run("releases before the retry delay", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var lock sync.Mutex
			failing := &failNTimesModuleSpy{fails: math.MaxInt}
			slow := Task{Module: failing, Retries: 1, Delay: time.Hour, Admit: func(context.Context, *Host, any) (func(), error) {
				lock.Lock()
				return lock.Unlock, nil
			}}
			fast := Task{Module: &countingModuleSpy{}}
			sem := newCapacity(1)

			go slow.run(t.Context(), Host{Name: "slow"}, false, sem, nil)
			synctest.Wait()

			if !lock.TryLock() {
				t.Fatal("target still locked during the retry delay")
			}
			lock.Unlock()
			start := time.Now()
			out := fast.run(t.Context(), Host{Name: "fast"}, false, sem, nil)
			waited := time.Since(start)
			if out.Failed() || waited != 0 {
				t.Errorf("fast outcome = %+v after %v, want success without waiting out the delay", out, waited)
			}
		})
	})

	t.Run("releases after failed evaluation", func(t *testing.T) {
		released := 0
		task := Task{Name: "t", Module: &hostRoutedModuleStub{byHost: map[string]Module{}}, Admit: func(context.Context, *Host, any) (func(), error) {
			return func() { released++ }, nil
		}}
		sem := newCapacity(1)

		out := task.run(t.Context(), Host{Name: "h"}, false, sem, nil)

		if out.Err == nil || released != 1 {
			t.Errorf("err = %v, releases = %d, want an evaluation error and the target released", out.Err, released)
		}
		if len(sem) != 0 {
			t.Errorf("forks held = %d, want none", len(sem))
		}
	})

	t.Run("error stops without retry", func(t *testing.T) {
		boom := errors.New("admit boom")
		module := &countingModuleSpy{}
		task := Task{Name: "t", Module: module, Retries: 3, Admit: func(context.Context, *Host, any) (func(), error) {
			return nil, boom
		}}

		out := task.run(t.Context(), Host{Name: "h"}, false, newCapacity(1), nil)

		if !errors.Is(out.Err, boom) {
			t.Errorf("out.Err = %v, want %v", out.Err, boom)
		}
		if got := module.Count(); got != 0 {
			t.Errorf("module queries = %d, want 0 after failed admission", got)
		}
	})

	t.Run("waiting holds no fork", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			gate := make(chan struct{})
			entered := make(chan struct{}, 2)
			task := Task{Module: &countingModuleSpy{}, Admit: func(_ context.Context, h *Host, _ any) (func(), error) {
				if h.Name != "free" {
					entered <- struct{}{}
					<-gate
					return func() {}, nil
				}
				// Arrive last, after both waiting hosts are inside admission.
				<-entered
				<-entered
				return func() {}, nil
			}}
			done := make(chan string, 3)

			go Run(t.Context(), newHosts("waiting1", "waiting2", "free"), []Task{task}, Options{Forks: 2}, func(out TaskOutcome) { done <- out.Host })
			synctest.Wait()

			if len(done) != 1 {
				t.Errorf("completed hosts = %d, want unrelated host to finish", len(done))
			}
			close(gate)
		})
	})

	t.Run("abort cancels waiting hosts", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			delivery := make(chan struct{})
			waiting := make(chan struct{})
			cancelled := make(chan struct{})
			module := &dispositionModuleStub{failHost: "bad", disposition: exchange.Abort}
			task := Task{Module: module, Admit: func(ctx context.Context, h *Host, _ any) (func(), error) {
				if h.Name == "waiting" {
					close(waiting)
					<-ctx.Done()
					close(cancelled)
					return nil, ctx.Err()
				}
				<-waiting
				return func() {}, nil
			}}

			// Holding delivery open means a cancel issued afterwards comes too late.
			go Run(t.Context(), newHosts("waiting", "bad"), []Task{task}, Options{Forks: 2}, func(out TaskOutcome) {
				if out.Host == "bad" {
					<-delivery
				}
			})
			synctest.Wait()

			select {
			case <-cancelled:
			default:
				t.Error("admission still waiting while abort result is being delivered")
			}
			close(delivery)
		})
	})
}

func TestTaskOrder(t *testing.T) {
	t.Run("single fork starts hosts in order despite retries", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			var order string
			task := Task{
				Module:  &failNTimesModuleSpy{fails: math.MaxInt},
				Retries: 1,
				Delay:   time.Hour,
				// Prepare runs while holding the only fork, which serializes order.
				Prepare: func(_ context.Context, h *Host) (bool, error) {
					order += h.Name
					return true, nil
				},
			}

			Run(t.Context(), newHosts("a", "b", "c"), []Task{task}, Options{Forks: 1}, func(TaskOutcome) {})

			// Retries wake together, so only the first attempts have a fixed order.
			if len(order) != 6 || order[:3] != "abc" {
				t.Errorf("attempt order = %q, want abc followed by three retries", order)
			}
		})
	})
}
