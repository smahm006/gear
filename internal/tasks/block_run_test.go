// End-to-end tests for !block (D8-D9, D16) driven through Tasks.Run,
// proving the YAML surface, scope inheritance and engine scheduling
// described in block_test.go and engine's own block_test.go actually
// compose correctly through the real load -> steps -> Run path.

package tasks

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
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

func TestBlockExecutionBoundaries(t *testing.T) {
	for _, order := range []engine.Strategy{engine.TaskOrder, engine.HostOrder} {
		for _, tc := range []struct {
			name, doc string
			failed    bool
			counts    events.HostCounts
		}{
			{name: "outer item restored", counts: events.HostCounts{OK: 6}, doc: `
- !block
  with: {items: [{values: [a, b]}, {values: [c, d]}]}
  tasks:
    - !echo
      msg: "{{ .item }}"
      with: {items: item.values}
    - !echo
      msg: "{{ len .item.values }}"
`},
			{name: "looped block counts only leaves", counts: events.HostCounts{OK: 2}, doc: `
- !block
  with: {items: [a,b]}
  tasks:
    - !echo {msg: ok}
`},
			{name: "only direct children contribute", counts: events.HostCounts{OK: 3}, doc: `
- !block
  save: group
  tasks:
    - !block
      save: inner
      with: {items: [one]}
      tasks:
        - !echo {msg: ok, save: leaf}
    - !echo
      msg: ok
      with: {items: [one]}
- !assert
  that: eq (len .group.results) 1
`},
			{name: "report drops host", failed: true, counts: events.HostCounts{OK: 1}, doc: `
- !block
  report: {failed: true}
  tasks:
    - !echo {msg: ok}
- !echo {msg: unreachable}
`},
			{name: "ignored report resumes", counts: events.HostCounts{OK: 2}, doc: `
- !block
  and: {errors: ignore}
  report: {failed: true}
  tasks:
    - !echo {msg: ok}
- !echo {msg: resumed}
`},
			{name: "report clears propagated failure", counts: events.HostCounts{Failed: 1, OK: 1}, doc: `
- !block
  report: {failed: false}
  tasks:
    - !fail
- !echo {msg: resumed}
`},
			{name: "handler reads trigger save", counts: events.HostCounts{Changed: 1, OK: 1}, doc: `
- !block
  save: group
  and: {notify: updated}
  tasks:
    - !echo {msg: ok, report: {changed: true}}
`},
			{name: "child handler failure reaches block policy", counts: events.HostCounts{Changed: 1, Failed: 1, OK: 1}, doc: `
- !block
  save: batch
  and: {errors: ignore}
  tasks:
    - !echo
      msg: changed
      report: {changed: true}
      save: change
      and: {notify: broken}
    - !fail {name: unreachable}
- !assert
  all: [.batch.failed, .batch.results.change.changed, not .batch.results.change.failed]
`},
			{name: "failed block handler stops host", failed: true, counts: events.HostCounts{Changed: 1, Failed: 1}, doc: `
- !block
  and: {notify: broken}
  tasks:
    - !echo {msg: ok, report: {changed: true}}
- !echo {msg: unreachable}
`},
		} {
			t.Run(order.String()+"/"+tc.name, func(t *testing.T) {
				sink := &collectSink{}
				rs := newTestRunState(t, sink, "solo")
				rs.Status.PlayExecutionOrder = order
				rs.ParsedFlags.Forks = 1
				handlers := mustDecodeTasks(t, `
- !assert {that: .group.changed, with: {subscribe: updated}}
- !fail {with: {subscribe: broken}}
`).Scoped("", nil, nil, nil, nil)
				ts := mustDecodeTasks(t, tc.doc).Scoped("", nil, nil, nil, handlers)
				err := ts.Run(t.Context(), rs)
				rs.Stop()
				if (err != nil) != tc.failed {
					t.Errorf("Run() = %v, want failure %v", err, tc.failed)
				}
				var got events.HostCounts
				for _, event := range sink.events() {
					if summary, ok := event.(events.Summary); ok {
						got = summary.Counts["solo"]
					}
				}
				if got != tc.counts {
					t.Errorf("counts = %+v, want %+v", got, tc.counts)
				}
			})
		}
	}
}

func TestBlockReportFailureIsVisibleAndObeysItsOwnPolicy(t *testing.T) {
	tests := []struct {
		name        string
		modifiers   string
		child       string
		wantIgnored bool
	}{
		{name: "healthy child", child: "!echo {msg: hi}"},
		{name: "ignored child failure", child: "!fail {and: {errors: ignore}}"},
		{name: "ignored by the block", modifiers: "  and: {errors: ignore}\n", child: "!echo {msg: hi}", wantIgnored: true},
		{name: "looped block", modifiers: "  with: {items: [1]}\n", child: "!echo {msg: hi}"},
	}
	for _, tt := range tests {
		for _, order := range []engine.Strategy{engine.TaskOrder, engine.HostOrder} {
			t.Run(tt.name+"/"+order.String(), func(t *testing.T) {
				sink := &collectSink{}
				rs := newTestRunState(t, sink, "localhost")
				rs.Status.PlayExecutionOrder = order
				ts := mustDecodeTasks(t, "- !block\n  name: outer\n  save: b\n  report: {failed: \"true\"}\n"+tt.modifiers+"  tasks: ["+tt.child+"]\n")

				err := ts.Run(t.Context(), rs)
				rs.Stop()

				if survived := err == nil; survived != tt.wantIgnored {
					t.Errorf("Run error = %v, want host kept = %v", err, tt.wantIgnored)
				}
				var reported []events.TaskFailed
				for _, ev := range sink.events() {
					if failed, ok := ev.(events.TaskFailed); ok && failed.Task == "outer" {
						reported = append(reported, failed)
					}
				}
				if len(reported) != 1 || !reported[0].Diagnostic || reported[0].Ignored != tt.wantIgnored {
					t.Errorf("block failures = %+v, want one diagnostic with Ignored = %v", reported, tt.wantIgnored)
				}
			})
		}
	}
}

func TestAggregatesCarryCheckModeOnlyForPreviews(t *testing.T) {
	rs := newTestRunState(t, &collectSink{}, "localhost")
	rs.ParsedFlags.CheckMode = true
	ts := mustDecodeTasks(t, `
- !shell {cmd: "true", with: {items: [1]}, save: loop}
- !block {save: block, tasks: [!shell {cmd: "true"}]}
- !shell {cmd: "true", with: {items: []}, save: empty}
- !block {save: bypassed, with: {condition: "false"}, tasks: [!shell {cmd: "true"}]}
- !echo {msg: hi, with: {items: [1]}, save: passive}
`)
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	for name, want := range map[string]any{"loop": true, "block": true, "empty": true, "bypassed": true, "passive": nil} {
		if got := rs.Status.HostVariables["localhost"][name].(map[string]any)["check_mode"]; got != want {
			t.Errorf("%s.check_mode = %v, want %v", name, got, want)
		}
	}
}
