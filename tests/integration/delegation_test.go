//go:build integration

package integration_test

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/playbook"
)

func TestSharedTargetExclusion(t *testing.T) {
	forBothOrdersShared(t, func(t *testing.T, c coordination) {
		got := c.run(t, "testdata/delegation/test_shared_target_exclusion.yaml", "--forks", "20")

		// Delegated work counts for its source, never for the target it used.
		each := events.HostCounts{Changed: 2, Skipped: 2}
		want_counts := map[string]events.HostCounts{"web01": each, "web02": each, shared: each}
		if !maps.Equal(got.summary.Counts, want_counts) {
			t.Errorf("summary = %+v, want %+v", got.summary.Counts, want_counts)
		}
		if apart := c.lines(t, shared, "apart/log"); !slices.Contains(apart, "overlap") {
			t.Errorf("separate targets log = %q, want an overlap", apart)
		}
		log := c.lines(t, shared, "log")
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
}

func TestSharedTargetWithdrawal(t *testing.T) {
	forBothOrdersShared(t, func(t *testing.T, c coordination) {
		logins := func(role string) int {
			t.Helper()
			out, err := dockerLogs(t.Context(), c.env.find(t, role).ID)
			if err != nil {
				t.Fatal(err)
			}
			return strings.Count(out, "Accepted publickey")
		}
		roles := []string{"web01", "web02", shared}
		before := make(map[string]int, len(roles))
		for _, role := range roles {
			before[role] = logins(role)
		}

		got, err := c.try(t, "testdata/delegation/test_shared_target_withdrawal.yaml")

		var failed *playbook.FailedHostsError
		if !errors.As(err, &failed) || !slices.Equal(failed.Hosts, sources) {
			t.Fatalf("Run = %v, want failed hosts %v", err, sources)
		}
		var lost *connection.LostError
		severed := one[events.TaskFailed](t, got, "web01", "sever")
		if !strings.Contains(severed.Message, "connection to host "+shared+" lost") {
			t.Errorf("web01 sever = %+v, want the lost connection to %s", severed, shared)
		}
		var withdrawn *connection.WithdrawnError
		refused := one[events.HostConnectFailed](t, got, "web02", "reuse")
		if !errors.As(refused.Err, &withdrawn) || withdrawn.Host != shared || !errors.As(refused.Err, &lost) {
			t.Errorf("web02 reuse = %v, want %s withdrawn for the lost connection", refused.Err, shared)
		}
		if visits := c.lines(t, shared, "visits"); !slices.Equal(visits, []string{"web01"}) {
			t.Errorf("visits = %v, want the severed command run once and nothing after it", visits)
		}
		for _, host := range sources {
			if ran := c.lines(t, host, "after"); !slices.Equal(ran, []string{host}) {
				t.Errorf("%s later work = %q, want it run once", host, ran)
			}
		}
		c.absent(t, shared, "after")
		for _, role := range roles {
			if n := logins(role) - before[role]; n != 1 {
				t.Errorf("%s accepted %d logins, want 1", role, n)
			}
		}
	})
}

func TestDelegatedResultsBelongToSource(t *testing.T) {
	forBothOrdersShared(t, func(t *testing.T, c coordination) {
		got := c.failEverywhere(t, "testdata/delegation/test_delegated_results_belong_to_source.yaml", "stop")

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
