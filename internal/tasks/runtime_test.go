package tasks

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/variables"
)

func TestSetCommitsSimultaneousAssignmentsIntoHostVariables(t *testing.T) {
	rs := newTestRunState(t, &eventSinkSpy{}, "localhost")

	ts := mustDecodeTasks(t, "- !set\n  vars:\n    cpu_count: '{{ int .cpu.out }}'\n    enabled: true\n")
	rs.Status.HostVariables["localhost"]["cpu"] = map[string]interface{}{"out": "4"}

	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if got := rs.Status.HostVariables["localhost"]["cpu_count"]; got != int64(4) {
		t.Fatalf("cpu_count = %#v, want int64(4)", got)
	}
	if got := rs.Status.HostVariables["localhost"]["enabled"]; got != true {
		t.Fatalf("enabled = %#v, want true", got)
	}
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

func TestSetCLIExtraVarsPrecedenceOverridesTheAssignment(t *testing.T) {
	rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
	hosts := map[string]*inventory.Host{"localhost": rs.Status.Hosts["localhost"]}
	extra := variables.Sources{Extra: map[string]interface{}{"greeting": "cli-wins"}}
	rs.Status = state.NewRunStatus(hosts, extra, rs.Runtime)

	ts := mustDecodeTasks(t, "- !set\n  vars:\n    greeting: hi\n")
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if got := rs.Status.HostVariables["localhost"]["greeting"]; got != "cli-wins" {
		t.Fatalf("greeting = %#v, want the CLI extra-var to keep masking the save", got)
	}
	if got := rs.Runtime["localhost"]["greeting"]; got != "hi" {
		t.Fatalf("Runtime[greeting] = %#v, want the assignment itself to persist independently", got)
	}
}

func TestSetConditionFalseSkipsAssignment(t *testing.T) {
	rs := newTestRunState(t, &eventSinkSpy{}, "localhost")

	ts := mustDecodeTasks(t, "- !set\n  with:\n    condition: \"false\"\n  vars:\n    greeting: hi\n")
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if _, ok := rs.Status.HostVariables["localhost"]["greeting"]; ok {
		t.Fatal("greeting was assigned despite with.condition: false")
	}
}

func TestSetFinalAssignmentAndSave(t *testing.T) {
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
	if err := ts.Run(t.Context(), rs); err != nil {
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
	if len(config) != 1 || config["new"] != true {
		t.Errorf("config = %v, want only new=true", config)
	}
	if rejected["failed"] != true {
		t.Errorf("rejected = %v, want saved failure", rejected)
	}
	if v["changed"] != "custom" || result["changed"] != false {
		t.Errorf("runtime = %v, want distinct variable and outcome", v)
	}
}

func TestFactsPartialRefreshAcrossTasksRetainsEarlierFields(t *testing.T) {
	rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
	stubDiscovery(t)

	ts := mustDecodeTasks(t, "- !facts\n  gather: hostname\n- !facts\n  gather: arch\n")
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}

	facts := rs.Status.HostVariables["localhost"]["gear_facts"].(map[string]interface{})
	if _, ok := facts["hostname"]; !ok {
		t.Fatalf("gear_facts = %v, want hostname retained from the first task", facts)
	}
	if _, ok := facts["arch"]; !ok {
		t.Fatalf("gear_facts = %v, want arch from the second task", facts)
	}
}

// stubDiscovery keeps L1 independent of the controller's hostname and kernel.
func stubDiscovery(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for name, output := range map[string]string{"hostname": "web01", "uname": "Linux 6.1 x86_64"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\necho '"+output+"'\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
}

func TestFactsOnlyCommitSuccessfulReads(t *testing.T) {
	stubDiscovery(t)
	rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
	ts := mustDecodeTasks(t, `
- !facts {gather: hostname, save: first}
- !facts {gather: arch, with: {condition: "false"}, save: skipped}
- !facts {gather: arch, report: {failed: true}, and: {errors: ignore}, save: rejected}
`)
	if err := ts.Run(t.Context(), rs); err != nil {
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
	if first["hostname"] != "web01" || skipped["skipped"] != true || rejected["failed"] != true {
		t.Errorf("runtime = %v, want successful, skipped and failed saves", v)
	}
}
