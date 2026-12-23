//go:build integration

package integration_test

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/tasks"
)

// TestSharedTargetExclusion runs the shared target's own task and both
// sources' delegated tasks in one critical section. Delegating to separate
// aliases is the control: it shows the section detects overlap, and that
// one fork prevents it without any shared lock.
func TestSharedTargetExclusion(t *testing.T) {
	tests := []struct {
		name, lock, forks string
		overlap           bool
	}{
		{name: "one target", lock: "shared", forks: "20"},
		{name: "separate targets", lock: "own", forks: "20", overlap: true},
		{name: "one fork", lock: "own", forks: "1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			forBothOrdersShared(t, func(t *testing.T, c coordination) {
				c.run(t, "testdata/exclusion.yml", "--forks", tc.forks, "--extra-vars", "lock="+tc.lock)
				log := c.lines(t, shared, "log")
				if got := slices.Contains(log, "overlap"); got != tc.overlap {
					t.Fatalf("overlap = %t, want %t; log %q", got, tc.overlap, log)
				}
				if tc.overlap {
					return
				}
				if len(log) != 6 {
					t.Fatalf("log = %q, want three critical sections", log)
				}
				var entered []string
				for i := 0; i < len(log); i += 2 {
					name, ok := strings.CutPrefix(log[i], "enter ")
					if !ok || log[i+1] != "exit "+name {
						t.Errorf("log = %q, want each section to exit before the next enters", log)
					}
					entered = append(entered, name)
				}
				slices.Sort(entered)
				if want := []string{"controller", "web01", "web02"}; !slices.Equal(entered, want) {
					t.Errorf("sections = %v, want %v", entered, want)
				}
			})
		})
	}
}

// TestDelegatedResultsBelongToSource proves a delegated failure, save and
// total belong to the originating host, and that drop stays within its play
// while abort ends the run.
func TestDelegatedResultsBelongToSource(t *testing.T) {
	forBothOrdersShared(t, func(t *testing.T, c coordination) {
		got, err := c.try(t, "testdata/ownership.yml")
		var stopped *tasks.NoLiveHostsError
		if !errors.As(err, &stopped) || stopped.Task != "stop" {
			t.Fatalf("Run = %v, want the abort to end the playbook", err)
		}

		if e := one[events.TaskFailed](t, got, "web01", "remote"); e.Ignored {
			t.Errorf("web01 remote = %+v, want a failure", e)
		}
		kept := func(host string) map[string]any { return saved(t, got, host, "kept", "where") }
		for _, host := range sources {
			where := kept(host)
			if stdout(where) != shared || where["failed"] != (host == "web01") {
				t.Errorf("%s where = %v, want it run on %s and failed only for web01", host, where, shared)
			}
		}
		visits := c.lines(t, shared, "visits")
		slices.Sort(visits)
		if !slices.Equal(visits, sources) {
			t.Errorf("visits = %v, want each source once", visits)
		}
		c.exec(t, "web02", "test", "-e", c.dirs["web02"]+"/after")
		c.absent(t, "web01", "after", "beyond", "later")
		c.absent(t, "web02", "later")
		if hosts := slices.Sorted(maps.Keys(got.summary.Counts)); !slices.Equal(hosts, sources) {
			t.Errorf("summary hosts = %v, want only the sources", hosts)
		}
	})
}
