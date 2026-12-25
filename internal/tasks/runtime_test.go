package tasks

import (
	"testing"

	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/variables"
)

func TestSetRegistration(t *testing.T) {
	t.Run("extra variables mask", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		hosts := map[string]*inventory.Host{"localhost": rs.Status.Hosts["localhost"]}
		extra := variables.Sources{Extra: map[string]any{"greeting": "cli-wins"}}
		rs.Status = state.NewRunStatus(hosts, extra, rs.Runtime)
		ts := mustDecodeTasks(t, "- !set\n  vars:\n    greeting: hi\n")

		err := ts.Run(t.Context(), rs)

		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if got := rs.Status.HostVariables["localhost"]["greeting"]; got != "cli-wins" {
			t.Fatalf("greeting = %#v, want the CLI extra-var to keep masking the save", got)
		}
		if got := rs.Runtime["localhost"]["greeting"]; got != "hi" {
			t.Fatalf("Runtime[greeting] = %#v, want the assignment itself to persist independently", got)
		}
	})

	t.Run("swaps and saves", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		ts := mustDecodeTasks(t, `
- !set
  vars: {a: 1, b: 2, config: {old: true}}
- !set
  vars: {a: "{{ .b }}", b: "{{ .a }}", config: {new: true}}
  save: swap
- !set
  vars: {a: 3}
  report: {failed: true}
  and: {errors: ignore}
  save: rejected
- !set
  vars: {changed: custom}
  save: result
`)

		err := ts.Run(t.Context(), rs)

		if err != nil {
			t.Fatal(err)
		}
		v := rs.Runtime["localhost"]
		config, _ := v["config"].(map[string]any)
		swap, _ := v["swap"].(map[string]any)
		rejected, _ := v["rejected"].(map[string]any)
		result, _ := v["result"].(map[string]any)
		if v["a"] != 2 || v["b"] != 1 || swap["a"] != 2 || swap["b"] != 1 {
			t.Errorf("runtime = %v, want swapped values in host and save", v)
		}
		if host := rs.Status.HostVariables["localhost"]; host["a"] != 2 || host["b"] != 1 {
			t.Errorf("host variables = %v, want swapped values", host)
		}
		if len(config) != 1 || config["new"] != true {
			t.Errorf("config = %v, want only new=true", config)
		}
		if host, _ := rs.Status.HostVariables["localhost"]["config"].(map[string]any); len(host) != 1 || host["new"] != true {
			t.Errorf("host config = %v, want only new=true", host)
		}
		if rejected["failed"] != true {
			t.Errorf("rejected = %v, want saved failure", rejected)
		}
		if v["changed"] != "custom" || result["changed"] != false {
			t.Errorf("runtime = %v, want distinct variable and outcome", v)
		}
	})
}

func TestFactsRegistration(t *testing.T) {
	t.Run("commits successful reads", func(t *testing.T) {
		stubDiscovery(t)
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		ts := mustDecodeTasks(t, `
- !facts {gather: hostname, save: first}
- !facts {gather: arch, with: {condition: "false"}, save: skipped}
- !facts {gather: arch, report: {failed: true}, and: {errors: ignore}, save: rejected}
`)
		more := mustDecodeTasks(t, "- !facts {gather: arch}")

		err := ts.Run(t.Context(), rs)

		if err != nil {
			t.Fatal(err)
		}
		v := rs.Runtime["localhost"]
		facts, _ := v["gear_facts"].(map[string]any)
		if len(facts) != 1 || facts["hostname"] != "web01" {
			t.Errorf("facts = %v, want only the original hostname", facts)
		}
		first, _ := v["first"].(map[string]any)
		skipped, _ := v["skipped"].(map[string]any)
		rejected, _ := v["rejected"].(map[string]any)
		if first["hostname"] != "web01" || first["changed"] != false || skipped["skipped"] != true || rejected["failed"] != true {
			t.Errorf("runtime = %v, want successful, skipped and failed saves", v)
		}
		if err := more.Run(t.Context(), rs); err != nil {
			t.Fatal(err)
		}
		facts, _ = rs.Status.HostVariables["localhost"]["gear_facts"].(map[string]any)
		if facts["hostname"] != "web01" || facts["arch"] == nil {
			t.Errorf("facts = %v, want hostname retained beside arch", facts)
		}
	})

	t.Run("check mode", func(t *testing.T) {
		stubDiscovery(t)
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		rs.ParsedFlags.CheckMode = true
		ts := mustDecodeTasks(t, "- !facts {gather: hostname, save: result}")

		err := ts.Run(t.Context(), rs)

		if err != nil {
			t.Fatal(err)
		}
		vars := rs.Status.HostVariables["localhost"]
		facts, _ := vars["gear_facts"].(map[string]any)
		result, _ := vars["result"].(map[string]any)
		if facts["hostname"] != "web01" || result["hostname"] != "web01" || result["changed"] != false {
			t.Errorf("facts = %v, result = %v, want unchanged discovery of web01", facts, result)
		}
	})
}

func TestSetBadAssignmentLeavesHostVariablesUntouched(t *testing.T) {
	rs := newTestRunState(t, &eventSinkSpy{}, "localhost")

	ts := mustDecodeTasks(t, "- !set\n  vars:\n    good: ok\n    bad: '{{ .missing }}'\n")

	if err := ts.Run(t.Context(), rs); err == nil {
		t.Fatal("Run: want an error - bad evaluates against an undefined reference")
	}
	if _, ok := rs.Status.HostVariables["localhost"]["good"]; ok {
		t.Fatal("good was committed despite bad failing in the same !set")
	}
	if _, ok := rs.Runtime["localhost"]["good"]; ok {
		t.Fatal("good leaked into Runtime despite bad failing in the same !set")
	}
}

func TestSetCrossPlayPersistence(t *testing.T) {
	rs := newTestRunState(t, &eventSinkSpy{}, "localhost")

	first := mustDecodeTasks(t, "- !set\n  vars:\n    greeting: hi\n")
	if err := first.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run (first play): %v", err)
	}

	// A new play starts with fresh host variables, resolved from the
	// persisted runtime values the same way a real second play would.
	hosts := map[string]*inventory.Host{"localhost": rs.Status.Hosts["localhost"]}
	rs.Status = state.NewRunStatus(hosts, variables.Sources{}, rs.Runtime)

	if got := rs.Status.HostVariables["localhost"]["greeting"]; got != "hi" {
		t.Fatalf("greeting = %#v, want %q to persist into the next play", got, "hi")
	}
}
