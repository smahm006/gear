// TICKET-007: a host's runtime saves must survive from one play to the
// next within a run, including a play where that host does not appear,
// while CLI extra-vars stay strongest at every play's rebuild and a fresh
// run starts with nothing carried over.

package playbook

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook/state"
)

const threeHostInventoryYAML = `
ga:
  hosts:
    a:
      vars:
        gear_connection: local
        tag: alpha
gb:
  hosts:
    b:
      vars:
        gear_connection: local
        tag: beta
gc:
  hosts:
    c:
      vars:
        gear_connection: local
        tag: gamma
`

func buildThreeHostRunState(t *testing.T, playbook_path string, extra_vars []string) *state.RunState {
	t.Helper()
	inventory_path := filepath.Join(t.TempDir(), "inventory.yml")
	if err := os.WriteFile(inventory_path, []byte(threeHostInventoryYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	inv := inventory.NewInventory()
	if err := inv.Load(inventory_path); err != nil {
		t.Fatalf("Inventory.Load: %v", err)
	}
	flags := &cli.Flags{PlaybookPath: playbook_path, Forks: 4, ExtraVars: extra_vars}
	rs := state.NewRunState(flags, &cli.Config{}, inv)
	t.Cleanup(rs.Stop)
	return rs
}

// TestRuntimePersistsAcrossPlaysWithAbsentHost runs three plays over
// overlapping host sets - host b is absent from the middle play - and
// proves: (1) a runtime save made in play 1 is still visible in play 3 for
// the host that skipped play 2, with no fabricated play-2 contribution;
// (2) CLI extra-vars stay the strongest tier at every play's rebuild, even
// over a same-named value play 2 saved at runtime (D17, D19).
func TestRuntimePersistsAcrossPlaysWithAbsentHost(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, "site.yml")
	playbook_yaml := `
- groups: [ga, gb, gc]
  pre:
    - !shell {name: p1-trail, cmd: "printf %s {{.tag}}-p1", save: trail}
    - !shell {name: p1-shared, cmd: "printf %s {{.shared}}", save: shared}
- groups: [ga, gc]
  pre:
    - !shell {name: p2-trail, cmd: "printf %s {{.trail.out}}-p2", save: trail}
    - !shell {name: p2-probe, cmd: "printf %s {{.shared}}", save: probe_shared}
- groups: [ga, gb, gc]
  pre:
    - !shell {name: p3-trail, cmd: "printf %s {{.trail.out}}-p3", save: trail}
`
	if err := os.WriteFile(path, []byte(playbook_yaml), 0o600); err != nil {
		t.Fatal(err)
	}

	rs := buildThreeHostRunState(t, path, []string{"shared=cli-wins"})
	var p Playbook
	if err := p.Load(rs.ParsedFlags, &cli.Config{}, rs.Inventory); err != nil {
		t.Fatalf("Playbook.Load: %v", err)
	}
	if err := p.Run(t.Context(), rs); err != nil {
		t.Fatalf("Playbook.Run: %v", err)
	}

	trail := func(host string) string {
		t.Helper()
		result, ok := rs.Status.HostVariables[host]["trail"].(map[string]any)
		if !ok {
			t.Fatalf("host %q has no trail result", host)
		}
		return result["out"].(string)
	}
	if got, want := trail("a"), "alpha-p1-p2-p3"; got != want {
		t.Errorf("a.trail.out = %q, want %q (present every play)", got, want)
	}
	if got, want := trail("c"), "gamma-p1-p2-p3"; got != want {
		t.Errorf("c.trail.out = %q, want %q (present every play)", got, want)
	}
	if got, want := trail("b"), "beta-p1-p3"; got != want {
		t.Errorf("b.trail.out = %q, want %q (play 1's save must survive play 2's absence, and play 2 must not contribute)", got, want)
	}

	probe, ok := rs.Status.HostVariables["a"]["probe_shared"].(map[string]any)
	if !ok {
		t.Fatal("host a has no probe_shared result")
	}
	if got, want := probe["out"], "cli-wins"; got != want {
		t.Errorf("probe_shared.out = %v, want %q (extra-vars must still win over the play-1 runtime save)", got, want)
	}
}

// TestRunStatusResetsSelectionAndFailureStatePerPlay guards that a fresh
// RunStatus never inherits the previous play's FailedHosts or Warnings
// while runtime values do carry over (D19).
func TestRunStatusResetsSelectionAndFailureStatePerPlay(t *testing.T) {
	rs := buildThreeHostRunState(t, filepath.Join(t.TempDir(), "unused.yml"), nil)
	rs.Runtime["a"]["trail"] = "from-play-one"

	hosts := map[string]*inventory.Host{"a": rs.Inventory.Hosts["a"]}
	status1 := state.NewRunStatus(hosts, inventory.PlayVars{}, rs.Runtime)
	status1.FailedHosts["a"] = hosts["a"]

	status2 := state.NewRunStatus(hosts, inventory.PlayVars{}, rs.Runtime)
	if len(status2.FailedHosts) != 0 {
		t.Errorf("new play's FailedHosts = %v, want empty - failure state must not leak across plays", status2.FailedHosts)
	}
	if status2.HostVariables["a"]["trail"] != "from-play-one" {
		t.Errorf("new play's HostVariables[trail] = %v, want runtime value carried over", status2.HostVariables["a"]["trail"])
	}
}

// TestNewRunStateStartsFreshRuntime proves a new invocation never carries
// over runtime values from a previous RunState - there is no disk cache or
// implicit cross-run state (D19).
func TestNewRunStateStartsFreshRuntime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unused.yml")
	first := buildThreeHostRunState(t, path, nil)
	first.Runtime["a"]["trail"] = "leftover"

	second := buildThreeHostRunState(t, path, nil)
	if len(second.Runtime["a"]) != 0 {
		t.Errorf("fresh RunState.Runtime[a] = %v, want empty", second.Runtime["a"])
	}
}

// TestRuntimeWritesIsolatedAcrossHostsUnderRace mutates many hosts' nested
// runtime values concurrently and, under the race detector, asserts that
// resolving one host's variables never observes another host's write or a
// later mutation of an earlier snapshot - merge.Layer's deep copy plus one
// map entry per host must keep writes from aliasing across hosts (D18-D19).
// Run with -race (make test does).
func TestRuntimeWritesIsolatedAcrossHostsUnderRace(t *testing.T) {
	rs := buildThreeHostRunState(t, filepath.Join(t.TempDir(), "unused.yml"), nil)
	names := []string{"a", "b", "c"}

	var wg sync.WaitGroup
	for _, name := range names {
		wg.Go(func() {
			for iter := 0; iter < 50; iter++ {
				rs.Runtime[name]["nested"] = map[string]any{"owner": name, "iter": iter}
				hosts := map[string]*inventory.Host{name: rs.Inventory.Hosts[name]}
				status := state.NewRunStatus(hosts, inventory.PlayVars{}, rs.Runtime)
				nested, ok := status.HostVariables[name]["nested"].(map[string]any)
				if !ok || nested["owner"] != name {
					t.Errorf("host %q resolved nested.owner = %v, want %q (no cross-host leakage)", name, nested["owner"], name)
				}
				// Mutating the resolved snapshot must never reach back into
				// another host's runtime store or a later resolution.
				nested["owner"] = "corrupted"
			}
		})
	}
	wg.Wait()

	for _, name := range names {
		hosts := map[string]*inventory.Host{name: rs.Inventory.Hosts[name]}
		status := state.NewRunStatus(hosts, inventory.PlayVars{}, rs.Runtime)
		nested := status.HostVariables[name]["nested"].(map[string]any)
		if nested["owner"] != name {
			t.Errorf("after all writes, host %q final nested.owner = %v, want %q (prior mutated snapshot must not have aliased the store)", name, nested["owner"], name)
		}
	}
}

func TestRuntimeReplacesDefaultsAndRespectsExtraVars(t *testing.T) {
	dir := t.TempDir()
	writePlaybookFile(t, dir, "site.yml", `
- groups: [ga]
  defaults: {trail: {old: true}}
  pre:
    - !shell {name: masked, cmd: "printf saved", save: shared}
    - !shell {name: save, cmd: "printf saved", save: trail}
    - !shell {name: same, cmd: 'printf "%s" "{{ .shared }}/{{ defined "trail.old" }}/{{ defined "item" }}"', save: same}
- groups: [ga]
  vars: {trail: {old: true}}
  pre:
    - !shell {name: later, cmd: 'printf "%s" "{{ .trail.out }}/{{ defined "trail.old" }}"', save: later}
`)
	rs := buildThreeHostRunState(t, filepath.Join(dir, "site.yml"), []string{"shared=first", "shared=cli"})
	var p Playbook
	if err := p.Load(rs.ParsedFlags, &cli.Config{}, rs.Inventory); err != nil {
		t.Fatal(err)
	}
	if err := p.Run(t.Context(), rs); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"same": "cli/false/false", "later": "saved/false", "shared": "saved"} {
		if got := rs.Runtime["a"][key].(map[string]any)["out"]; got != want {
			t.Errorf("runtime %s.out = %v, want %q", key, got, want)
		}
	}
	rs.Status.HostVariables["a"]["later"].(map[string]any)["out"] = "changed"
	if got := rs.Runtime["a"]["later"].(map[string]any)["out"]; got != "saved/false" {
		t.Errorf("runtime later.out after mutating view = %v", got)
	}
}
