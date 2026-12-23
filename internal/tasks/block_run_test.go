// End-to-end tests for !block (D8-D9, D16) driven through Tasks.Run,
// proving the YAML surface, scope inheritance and engine scheduling
// described in block_test.go and engine's own block_test.go actually
// compose correctly through the real load -> steps -> Run path.

package tasks

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBlockSavesAggregateResultsKeyedByChildSaveName(t *testing.T) {
	rs := newTestRunState(t, &collectSink{}, "localhost")
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  save: configuration
  tasks:
    - !echo
      name: a
      msg: hi
      save: main_config
    - !echo
      name: b
      msg: bye
`)
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	config, ok := rs.Status.HostVariables["localhost"]["configuration"].(map[string]any)
	if !ok {
		t.Fatalf("configuration = %#v, want a saved map", rs.Status.HostVariables["localhost"]["configuration"])
	}
	if config["changed"] != false {
		t.Errorf("configuration.changed = %v, want false - echo never changes", config["changed"])
	}
	results, ok := config["results"].(map[string]any)
	if !ok {
		t.Fatalf("configuration.results = %#v, want a map", config["results"])
	}
	if _, ok := results["main_config"]; !ok {
		t.Errorf("configuration.results = %v, want \"main_config\" present", results)
	}
	if len(results) != 1 {
		t.Errorf("configuration.results = %v, want exactly one entry - b has no save name", results)
	}
	if _, ok := rs.Status.HostVariables["localhost"]["main_config"]; !ok {
		t.Error("main_config should also be saved independently on the host, outside the block's own aggregate")
	}
}

func TestBlockConditionFalseSkipsEveryChild(t *testing.T) {
	rs := newTestRunState(t, &collectSink{}, "localhost")
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  save: configuration
  with:
    condition: "false"
  tasks:
    - !echo
      msg: hi
      save: never
`)
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if _, ok := rs.Status.HostVariables["localhost"]["never"]; ok {
		t.Error("a child must never run when the block's own condition is false")
	}
	config, ok := rs.Status.HostVariables["localhost"]["configuration"].(map[string]any)
	if !ok || config["skipped"] != true {
		t.Fatalf("configuration = %#v, want a skipped aggregate", rs.Status.HostVariables["localhost"]["configuration"])
	}
}

func TestBlockSudoInheritsToChildrenWithNoSudoOfTheirOwn(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sudo"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	rs := newTestRunState(t, &collectSink{}, "localhost")
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  with:
    sudo: root
  tasks:
    - !shell
      name: inner
      cmd: printf plain
      save: result
`).Scoped("", nil, nil, nil, nil)
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	result, _ := rs.Status.HostVariables["localhost"]["result"].(map[string]any)
	want := "-u\nroot\n/usr/bin/env\nsh\n-c\n/usr/bin/env sh -c 'printf plain'\n"
	if got := result["out"]; got != want {
		t.Errorf("shell output = %q, want %q - the child must inherit the block's own sudo", got, want)
	}
}

func TestBlockChildSudoOverridesTheBlocksOwn(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sudo"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	rs := newTestRunState(t, &collectSink{}, "localhost")
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  with:
    sudo: root
  tasks:
    - !shell
      name: inner
      cmd: printf plain
      save: result
      with:
        sudo: carol
`)
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	result, _ := rs.Status.HostVariables["localhost"]["result"].(map[string]any)
	want := "-u\ncarol\n/usr/bin/env\nsh\n-c\n/usr/bin/env sh -c 'printf plain'\n"
	if got := result["out"]; got != want {
		t.Errorf("shell output = %q, want %q - an explicit task sudo must win over the block's", got, want)
	}
}

func TestBlockUnhandledFailureDropsHostAndStopsSiblings(t *testing.T) {
	rs := newTestRunState(t, &collectSink{}, "localhost")
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  tasks:
    - !fail
      msg: boom
    - !echo
      msg: hi
      save: sibling
- !echo
  msg: after
  save: after
`)
	err := ts.Run(t.Context(), rs)
	if err == nil {
		t.Fatal("Run: want an error - the only host failed inside the block")
	}
	if _, ok := rs.Status.HostVariables["localhost"]["sibling"]; ok {
		t.Error("sibling must not run after an unhandled failure in the same block")
	}
	if _, ok := rs.Status.HostVariables["localhost"]["after"]; ok {
		t.Error("the task after the block must not run once the host is dropped")
	}
}

func TestBlockOwnIgnoreResumesOutsideTheBlock(t *testing.T) {
	rs := newTestRunState(t, &collectSink{}, "localhost")
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  and:
    errors: ignore
  tasks:
    - !fail
      msg: boom
    - !echo
      msg: hi
      save: sibling
- !echo
  msg: after
  save: after
`)
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v - the block's own and.errors: ignore must let the host continue", err)
	}
	if _, ok := rs.Status.HostVariables["localhost"]["sibling"]; ok {
		t.Error("sibling must still not run - the unhandled failure stops remaining children of the same block")
	}
	if _, ok := rs.Status.HostVariables["localhost"]["after"]; !ok {
		t.Error("the task after the block must run once the block's own and.errors: ignore resumes it")
	}
}

func TestBlockChildOwnIgnoreContinuesWithinTheBlock(t *testing.T) {
	rs := newTestRunState(t, &collectSink{}, "localhost")
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  save: configuration
  tasks:
    - !fail
      msg: boom
      save: failing
      and:
        errors: ignore
    - !echo
      msg: hi
      save: sibling
`)
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v - an individually ignored child must never propagate to the block", err)
	}
	if _, ok := rs.Status.HostVariables["localhost"]["sibling"]; !ok {
		t.Error("sibling must run - the failing child's own and.errors: ignore never stops the block")
	}
	config, _ := rs.Status.HostVariables["localhost"]["configuration"].(map[string]any)
	if config["failed"] != true {
		t.Errorf("configuration.failed = %v, want true - the ignored failure still contributes to the aggregate", config["failed"])
	}
}

func TestBlockRespectsCheckMode(t *testing.T) {
	rs := newTestRunState(t, &collectSink{}, "localhost")
	rs.ParsedFlags.CheckMode = true
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  save: configuration
  tasks:
    - !shell
      name: inner
      cmd: echo should-not-run
      save: result
`)
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	result, _ := rs.Status.HostVariables["localhost"]["result"].(map[string]any)
	if result["check_mode"] != true {
		t.Errorf("result.check_mode = %v, want true - the child must still respect --check", result["check_mode"])
	}
}
