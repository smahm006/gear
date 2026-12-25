//go:build integration

package integration_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/events"
)

func TestRetryReleasesForkAndTarget(t *testing.T) {
	forBothOrdersShared(t, func(t *testing.T, c coordination) {
		got := c.run(t, "testdata/execution_order/test_retry_releases_fork_and_target.yaml", "--forks", "1")

		most_attempts := 0
		for _, host := range sources {
			ready := saved(t, got, host, "results", "ready")
			attempts, _ := ready["attempts"].(int)
			most_attempts = max(most_attempts, attempts)
			if ready["failed"] != false {
				t.Errorf("%s ready = %v, want success once both sources started", host, ready)
			}
		}
		if most_attempts < 2 {
			t.Errorf("most attempts = %d, want a retry", most_attempts)
		}
		dir := c.dirs[shared]
		times := strings.Fields(c.exec(t, shared, "stat", "-c", "%.9Y", dir+"/web01", dir+"/web02"))
		if len(times) != 2 {
			t.Fatalf("first attempt times = %q, want one per source", times)
		}
		// Reading each time as a duration since the epoch keeps its nanoseconds.
		var first_attempts [2]time.Duration
		for i, value := range times {
			at, err := time.ParseDuration(value + "s")
			if err != nil {
				t.Fatal(err)
			}
			first_attempts[i] = at
		}
		gap := (first_attempts[0] - first_attempts[1]).Abs()
		t.Logf("first attempts %v apart", gap)
		if gap >= time.Second {
			t.Errorf("first attempts %v apart, want the peer to start within the 1s delay", gap)
		}
	})
}

func TestCancellation(t *testing.T) {
	forBothOrdersShared(t, func(t *testing.T, c coordination) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		ids := make(map[string]string, len(sources))
		for _, host := range sources {
			ids[host] = c.env.find(t, host).ID
		}
		// A fatal load error can end the case before the markers appear.
		// Join the watcher before removing its directories on every exit.
		var cancelled time.Time
		done := make(chan struct{})
		t.Cleanup(func() { <-done })
		go func() {
			defer func() {
				cancelled = time.Now()
				cancel()
				close(done)
			}()
			for _, host := range sources {
				if err := await(ctx, ids[host], c.dirs[host]+"/started"); err != nil {
					if ctx.Err() != nil {
						return
					}
					t.Errorf("%s never started: %v", host, err)
					return
				}
			}
		}()

		got, err := tryPlayContext(ctx, t, c.cfg, c.hosts, "testdata/execution_order/test_cancellation.yaml", "--execution-order", c.order)

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run = %v, want context cancelled", err)
		}
		<-done
		if waited := time.Since(cancelled); waited > 10*time.Second {
			t.Errorf("Run returned %v after cancellation", waited)
		}
		for _, host := range sources {
			if e := one[events.TaskStatus](t, got, host, "done"); strings.TrimSpace(e.Stdout) != "done" {
				t.Errorf("%s done = %+v, want its completed result kept", host, e)
			}
			c.absent(t, host, "finished", "unreached")
			if ps := c.exec(t, host, "sh", "-c", `grep -l "[s]eq 300" /proc/[0-9]*/cmdline 2>/dev/null || true`); ps != "" {
				t.Errorf("%s: cancelled command still running: %s", host, ps)
			}
			if n := c.lines(t, host, "attempts"); !slices.Equal(n, []string{"attempt"}) {
				t.Errorf("%s attempts = %q, want one", host, n)
			}
		}
	})
}
