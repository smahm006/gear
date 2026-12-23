package inventory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeInventory(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "inventory.yml")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatalf("writeInventory: %v", err)
	}
	return path
}

func TestHostsFormsAllThree(t *testing.T) {
	yaml := `
web:
  hosts: 10.0.0.1
db:
  hosts:
    - 10.0.0.2
    - 10.0.0.3
cache:
  hosts:
    10.0.0.4:
      vars:
        role: cache
`
	inv := NewInventory()
	if err := inv.Load(writeInventory(t, yaml)); err != nil {
		t.Fatalf("Inventory.Load: %v", err)
	}
	for _, name := range []string{"10.0.0.1", "10.0.0.2", "10.0.0.3", "10.0.0.4"} {
		if _, ok := inv.LookupHost(name); !ok {
			t.Errorf("expected host %q to be loaded", name)
		}
	}
	host, _ := inv.LookupHost("10.0.0.4")
	if host.Variables["role"] != "cache" {
		t.Errorf("host 10.0.0.4: Variables[role] = %v, want %q", host.Variables["role"], "cache")
	}
}

func TestBareHostEntryIsAccepted(t *testing.T) {
	yaml := `
web:
  hosts:
    10.0.0.1:
`
	inv := NewInventory()
	if err := inv.Load(writeInventory(t, yaml)); err != nil {
		t.Fatalf("Inventory.Load: %v", err)
	}
	if _, ok := inv.LookupHost("10.0.0.1"); !ok {
		t.Fatal("expected bare host entry to be accepted")
	}
}

func TestQuotedAndUnquotedIPLikeHostKeysMatch(t *testing.T) {
	yaml := `
unquoted:
  hosts: 10.1
quoted:
  hosts: "10.1"
`
	inv := NewInventory()
	if err := inv.Load(writeInventory(t, yaml)); err != nil {
		t.Fatalf("Inventory.Load: %v", err)
	}
	if _, ok := inv.LookupHost("10.1"); !ok {
		t.Fatalf("expected unquoted and quoted host keys to both resolve to %q", "10.1")
	}
	if len(inv.Hosts) != 1 {
		t.Fatalf("expected exactly one host named 10.1, got %v", inv.Hosts)
	}
}

func TestNestedGroupsNearestWins(t *testing.T) {
	yaml := `
servers:
  vars:
    tier: outer
  development:
    hosts: 10.0.0.1
    vars:
      tier: inner
`
	inv := NewInventory()
	if err := inv.Load(writeInventory(t, yaml)); err != nil {
		t.Fatalf("Inventory.Load: %v", err)
	}
	host, ok := inv.LookupHost("10.0.0.1")
	if !ok {
		t.Fatal("expected host 10.0.0.1")
	}
	if host.Variables["tier"] != "inner" {
		t.Errorf("Variables[tier] = %v, want %q (nearest group should win)", host.Variables["tier"], "inner")
	}
}

func TestDuplicateTierWarningNamesBothLocations(t *testing.T) {
	yaml := `
servers:
  vars:
    shared: group-value
  hosts:
    10.0.0.1:
      vars:
        shared: host-value
`
	inv := NewInventory()
	if err := inv.Load(writeInventory(t, yaml)); err != nil {
		t.Fatalf("Inventory.Load: %v", err)
	}
	if len(inv.Warnings) == 0 {
		t.Fatal("expected a duplicate-tier warning for \"shared\"")
	}
	found := false
	for _, w := range inv.Warnings {
		if w.Key == "shared" {
			found = true
			if w.Losing == "" || w.Winning == "" {
				t.Errorf("warning %+v should name both locations", w)
			}
			if w.Winning != `host "10.0.0.1"` {
				t.Errorf("warning winner = %q, want host %q to win", w.Winning, "10.0.0.1")
			}
		}
	}
	if !found {
		t.Fatalf("no warning found for key \"shared\": %v", inv.Warnings)
	}
	host, _ := inv.LookupHost("10.0.0.1")
	if host.Variables["shared"] != "host-value" {
		t.Errorf("Variables[shared] = %v, want %q", host.Variables["shared"], "host-value")
	}
}

func TestTransportSelectionAcrossAllThreeRules(t *testing.T) {
	yaml := `
plain:
  hosts: 10.0.0.1
named:
  hosts: localhost
explicit:
  hosts:
    10.0.0.2:
      vars:
        gear_connection: local
`
	inv := NewInventory()
	if err := inv.Load(writeInventory(t, yaml)); err != nil {
		t.Fatalf("Inventory.Load: %v", err)
	}
	plain, _ := inv.LookupHost("10.0.0.1")
	if plain.IsLocal() {
		t.Error("plain host should default to ssh (not local)")
	}
	named, _ := inv.LookupHost("localhost")
	if !named.IsLocal() {
		t.Error("a host named localhost should be local")
	}
	explicit, _ := inv.LookupHost("10.0.0.2")
	if !explicit.IsLocal() {
		t.Error("gear_connection: local should be local regardless of name")
	}
}

func TestInvalidGearConnectionIsRejectedAtLoad(t *testing.T) {
	yaml := `
servers:
  hosts:
    10.0.0.1:
      vars:
        gear_connection: docker
`
	inv := NewInventory()
	err := inv.Load(writeInventory(t, yaml))
	if err == nil {
		t.Fatal("expected an error for an invalid gear_connection value")
	}
}

func TestGearSudoAcceptsUsernameAndFalse(t *testing.T) {
	yaml := `
servers:
  hosts:
    deploy-user:
      vars:
        gear_sudo: deploy
    disabled:
      vars:
        gear_sudo: false
    unset:
`
	inv := NewInventory()
	if err := inv.Load(writeInventory(t, yaml)); err != nil {
		t.Fatalf("Inventory.Load: %v", err)
	}
	host, _ := inv.LookupHost("deploy-user")
	if got, _ := host.Var("gear_sudo"); got != "deploy" {
		t.Errorf("gear_sudo = %v, want deploy", got)
	}
	disabled, _ := inv.LookupHost("disabled")
	if got, _ := disabled.Var("gear_sudo"); got != false {
		t.Errorf("gear_sudo = %v, want false", got)
	}
}

func TestGearSudoRejectsTrue(t *testing.T) {
	yaml := `
servers:
  hosts:
    10.0.0.1:
      vars:
        gear_sudo: true
`
	inv := NewInventory()
	if err := inv.Load(writeInventory(t, yaml)); err == nil {
		t.Fatal("expected an error: gear_sudo: true has no user to escalate to")
	}
}

func TestGearSudoRejectsMalformedValue(t *testing.T) {
	yaml := `
servers:
  hosts:
    10.0.0.1:
      vars:
        gear_sudo: 5
`
	inv := NewInventory()
	if err := inv.Load(writeInventory(t, yaml)); err == nil {
		t.Fatal("expected an error: gear_sudo must be a username or false")
	}
}

func TestVarUnsetIsNotNilString(t *testing.T) {
	h := NewHost("10.0.0.1")
	if _, ok := h.Var("gear_ssh_user"); ok {
		t.Fatal("expected ok=false for an unset variable")
	}
}

func TestSharedHostGroupPrecedence(t *testing.T) {
	path := writeInventory(t, `
beta:
  vars: {who: beta}
  hosts: {localhost: }
alpha:
  vars: {who: alpha}
  hosts: {localhost: }
`)
	for i := range 100 {
		inv := NewInventory()
		if err := inv.Load(path); err != nil {
			t.Fatal(err)
		}
		if got := inv.Hosts["localhost"].Variables["who"]; got != "alpha" {
			t.Fatalf("load %d: who = %v, want alpha", i, got)
		}
	}
}

func TestGearSudoRejectsEmptyUsername(t *testing.T) {
	path := writeInventory(t, "targets:\n  vars: {gear_sudo: ''}\n  hosts: [localhost]\n")
	if err := NewInventory().Load(path); err == nil {
		t.Error("Load accepted an empty gear_sudo username")
	}
}

func TestLoadRejectsUnknownHostKey(t *testing.T) {
	for _, body := range []string{
		"web:\n  hosts:\n    web01:\n      varz: {a: 1}\n",
		"web:\n  hosts:\n    - web01: {varz: {a: 1}}\n",
	} {
		err := NewInventory().Load(writeInventory(t, body))
		if err == nil || !strings.Contains(err.Error(), `host "web01": unknown key "varz"`) {
			t.Errorf("Inventory.Load(%q) = %v, want unknown host key error", body, err)
		}
	}
}

func TestHostListedInTwoGroupsKeepsItsSettings(t *testing.T) {
	tests := []struct {
		name string
		doc  string
	}{
		{name: "detailed first", doc: "alpha: {hosts: {web: {vars: {port: 1}, env: {A: a}}}}\nbeta: {hosts: [web]}\n"},
		{name: "detailed last", doc: "alpha: {hosts: [web]}\nbeta: {hosts: {web: {vars: {port: 1}, env: {A: a}}}}\n"},
		{name: "split", doc: "alpha: {hosts: {web: {vars: {port: 1}}}}\nbeta: {hosts: {web: {vars: {port: 2}, env: {A: a}}}}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inv := NewInventory()
			if err := inv.Load(writeInventory(t, tt.doc)); err != nil {
				t.Fatalf("Load: %v", err)
			}
			host := inv.Hosts["web"]
			if host.Variables["port"] != 1 || host.Environment["A"] != "a" {
				t.Errorf("vars = %v, env = %v, want port 1 and A=a", host.Variables, host.Environment)
			}
			for _, group := range []string{"alpha", "beta"} {
				if inv.Groups[group].Hosts["web"] != host {
					t.Errorf("group %s holds a different host value", group)
				}
			}
		})
	}
}

func TestEnvironmentNearestSettingWins(t *testing.T) {
	inv := NewInventory()
	err := inv.Load(writeInventory(t, `
outer:
  env: {HOST: outer, INNER: outer, OUTER: outer}
  inner:
    env: {HOST: inner, INNER: inner}
    hosts: {web: {env: {HOST: web}}}
`))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for key, want := range map[string]string{"HOST": "web", "INNER": "inner", "OUTER": "outer"} {
		if got := inv.Hosts["web"].Environment[key]; got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}
