package tasks

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/smahm006/gear/internal/tasks/modules"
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
	stubDiscovery(t)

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
	stubDiscovery(t)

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
	stubDiscovery(t)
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
	rs := newTestRunState(t, &collectSink{}, "localhost")
	ts, err := decodeTasks(t, `
- !facts {gather: hostname, save: first}
- !facts {gather: arch, with: {condition: "false"}, save: skipped}
- !facts {gather: arch, report: {failed: true}, and: {errors: ignore}, save: rejected}
`)
	if err != nil {
		t.Fatal(err)
	}
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatal(err)
	}
	v := rs.Runtime["localhost"]
	facts, _ := v["gear_facts"].(map[string]any)
	if len(facts) != 1 || facts["hostname"] != "web01" || v["first"].(map[string]any)["hostname"] != "web01" || v["skipped"].(map[string]any)["skipped"] != true || v["rejected"].(map[string]any)["failed"] != true {
		t.Errorf("runtime = %v, want only the successful discovery committed and all results saved", v)
	}
}
