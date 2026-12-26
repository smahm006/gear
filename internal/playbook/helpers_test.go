package playbook

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/secrets"
)

// testPlayBarrier runs two adjacent plays, the first in the given order, and
// checks that every host finishes the first play before the second starts.
func testPlayBarrier(t *testing.T, order string) {
	t.Helper()
	dir := t.TempDir()
	timeline := filepath.Join(dir, "timeline")
	hosts := fmt.Sprintf(`web:
  env: {TIMELINE: %q}
  hosts:
    slow:
      vars: {gear_connection: local, label: slow}
    fast:
      vars: {gear_connection: local, label: fast}
`, timeline)
	path := writePlaybookFile(t, dir, "inventory.yml", hosts)
	inv := inventory.NewInventory()
	if err := inv.Load(path); err != nil {
		t.Fatal(err)
	}

	site := fmt.Sprintf(`- groups: [web]
  execution_order: %s
  pre:
    - !shell
      cmd: '{{ if eq .label "slow" }}sleep 0.1; {{ end }}echo p1-{{ .label }} >> "$TIMELINE"'
- groups: [web]
  pre:
    - !shell
      cmd: 'echo p2-{{ .label }} >> "$TIMELINE"'
`, order)
	flags := &cli.Flags{PlaybookPath: writePlaybookFile(t, dir, "site.yml", site), Forks: 2}
	var p Playbook
	if err := p.Load(flags, &cli.Config{}, inv); err != nil {
		t.Fatal(err)
	}

	if p[0].executionOrder.String() != order || p[1].executionOrder != engine.TaskOrder {
		t.Fatalf("orders = %v, %v, want %s, task", p[0].executionOrder, p[1].executionOrder, order)
	}
	rs := state.NewRunState(flags, &cli.Config{}, inv, secrets.NewRegistry())
	defer rs.Stop()

	if err := p.Run(t.Context(), rs); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(timeline)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Fields(string(data))
	if len(lines) != 4 {
		t.Fatalf("timeline = %v, want 4 entries", lines)
	}
	slices.Sort(lines[:2])
	slices.Sort(lines[2:])
	if !slices.Equal(lines, []string{"p1-fast", "p1-slow", "p2-fast", "p2-slow"}) {
		t.Errorf("timeline = %s, want both hosts to finish p1 before p2", data)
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
	p := NewPlaybook()
	if err := p.Load(flags, cfg, inv); err != nil {
		t.Fatal(err)
	}
	var got transcript
	rs := state.NewRunState(flags, cfg, inv, secrets.NewRegistry(), &got)
	err = p.Run(t.Context(), rs)
	rs.Stop()
	return got, err
}

// proveConvergence applies a book three times and expects a change, no change,
// then a repair after drift.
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

// fileState is what a preview must leave unchanged.
type fileState struct {
	mode     os.FileMode
	modified time.Time
	contents string
}

// snapshot records every file directly under dir.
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
