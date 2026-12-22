package engine_test

import (
	"bufio"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook"
	"github.com/smahm006/gear/internal/playbook/state"
)

type transcript struct {
	results  []events.TaskStatus
	checks   []events.TaskCheckStatus
	summary  events.Summary
	failures []events.Event
}

func (r *transcript) Handle(env events.Envelope) {
	switch e := env.Event.(type) {
	case events.TaskStatus:
		r.results = append(r.results, e)
	case events.TaskCheckStatus:
		r.checks = append(r.checks, e)
	case events.Summary:
		r.summary = e
	case events.TaskFailed, events.HostConnectFailed:
		r.failures = append(r.failures, e)
	}
}

func runPlay(t *testing.T, cfg *cli.Config, hosts, book string, args ...string) transcript {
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
	rs := state.NewRunState(flags, cfg, inv, &got)
	err = p.Run(t.Context(), rs)
	rs.Stop()
	if err != nil {
		t.Fatalf("Run: %v, failures: %+v", err, got.failures)
	}
	return got
}

func proveConvergence(t *testing.T, cfg *cli.Config, host, path, order string, drift func()) {
	t.Helper()
	hosts := fmt.Sprintf("targets:\n  env:\n    MARKER: %q\n  hosts: [%q]\n", path, host)
	for i, changed := range []int{1, 0, 1} {
		if i == 2 {
			drift()
		}
		got := runPlay(t, cfg, hosts, "testdata/converge.yml", "--extra-vars", "marker="+path, "--execution-order", order)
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

func TestLocalConvergence(t *testing.T) {
	for _, order := range []string{cli.ExecutionOrderTask, cli.ExecutionOrderHost} {
		t.Run(order, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "marker")
			proveConvergence(t, &cli.Config{}, "localhost", path, order, func() {
				if err := os.Chmod(path, 0600); err != nil {
					t.Fatal(err)
				}
			})
		})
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

func TestCheckLeavesDirectoryUntouched(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "marker")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, dir)
	hosts := fmt.Sprintf("targets:\n  env:\n    MARKER: %q\n  hosts: [localhost]\n", path)
	got := runPlay(t, &cli.Config{}, hosts, "testdata/check.yml", "--check", "--extra-vars", "marker="+path)
	if after := snapshot(t, dir); !maps.Equal(before, after) {
		t.Errorf("after check = %v, want %v", after, before)
	}
	if len(got.results) != 0 || len(got.checks) != 1 ||
		got.checks[0].Verdict != events.CheckWouldExecute || got.summary.Counts["localhost"].Changed != 1 {
		t.Errorf("check = %+v, want would_execute", got)
	}
}

func TestFailedHostDropsOut(t *testing.T) {
	const hosts = `targets:
  hosts:
    bad:
      vars: {gear_connection: local, code: 42}
    good:
      vars: {gear_connection: local, code: 0}
`
	got := runPlay(t, &cli.Config{}, hosts, "testdata/failure.yml", "--execution-order", cli.ExecutionOrderHost)
	want := map[string]events.HostCounts{"bad": {Failed: 1}, "good": {OK: 2}}
	if len(got.failures) != 1 || !maps.Equal(got.summary.Counts, want) {
		t.Fatalf("run = %+v, want counts %v and one failure", got, want)
	}
	failure, ok := got.failures[0].(events.TaskFailed)
	if !ok || failure.Host != "bad" || failure.Task != "probe" || failure.RC != 42 {
		t.Errorf("failure = %+v, want bad host failing probe with rc 42", got.failures[0])
	}
}

// TestExecutionOrderDistinguishesProgress is the two-host CLI smoke case
// for D32-D34: a slow and a fast host run the same two tasks, and each
// host appends its own progress to a shared file as it goes - the only
// way an operator would actually see the difference. Task order holds
// every host at the barrier between "first" and "second"; host order lets
// the fast host finish "second" before the slow host even finishes "first".
func TestExecutionOrderDistinguishesProgress(t *testing.T) {
	hosts := "targets:\n" +
		"  hosts:\n" +
		"    slow:\n" +
		"      vars: {gear_connection: local, label: slow}\n" +
		"    fast:\n" +
		"      vars: {gear_connection: local, label: fast}\n"

	t.Run(cli.ExecutionOrderTask, func(t *testing.T) {
		timeline := filepath.Join(t.TempDir(), "timeline")
		runPlay(t, &cli.Config{}, hosts, "testdata/order.yml", "--extra-vars", "timeline="+timeline, "--execution-order", cli.ExecutionOrderTask)
		lines := readLines(t, timeline)
		if len(lines) != 4 {
			t.Fatalf("timeline = %v, want 4 entries", lines)
		}
		for _, line := range lines[:2] {
			if !strings.HasPrefix(line, "first-") {
				t.Fatalf("timeline = %v, want both \"first\" entries before either \"second\"", lines)
			}
		}
	})

	t.Run(cli.ExecutionOrderHost, func(t *testing.T) {
		timeline := filepath.Join(t.TempDir(), "timeline")
		runPlay(t, &cli.Config{}, hosts, "testdata/order.yml", "--extra-vars", "timeline="+timeline, "--execution-order", cli.ExecutionOrderHost)
		lines := readLines(t, timeline)
		if len(lines) != 4 {
			t.Fatalf("timeline = %v, want 4 entries", lines)
		}
		secondFast, firstSlow := -1, -1
		for i, line := range lines {
			switch line {
			case "second-fast":
				secondFast = i
			case "first-slow":
				if firstSlow < 0 {
					firstSlow = i
				}
			}
		}
		if secondFast < 0 || firstSlow < 0 || secondFast >= firstSlow {
			t.Fatalf("timeline = %v, want fast to finish \"second\" before slow finishes \"first\"", lines)
		}
	})
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	return lines
}
