package inventory

import (
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/variables"
)

func TestLoadHosts(t *testing.T) {
	t.Run("accepted forms", func(t *testing.T) {
		path := writeInventory(t, `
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
bare:
  hosts:
    10.0.0.5:
unquoted:
  hosts: 10.1
quoted:
  hosts: "10.1"
`)
		inv := NewInventory()

		err := inv.Load(path)

		if err != nil {
			t.Fatalf("Inventory.Load: %v", err)
		}
		names := []string{"10.0.0.1", "10.0.0.2", "10.0.0.3", "10.0.0.4", "10.0.0.5", "10.1"}
		for _, name := range names {
			if _, ok := inv.LookupHost(name); !ok {
				t.Fatalf("expected host %q to be loaded", name)
			}
		}
		if len(inv.Hosts) != len(names) {
			t.Errorf("hosts = %v, want only %v", inv.Hosts, names)
		}
		if got := inv.Hosts["10.0.0.4"].Variables["role"]; got != "cache" {
			t.Errorf("host 10.0.0.4: Variables[role] = %v, want %q", got, "cache")
		}
	})

	t.Run("shared host", func(t *testing.T) {
		path := writeInventory(t, "alpha: {hosts: {web: {vars: {port: 1}}}}\nbeta: {hosts: {web: {vars: {port: 2, user: deploy}, env: {A: a}}}}\n")
		inv := NewInventory()

		err := inv.Load(path)

		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		host := inv.Hosts["web"]
		if host.Variables["port"] != 1 || host.Variables["user"] != "deploy" || host.Environment["A"] != "a" {
			t.Errorf("vars = %v, env = %v, want port 1, user deploy and A=a", host.Variables, host.Environment)
		}
		for _, group := range []string{"alpha", "beta"} {
			if inv.Groups[group].Hosts["web"] != host {
				t.Errorf("group %s holds a different host value", group)
			}
		}
	})
}

func TestInheritance(t *testing.T) {
	t.Run("nearest setting", func(t *testing.T) {
		path := writeInventory(t, `
outer:
  vars: {tier: outer}
  env: {HOST: outer, INNER: outer, OUTER: outer}
  inner:
    vars: {tier: inner}
    env: {HOST: inner, INNER: inner}
    hosts: {web: {env: {HOST: web}}}
`)
		inv := NewInventory()

		err := inv.Load(path)

		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if got := inv.Hosts["web"].Variables["tier"]; got != "inner" {
			t.Errorf("Variables[tier] = %v, want %q (nearest group should win)", got, "inner")
		}
		for key, want := range map[string]string{"HOST": "web", "INNER": "inner", "OUTER": "outer"} {
			if got := inv.Hosts["web"].Environment[key]; got != want {
				t.Errorf("%s = %q, want %q", key, got, want)
			}
		}
	})

	t.Run("duplicate warning", func(t *testing.T) {
		path := writeInventory(t, `
servers:
  vars:
    shared: group-value
  hosts:
    10.0.0.1:
      vars:
        shared: host-value
`)
		inv := NewInventory()

		err := inv.Load(path)

		if err != nil {
			t.Fatalf("Inventory.Load: %v", err)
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
		if got := inv.Hosts["10.0.0.1"].Variables["shared"]; got != "host-value" {
			t.Errorf("Variables[shared] = %v, want %q", got, "host-value")
		}
	})

	t.Run("sibling groups", func(t *testing.T) {
		path := writeInventory(t, `
beta:
  vars: {who: beta}
  hosts: {localhost: }
alpha:
  vars: {who: alpha}
  hosts: {localhost: }
`)

		// Repeated loads so that map iteration order cannot pass by chance.
		for i := range 100 {
			inv := NewInventory()
			if err := inv.Load(path); err != nil {
				t.Fatal(err)
			}
			if got := inv.Hosts["localhost"].Variables["who"]; got != "alpha" {
				t.Fatalf("load %d: who = %v, want alpha", i, got)
			}
		}
	})
}

func TestHostSettings(t *testing.T) {
	t.Run("transport", func(t *testing.T) {
		path := writeInventory(t, `
plain:
  hosts: 10.0.0.1
named:
  hosts: localhost
explicit:
  hosts:
    10.0.0.2:
      vars:
        gear_connection: local
`)
		inv := NewInventory()

		err := inv.Load(path)

		if err != nil {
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
	})

	t.Run("ssh timeout", func(t *testing.T) {
		path := writeInventory(t, `
servers:
  vars: {gear_ssh_timeout: 30}
  hosts:
    inherited:
    overridden:
      vars:
        gear_ssh_timeout: 60
`)
		inv := NewInventory()

		err := inv.Load(path)

		if err != nil {
			t.Fatalf("Inventory.Load: %v", err)
		}
		for name, want := range map[string]int{"inherited": 30, "overridden": 60} {
			host, _ := inv.LookupHost(name)
			if got, _ := host.Var("gear_ssh_timeout"); got != want {
				t.Errorf("%s gear_ssh_timeout = %v, want %d", name, got, want)
			}
		}
	})

	t.Run("sudo", func(t *testing.T) {
		path := writeInventory(t, `
servers:
  hosts:
    deploy-user:
      vars:
        gear_sudo: deploy
    disabled:
      vars:
        gear_sudo: false
    unset:
`)
		inv := NewInventory()

		err := inv.Load(path)

		if err != nil {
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
		unset, _ := inv.LookupHost("unset")
		if got, ok := unset.Var("gear_sudo"); ok {
			t.Errorf("gear_sudo = %v on a bare host, want unset", got)
		}
	})
}

func TestLoadRejectsInvalidSettings(t *testing.T) {
	for _, tc := range []struct {
		name string
		doc  string
		want string
	}{
		{name: "invalid connection", doc: "servers: {hosts: {10.0.0.1: {vars: {gear_connection: docker}}}}\n"},
		// true names no user to escalate to.
		{name: "sudo true", doc: "servers: {hosts: {10.0.0.1: {vars: {gear_sudo: true}}}}\n"},
		{name: "sudo not a username", doc: "servers: {hosts: {10.0.0.1: {vars: {gear_sudo: 5}}}}\n"},
		{name: "sudo empty username", doc: "targets:\n  vars: {gear_sudo: ''}\n  hosts: [localhost]\n"},
		{name: "timeout zero", doc: "servers: {hosts: {10.0.0.1: {vars: {gear_ssh_timeout: 0}}}}\n", want: "gear_ssh_timeout"},
		{name: "timeout negative", doc: "servers: {hosts: {10.0.0.1: {vars: {gear_ssh_timeout: -1}}}}\n", want: "gear_ssh_timeout"},
		{name: "timeout fraction", doc: "servers: {hosts: {10.0.0.1: {vars: {gear_ssh_timeout: 1.5}}}}\n", want: "gear_ssh_timeout"},
		{name: "timeout string", doc: "servers: {hosts: {10.0.0.1: {vars: {gear_ssh_timeout: '30'}}}}\n", want: "gear_ssh_timeout"},
		{name: "timeout overflow", doc: "servers: {hosts: {10.0.0.1: {vars: {gear_ssh_timeout: 9223372037}}}}\n", want: "gear_ssh_timeout"},
		// Only strings can be masked, so a number would appear in output.
		{name: "password number", doc: "servers: {hosts: {10.0.0.1: {vars: {gear_ssh_password: 4455667}}}}\n", want: "gear_ssh_password must be a quoted string"},
		{name: "unknown key in host mapping", doc: "web:\n  hosts:\n    web01:\n      varz: {a: 1}\n", want: `host "web01": unknown key`},
		{name: "unknown key in host list", doc: "web:\n  hosts:\n    - web01: {varz: {a: 1}}\n", want: `host "web01": unknown key`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeInventory(t, tc.doc)

			err := NewInventory().Load(path)

			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Inventory.Load(%q) = %v, want an error containing %q", tc.doc, err, tc.want)
			}
		})
	}
}

func TestVariablePrecedence(t *testing.T) {
	path := writeInventory(t, `
servers:
  vars:
    x: group-value
  hosts:
    10.0.0.1:
      vars:
        x: host-value
`)
	inv := NewInventory()
	if err := inv.Load(path); err != nil {
		t.Fatalf("Inventory.Load: %v", err)
	}
	host, ok := inv.LookupHost("10.0.0.1")
	if !ok {
		t.Fatal("expected host 10.0.0.1")
	}
	files := []variables.File{{Values: map[string]interface{}{"x": "vars-files-value"}}}
	play := map[string]interface{}{"x": "play-value"}
	runtime := map[string]interface{}{"x": "runtime-value"}
	extra := map[string]interface{}{"x": "extra-value"}

	for _, tc := range []struct {
		name    string
		sources variables.Sources
		runtime map[string]interface{}
		want    string
	}{
		{name: "host without files", want: "host-value"},
		{name: "extra", sources: variables.Sources{Files: files, Inline: play, Extra: extra}, runtime: runtime, want: "extra-value"},
		{name: "runtime without extra", sources: variables.Sources{Files: files, Inline: play}, runtime: runtime, want: "runtime-value"},
		{name: "play without runtime", sources: variables.Sources{Files: files, Inline: play}, want: "play-value"},
		{name: "file without play", sources: variables.Sources{Files: files}, want: "vars-files-value"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := host.VariableInput()

			resolved := tc.sources.Resolve(input, tc.runtime)

			if got := resolved.Values["x"]; got != tc.want {
				t.Errorf("resolved x = %v, want %q", got, tc.want)
			}
		})
	}

	t.Run("group reset masks defaults", func(t *testing.T) {
		path := writeInventory(t, `
outer:
  vars: {service: {port: 80}}
  inner:
    vars: {service: disabled}
    hosts:
      web:
        vars: {service: {port: 443}}
`)
		inv := NewInventory()
		if err := inv.Load(path); err != nil {
			t.Fatalf("Inventory.Load: %v", err)
		}
		defaults := map[string]any{"service": map[string]any{"timeout": 30}}

		got := (variables.Sources{}).ScopedDefaults(inv.Hosts["web"].VariableInput(), defaults)

		if _, ok := got["service"]; ok {
			t.Errorf("ScopedDefaults = %v, want service defaults removed by the inner group", got)
		}
	})
}
