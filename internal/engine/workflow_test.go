package engine_test

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/secrets"
	"github.com/smahm006/gear/internal/tasks"
)

type transcript struct {
	results  []events.TaskStatus
	checks   []events.TaskCheckStatus
	echoes   []events.TaskEcho
	summary  events.Summary
	failures []events.Event
}

func (r *transcript) Handle(env events.Envelope) {
	switch e := env.Event.(type) {
	case events.TaskStatus:
		r.results = append(r.results, e)
	case events.TaskCheckStatus:
		r.checks = append(r.checks, e)
	case events.TaskEcho:
		r.echoes = append(r.echoes, e)
	case events.Summary:
		r.summary = e
	case events.TaskFailed, events.HostConnectFailed:
		r.failures = append(r.failures, e)
	}
}

// runPlay runs a book that no host may fail.
func runPlay(t *testing.T, cfg *cli.Config, hosts, book string, args ...string) transcript {
	t.Helper()
	got, err := tryPlay(t, cfg, hosts, book, args...)
	if err != nil {
		t.Fatalf("Run: %v, failures: %+v", err, got.failures)
	}
	return got
}

// tryPlay returns the run's own error and fails the test only on bad setup.
func tryPlay(t *testing.T, cfg *cli.Config, hosts, book string, args ...string) (transcript, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "inventory.yml")
	if err := os.WriteFile(path, []byte(hosts), 0600); err != nil {
		t.Fatal(err)
	}
	inv := inventory.NewInventory()
	if err := inv.Load(path); err != nil {
		t.Fatal(err)
	}
	flags, err := cli.Parse(append([]string{"-i", path, "-p", book}, args...))
	if err != nil {
		t.Fatal(err)
	}
	p := playbook.NewPlaybook()
	if err := p.Load(flags, cfg, inv); err != nil {
		t.Fatal(err)
	}
	var got transcript
	rs := state.NewRunState(flags, cfg, inv, secrets.NewRegistry(), &got)
	err = p.Run(t.Context(), rs)
	rs.Stop()
	return got, err
}

func proveConvergence(t *testing.T, cfg *cli.Config, host, path, order string, drift func()) {
	t.Helper()
	hosts := fmt.Sprintf("targets:\n  env:\n    MARKER: %q\n  hosts: [%q]\n", path, host)
	for i, changed := range []int{1, 0, 1} {
		if i == 2 {
			drift()
		}
		got := runPlay(t, cfg, hosts, "testdata/convergence/test_local_convergence/apply.yaml", "--extra-vars", "marker="+path, "--execution-order", order)
		want := events.HostCounts{OK: 2 - changed, Changed: changed}
		if len(got.results) != 2 || !maps.Equal(got.summary.Counts, map[string]events.HostCounts{host: want}) {
			t.Fatalf("run %d = %+v, want two results and %+v", i+1, got, want)
		}
		marker, shell := got.results[0], got.results[1]
		verdict := events.VerdictOK
		if changed == 1 {
			verdict = events.VerdictChanged
		}
		if marker.Task != "marker" || marker.Verdict != verdict {
			t.Errorf("run %d marker = %+v, want %v", i+1, marker, verdict)
		}
		if shell.Task != "inspect" || shell.Verdict != events.VerdictOK || shell.Stdout != "640\n" {
			t.Errorf("run %d inspect = %+v, want ok and mode 640", i+1, shell)
		}
	}
}

type fileState struct {
	mode     os.FileMode
	modified time.Time
	contents string
}

func snapshot(t *testing.T, dir string) map[string]fileState {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	files := make(map[string]fileState)
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name()] = fileState{mode: info.Mode(), modified: info.ModTime(), contents: string(data)}
	}
	return files
}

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

		var failed *playbook.FailedHostsError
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
