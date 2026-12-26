package playbook

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/secrets"
	"github.com/smahm006/gear/internal/variables"
)

func TestRuntimeAcrossPlays(t *testing.T) {
	t.Run("absent host", func(t *testing.T) {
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
		path := writePlaybookFile(t, t.TempDir(), "site.yml", playbook_yaml)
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
	})

	t.Run("replaces defaults", func(t *testing.T) {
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
	})
}

func TestCredentialRegistration(t *testing.T) {
	const inventory_yaml = `
web:
  hosts:
    local:
      vars: {gear_connection: local, gear_ssh_password: unused-pass, gear_ssh_private_key: /keys/id_test}
db:
  hosts:
    bastion:
      vars: {gear_ssh_password: delegate-pass}
`
	const site = `
- name: first
  groups: [web]
  vars: {seen: "unused-pass delegate-pass dynamic-pass"}
  pre:
    - !debug {}
    - !echo {msg: "{{ .seen }} {{ .gear_ssh_private_key }}", save: said}
- name: second
  groups: [web]
  pre:
    - !shell {name: retried, cmd: "echo delegate-pass; false", and: {retry: 1, errors: ignore}}
    - !echo {name: trigger, msg: go, report: {changed: true}, and: {notify: announce}}
  handlers:
    - !echo {msg: "handled delegate-pass", with: {subscribe: announce}}
`
	run := func(t *testing.T, hosts string, dynamic ...string) (*collectSink, *state.RunState) {
		t.Helper()
		dir := t.TempDir()
		inv := inventory.NewInventory()
		if err := inv.Load(writePlaybookFile(t, dir, "inventory.yml", hosts)); err != nil {
			t.Fatal(err)
		}
		flags := &cli.Flags{PlaybookPath: writePlaybookFile(t, dir, "site.yml", site), Forks: 2}
		var p Playbook
		if err := p.Load(flags, &cli.Config{}, inv); err != nil {
			t.Fatal(err)
		}
		sink := &collectSink{}
		rs := state.NewRunState(flags, &cli.Config{}, inv, secrets.NewRegistry(), sink)
		t.Cleanup(rs.Stop)
		for _, value := range dynamic {
			rs.Secrets.Register(value)
		}
		if err := p.Run(t.Context(), rs); err != nil {
			t.Fatal(err)
		}
		rs.Stop()
		return sink, rs
	}

	t.Run("known before use", func(t *testing.T) {
		sink, rs := run(t, inventory_yaml, "dynamic-pass")

		shown := fmt.Sprintf("%+v", sink.events)
		for _, secret := range []string{"unused-pass", "delegate-pass", "dynamic-pass"} {
			if strings.Contains(shown, secret) {
				t.Errorf("events leak %q: %s", secret, shown)
			}
		}
		want := []string{"******** ******** ******** /keys/id_test", "go", "handled ********"}
		if got := sink.echoMessages(); !slices.Equal(got, want) {
			t.Errorf("echoes = %q, want %q", got, want)
		}
		said := rs.Runtime["local"]["said"].(map[string]any)["msg"]
		if want := "unused-pass delegate-pass dynamic-pass /keys/id_test"; said != want {
			t.Errorf("saved msg = %v, want %q", said, want)
		}
	})

	t.Run("second invocation", func(t *testing.T) {
		run(t, inventory_yaml, "dynamic-pass")

		sink, _ := run(t, "web:\n  hosts:\n    local:\n      vars: {gear_connection: local, gear_ssh_private_key: /keys/id_test}\n")

		if got, want := sink.echoMessages()[0], "unused-pass delegate-pass dynamic-pass /keys/id_test"; got != want {
			t.Errorf("echo = %q, want %q", got, want)
		}
	})
}

func TestRunStateIsolation(t *testing.T) {
	t.Run("fresh secrets", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "unused.yml")
		first := buildThreeHostRunState(t, path, nil)
		first.Secrets.Register("leftover")

		second := buildThreeHostRunState(t, path, nil)

		if got := second.Secrets.Mask("leftover"); got != "leftover" {
			t.Errorf("fresh RunState masks %q", got)
		}
	})

	t.Run("failures reset", func(t *testing.T) {
		rs := buildThreeHostRunState(t, filepath.Join(t.TempDir(), "unused.yml"), nil)
		rs.Runtime["a"]["trail"] = "from-play-one"

		hosts := map[string]*inventory.Host{"a": rs.Inventory.Hosts["a"]}
		status1 := state.NewRunStatus(hosts, variables.Sources{}, rs.Runtime)
		status1.FailedHosts["a"] = hosts["a"]

		status2 := state.NewRunStatus(hosts, variables.Sources{}, rs.Runtime)

		if len(status2.FailedHosts) != 0 {
			t.Errorf("new play's FailedHosts = %v, want empty - failure state must not leak across plays", status2.FailedHosts)
		}
		if status2.HostVariables["a"]["trail"] != "from-play-one" {
			t.Errorf("new play's HostVariables[trail] = %v, want runtime value carried over", status2.HostVariables["a"]["trail"])
		}
	})

	t.Run("fresh runtime", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "unused.yml")
		first := buildThreeHostRunState(t, path, nil)
		first.Runtime["a"]["trail"] = "leftover"

		second := buildThreeHostRunState(t, path, nil)

		if len(second.Runtime["a"]) != 0 {
			t.Errorf("fresh RunState.Runtime[a] = %v, want empty", second.Runtime["a"])
		}
	})

	t.Run("concurrent hosts", func(t *testing.T) {
		rs := buildThreeHostRunState(t, filepath.Join(t.TempDir(), "unused.yml"), nil)
		names := []string{"a", "b", "c"}

		var wg sync.WaitGroup
		for _, name := range names {
			wg.Go(func() {
				for iter := 0; iter < 50; iter++ {
					rs.Runtime[name]["nested"] = map[string]any{"owner": name, "iter": iter}
					hosts := map[string]*inventory.Host{name: rs.Inventory.Hosts[name]}
					status := state.NewRunStatus(hosts, variables.Sources{}, rs.Runtime)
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
			status := state.NewRunStatus(hosts, variables.Sources{}, rs.Runtime)
			nested := status.HostVariables[name]["nested"].(map[string]any)
			if nested["owner"] != name {
				t.Errorf("after all writes, host %q final nested.owner = %v, want %q (prior mutated snapshot must not have aliased the store)", name, nested["owner"], name)
			}
		}
	})
}
