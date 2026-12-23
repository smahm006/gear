// Tests for !facts' runtime commit path (D20-D21, M1-19): the bare tag,
// partial refresh merging into gear_facts across tasks, saves and
// check-mode reads, all driven through Tasks.Run the same way a real
// playbook would reach it. These run against the real local machine - the
// discovery commands are read-only and loopback-only - so assertions stay
// structural rather than asserting a particular distribution's values.

package tasks

import (
	"github.com/smahm006/gear/internal/tasks/modules"
	"testing"
)

func TestFactsBareTagDecodesAsEveryField(t *testing.T) {
	ts, err := decodeTasks(t, "- !facts\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	facts, ok := ts[0].Module.(*modules.Facts)
	if !ok {
		t.Fatalf("Module = %#v, want *modules.Facts", ts[0].Module)
	}
	if len(facts.Gather) == 0 {
		t.Fatal("Gather is empty, want every supported field")
	}
}

func TestFactsCommitsIntoGearFactsDictionary(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")

	ts, err := decodeTasks(t, "- !facts\n  gather: hostname\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}

	facts, ok := rs.Status.HostVariables["localhost"]["gear_facts"].(map[string]interface{})
	if !ok {
		t.Fatalf("gear_facts = %#v, want a map", rs.Status.HostVariables["localhost"]["gear_facts"])
	}
	if _, ok := facts["hostname"]; !ok {
		t.Fatalf("gear_facts = %v, want a hostname field", facts)
	}
}

func TestFactsPartialRefreshAcrossTasksRetainsEarlierFields(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")

	ts, err := decodeTasks(t, "- !facts\n  gather: hostname\n- !facts\n  gather: arch\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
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

func TestFactsUnchangedByDefaultAndCheckMode(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")
	rs.ParsedFlags.CheckMode = true

	ts, err := decodeTasks(t, "- !facts\n  gather: hostname\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run under --check: %v", err)
	}

	facts, ok := rs.Status.HostVariables["localhost"]["gear_facts"].(map[string]interface{})
	if !ok {
		t.Fatalf("gear_facts = %#v, want a map even under --check", rs.Status.HostVariables["localhost"]["gear_facts"])
	}
	if _, ok := facts["hostname"]; !ok {
		t.Fatalf("gear_facts = %v, want hostname read even under --check - facts is read-only", facts)
	}
}
