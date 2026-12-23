// Tests for !set's runtime update path (D25, M1-18): simultaneous
// assignment, CLI precedence, cross-play persistence, conditions and
// check-mode behaviour, all driven through Tasks.Run the same way a real
// playbook would reach it.

package tasks

import (
	"testing"

	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook/state"
)

func TestSetCommitsSimultaneousAssignmentsIntoHostVariables(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")

	ts, err := decodeTasks(t, "- !set\n  vars:\n    cpu_count: '{{ int .cpu.out }}'\n    enabled: true\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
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
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")

	ts, err := decodeTasks(t, "- !set\n  vars:\n    good: ok\n    bad: '{{ .missing }}'\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}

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
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")

	first, err := decodeTasks(t, "- !set\n  vars:\n    greeting: hi\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	if err := first.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run (first play): %v", err)
	}

	// A new play starts with fresh host variables, resolved from the
	// persisted runtime values the same way a real second play would.
	hosts := map[string]*inventory.Host{"localhost": rs.Status.Hosts["localhost"]}
	rs.Status = state.NewRunStatus(hosts, inventory.PlayVars{}, rs.Runtime)

	if got := rs.Status.HostVariables["localhost"]["greeting"]; got != "hi" {
		t.Fatalf("greeting = %#v, want %q to persist into the next play", got, "hi")
	}
}

func TestSetCLIExtraVarsPrecedenceOverridesTheAssignment(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")
	hosts := map[string]*inventory.Host{"localhost": rs.Status.Hosts["localhost"]}
	extra := inventory.PlayVars{Extra: map[string]interface{}{"greeting": "cli-wins"}}
	rs.Status = state.NewRunStatus(hosts, extra, rs.Runtime)

	ts, err := decodeTasks(t, "- !set\n  vars:\n    greeting: hi\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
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
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")

	ts, err := decodeTasks(t, "- !set\n  with:\n    condition: \"false\"\n  vars:\n    greeting: hi\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if _, ok := rs.Status.HostVariables["localhost"]["greeting"]; ok {
		t.Fatal("greeting was assigned despite with.condition: false")
	}
}

func TestSetChecksModeAssignsWithoutDialing(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "unreachable")
	host := rs.Status.Hosts["unreachable"]
	host.Variables["gear_connection"] = "ssh"
	host.Variables["gear_ssh_private_key"] = "/nonexistent"
	rs.ParsedFlags.CheckMode = true

	ts, err := decodeTasks(t, "- !set\n  vars:\n    greeting: hi\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}

	if got := rs.Status.HostVariables["unreachable"]["greeting"]; got != "hi" {
		t.Fatalf("greeting = %#v, want %q even under --check - set never dials", got, "hi")
	}
}

func TestSetFinalAssignmentAndSave(t *testing.T) {
	rs := newTestRunState(t, &collectSink{}, "localhost")
	ts, err := decodeTasks(t, `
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
	if err != nil {
		t.Fatal(err)
	}
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatal(err)
	}
	v := rs.Runtime["localhost"]
	if v["a"] != 2 || v["b"] != 1 || len(v["config"].(map[string]any)) != 1 || v["swap"].(map[string]any)["a"] != 2 || v["rejected"].(map[string]any)["failed"] != true {
		t.Errorf("runtime = %v, want swapped values, replaced config and saved failure", v)
	}
	if v["changed"] != "custom" || v["result"].(map[string]any)["changed"] != false {
		t.Errorf("runtime = %v, want distinct variable and outcome", v)
	}
}

func TestReservedItemBinding(t *testing.T) {
	for _, doc := range []string{"- !set {vars: {item: 1}}", "- !echo {msg: hi, save: item}"} {
		if _, err := decodeTasks(t, doc); err == nil {
			t.Errorf("decodeTasks(%q) succeeded, want reserved name error", doc)
		}
	}
}
