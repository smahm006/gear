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

// TestRuntimeValuesCrossPlays proves facts, assignments and saves stay with
// their source across a play that runs only on another host.
func TestRuntimeValuesCrossPlays(t *testing.T) {
	forBothOrdersShared(t, func(t *testing.T, c coordination) {
		got := c.run(t, "testdata/persist.yml")
		for _, host := range sources {
			vars := one[events.TaskDebug](t, got, host, "recalled").Vars
			facts, _ := vars["gear_facts"].(map[string]any)
			read := saved(t, got, host, "recalled", "read")
			if vars["token"] != host+" on "+host || facts["hostname"] != host || stdout(read) != host {
				t.Errorf("%s recalled = %v", host, vars)
			}
		}
	})
}

func TestRetryReleasesForkAndTarget(t *testing.T) {
	forBothOrdersShared(t, func(t *testing.T, c coordination) {
		got := c.run(t, "testdata/retry.yml", "--forks", "1")
		ready := saved(t, got, "web01", "results", "ready")
		attempts, _ := ready["attempts"].(int)
		// Task order starts web01 first. Host order may start either.
		if ready["failed"] != false || attempts < 1 || c.order == "task" && attempts < 2 {
			t.Errorf("web01 ready = %v, want success after web02 progressed", ready)
		}
	})
}

// TestCancellation cancels once both sources are inside the second task,
// first while their commands run and then while they sleep between
// attempts. Run must return well before either would have ended.
func TestCancellation(t *testing.T) {
	for _, book := range []string{"testdata/cancel_running.yml", "testdata/cancel_waiting.yml"} {
		t.Run(book, func(t *testing.T) {
			forBothOrdersShared(t, func(t *testing.T, c coordination) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				ids := make(map[string]string, len(sources))
				for _, host := range sources {
					ids[host] = c.env.find(t, host).ID
				}
				cancelled := make(chan time.Time, 1)
				go func() {
					defer func() { cancelled <- time.Now(); cancel() }()
					for _, host := range sources {
						if err := await(ctx, ids[host], c.dirs[host]+"/started"); err != nil {
							t.Errorf("%s never started: %v", host, err)
							return
						}
					}
				}()

				got, err := tryPlayContext(ctx, t, c.cfg, c.hosts, book, "--execution-order", c.order)
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("Run = %v, want context cancelled", err)
				}
				if waited := time.Since(<-cancelled); waited > 10*time.Second {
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
				}
				if strings.HasSuffix(book, "waiting.yml") {
					for _, host := range sources {
						if n := c.lines(t, host, "attempts"); !slices.Equal(n, []string{"attempt"}) {
							t.Errorf("%s attempts = %q, want one", host, n)
						}
					}
				}
			})
		})
	}
}

// await blocks until path exists in container id, ctx ends or a deadline passes.
func await(ctx context.Context, id, path string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	for {
		// The wait itself runs in the container, to spare one exec per poll.
		_, err := docker("exec", id, "timeout", "1", "sh", "-c", `until [ -e "$1" ]; do sleep 0.05; done`, "sh", path)
		if err == nil || ctx.Err() != nil {
			return err
		}
	}
}
