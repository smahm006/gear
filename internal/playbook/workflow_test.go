package playbook

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/tasks"
)

func TestLocalConvergence(t *testing.T) {
	for _, order := range []string{cli.ExecutionOrderTask, cli.ExecutionOrderHost} {
		t.Run(order, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "marker")
			drift := func() {
				if err := os.Chmod(path, 0600); err != nil {
					t.Fatal(err)
				}
			}

			proveConvergence(t, &cli.Config{}, "localhost", path, order, drift)
		})
	}

	t.Run("check leaves files untouched", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "marker")
		if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
			t.Fatal(err)
		}
		before := snapshot(t, dir)
		hosts := fmt.Sprintf("targets:\n  env:\n    MARKER: %q\n  hosts: [localhost]\n", path)

		got := runPlay(t, &cli.Config{}, hosts, "testdata/convergence/test_local_convergence/check.yaml",
			"--check", "--extra-vars", "marker="+path)

		if after := snapshot(t, dir); !maps.Equal(before, after) {
			t.Errorf("after check = %v, want %v", after, before)
		}
		if len(got.results) != 0 || len(got.checks) != 1 ||
			got.checks[0].Verdict != events.CheckWouldExecute || got.summary.Counts["localhost"] != (events.HostCounts{Skipped: 1}) {
			t.Errorf("check = %+v, want would_execute", got)
		}
	})
}

func TestLocalScheduling(t *testing.T) {
	t.Run("failed host drops out", func(t *testing.T) {
		const hosts = `targets:
  hosts:
    bad:
      vars: {gear_connection: local, code: 42}
    good:
      vars: {gear_connection: local, code: 0}
`

		got, err := tryPlay(t, &cli.Config{}, hosts, "testdata/scheduling/test_local_scheduling/failure.yaml",
			"--execution-order", cli.ExecutionOrderHost)

		var failed *FailedHostsError
		if !errors.As(err, &failed) || !slices.Equal(failed.Hosts, []string{"bad"}) {
			t.Errorf("Run = %v, want FailedHostsError naming bad", err)
		}
		want := map[string]events.HostCounts{"bad": {Failed: 1}, "good": {OK: 2}}
		if len(got.failures) != 1 || !maps.Equal(got.summary.Counts, want) {
			t.Fatalf("run = %+v, want counts %v and one failure", got, want)
		}
		failure, ok := got.failures[0].(events.TaskFailed)
		if !ok || failure.Host != "bad" || failure.Task != "probe" || failure.RC != 42 {
			t.Errorf("failure = %+v, want bad host failing probe with rc 42", got.failures[0])
		}
	})

	for _, order := range []string{cli.ExecutionOrderTask, cli.ExecutionOrderHost} {
		t.Run(order, func(t *testing.T) {
			timeline := filepath.Join(t.TempDir(), "timeline")
			hosts := fmt.Sprintf(`targets:
  env: {TIMELINE: %q}
  hosts:
    slow:
      vars: {gear_connection: local, label: slow}
    fast:
      vars: {gear_connection: local, label: fast}
`, timeline)

			runPlay(t, &cli.Config{}, hosts, "testdata/scheduling/test_local_scheduling/order.yaml",
				"--execution-order", order, "--extra-vars", "order="+order)

			data, err := os.ReadFile(timeline)
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Fields(string(data))
			want := []string{"first-fast", "second-fast", "first-slow", "second-slow"}
			if order == cli.ExecutionOrderTask && len(lines) == 4 {
				slices.Sort(lines[:2])
				slices.Sort(lines[2:])
				want = []string{"first-fast", "first-slow", "second-fast", "second-slow"}
			}
			if !slices.Equal(lines, want) {
				t.Errorf("timeline = %s, want %v (peers may swap in task order)", data, want)
			}
		})
	}
}

// TestControlsNeedNoSSH ends its book with facts so that the same run proves the
// host was unreachable while the controls reported.
func TestControlsNeedNoSSH(t *testing.T) {
	const hosts = `targets:
  hosts:
    offline:
      vars: {gear_ssh_hostname: "127.0.0.1", gear_ssh_port: "1"}
`
	for _, order := range []string{cli.ExecutionOrderTask, cli.ExecutionOrderHost} {
		t.Run(order, func(t *testing.T) {
			dir := t.TempDir()
			cfg := &cli.Config{
				SSHUser:        "gear",
				SSHKeyPath:     filepath.Join(dir, "missing_key"),
				KnownHostsPath: filepath.Join(dir, "known_hosts"),
			}

			got, err := tryPlay(t, cfg, hosts, "testdata/control/test_controls_need_no_ssh.yaml",
				"--execution-order", order)

			var unreachable *tasks.NoLiveHostsError
			if !errors.As(err, &unreachable) || unreachable.Task != "gather" {
				t.Errorf("Run = %v, want NoLiveHostsError naming gather", err)
			}
			if len(got.echoes) != 1 || got.echoes[0].Host != "offline" || got.echoes[0].Task != "announce" ||
				got.echoes[0].Message != "answer 42" {
				t.Errorf("echoes = %+v, want offline announcing answer 42", got.echoes)
			}
			if len(got.failures) == 0 {
				t.Fatalf("run = %+v, want the ignored reject failure first", got)
			}
			rejected, ok := got.failures[0].(events.TaskFailed)
			if !ok || rejected.Host != "offline" || rejected.Task != "reject" || !rejected.Ignored ||
				rejected.Message != "fail: explicit failure" {
				t.Errorf("first failure = %+v, want ignored reject with an explicit failure", got.failures[0])
			}
		})
	}
}
