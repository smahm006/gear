package tasks

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/tasks/modules"
)

func TestBlockExecution(t *testing.T) {
	t.Run("saves direct children", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		ts := mustDecodeTasks(t, `
- !block
  name: outer
  save: configuration
  tasks:
    - !echo {name: a, msg: hi, save: main_config}
    - !echo {name: b, msg: bye}
`)

		err := ts.Run(t.Context(), rs)

		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		vars := rs.Status.HostVariables["localhost"]
		config, ok := vars["configuration"].(map[string]any)
		if !ok {
			t.Fatalf("configuration = %#v, want a saved map", vars["configuration"])
		}
		if config["changed"] != false {
			t.Errorf("configuration.changed = %v, want false - echo never changes", config["changed"])
		}
		results, ok := config["results"].(map[string]any)
		if !ok {
			t.Fatalf("configuration.results = %#v, want a map", config["results"])
		}
		if _, ok := results["main_config"]; !ok || len(results) != 1 {
			t.Errorf("configuration.results = %v, want only \"main_config\", the one child with a save name", results)
		}
		if _, ok := vars["main_config"]; !ok {
			t.Error("main_config is not saved on the host, want it saved outside the aggregate too")
		}
	})

	t.Run("false condition skips every child", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		ts := mustDecodeTasks(t, `
- !block
  name: outer
  save: configuration
  with: {condition: "false"}
  tasks:
    - !echo {msg: hi, save: never}
`)

		err := ts.Run(t.Context(), rs)

		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		vars := rs.Status.HostVariables["localhost"]
		if got, ok := vars["never"]; ok {
			t.Errorf("never = %v, want no result from a child of a skipped block", got)
		}
		config, ok := vars["configuration"].(map[string]any)
		if !ok || config["skipped"] != true {
			t.Errorf("configuration = %#v, want a skipped aggregate", vars["configuration"])
		}
	})

	t.Run("children inherit or override sudo", func(t *testing.T) {
		installSudoSpy(t)
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		ts := mustDecodeTasks(t, `
- !block
  name: outer
  with: {sudo: root}
  tasks:
    - !shell {cmd: printf plain, save: inherited}
    - !shell {cmd: printf plain, save: overridden, with: {sudo: carol}}
`).Scoped("", nil, nil, nil, nil)

		err := ts.Run(t.Context(), rs)

		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		for save, user := range map[string]string{"inherited": "root", "overridden": "carol"} {
			result, _ := rs.Status.HostVariables["localhost"][save].(map[string]any)
			want := "-u\n" + user + "\n/usr/bin/env\nsh\n-c\n/usr/bin/env sh -c 'printf plain'\n"
			if got := result["out"]; got != want {
				t.Errorf("%s.out = %q, want %q", save, got, want)
			}
		}
	})

	t.Run("ignored child keeps the block running", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		ts := mustDecodeTasks(t, `
- !block
  name: outer
  save: configuration
  tasks:
    - !fail {msg: boom, save: failing, and: {errors: ignore}}
    - !echo {msg: hi, save: sibling}
`)

		err := ts.Run(t.Context(), rs)

		if err != nil {
			t.Fatalf("Run: %v, want the ignored child kept from the block", err)
		}
		vars := rs.Status.HostVariables["localhost"]
		if _, ok := vars["sibling"]; !ok {
			t.Error("sibling has no result, want it to run after an ignored failure")
		}
		config, _ := vars["configuration"].(map[string]any)
		if config["failed"] != true {
			t.Errorf("configuration.failed = %v, want true - an ignored failure still counts in the aggregate", config["failed"])
		}
	})

	t.Run("aggregates carry check mode in a preview", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		rs.ParsedFlags.CheckMode = true
		ts := mustDecodeTasks(t, `
- !block {save: block, tasks: [!shell {cmd: "true", save: child}]}
- !block {save: bypassed, with: {condition: "false"}, tasks: [!shell {cmd: "true"}]}
`)

		err := ts.Run(t.Context(), rs)

		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		for name, want := range map[string]any{"block": true, "child": true, "bypassed": true} {
			result, ok := rs.Status.HostVariables["localhost"][name].(map[string]any)
			if !ok {
				t.Errorf("%s = %#v, want a saved map", name, rs.Status.HostVariables["localhost"][name])
				continue
			}
			if got := result["check_mode"]; got != want {
				t.Errorf("%s.check_mode = %v, want %v", name, got, want)
			}
		}
	})
}

func TestBlockOutcomes(t *testing.T) {
	cases := []struct {
		name string
		file string
		// looped blocks take the same path in either order, so they run once.
		looped bool
		// dropped expects the run to fail and lose the host.
		dropped bool
		// reported expects one diagnostic failure from the block named outer,
		// ignored unless the host is dropped.
		reported bool
		counts   events.HostCounts
	}{
		{name: "outer item restored", file: "outer_item_restored", looped: true, counts: events.HostCounts{OK: 6}},
		{name: "looped block counts only leaves", file: "looped_leaf_counts", looped: true, counts: events.HostCounts{OK: 2}},
		{name: "only direct children contribute", file: "direct_children_only", counts: events.HostCounts{OK: 3}},
		{name: "false child condition skips", file: "child_condition_skips", counts: events.HostCounts{Skipped: 1}},
		{name: "report drops host", file: "report_drops_host", dropped: true, reported: true, counts: events.HostCounts{OK: 1}},
		{name: "report reads child assignment", file: "report_reads_assignment", dropped: true, counts: events.HostCounts{OK: 2, Failed: 1}},
		{name: "ignored report resumes", file: "ignored_report_resumes", reported: true, counts: events.HostCounts{OK: 2}},
		{name: "report clears propagated failure", file: "report_clears_failure", counts: events.HostCounts{Failed: 1, OK: 1}},
		{name: "handler reads trigger save", file: "handler_reads_save", counts: events.HostCounts{Changed: 1, OK: 1}},
		{name: "child handler failure reaches block policy", file: "child_handler_failure", counts: events.HostCounts{Changed: 1, Failed: 1, OK: 1}},
		{name: "failed block handler stops host", file: "block_handler_failure", dropped: true, counts: events.HostCounts{Changed: 1, Failed: 1}},
		{name: "ignored child failure", file: "ignored_child_failure", dropped: true, reported: true, counts: events.HostCounts{Failed: 1}},
		{name: "looped block", file: "looped_report_failure", looped: true, dropped: true, reported: true, counts: events.HostCounts{OK: 1}},
	}
	read := func(t *testing.T, file string) string {
		t.Helper()
		doc, err := os.ReadFile(filepath.Join("testdata", "block", "test_block_outcomes", file+".yaml"))
		if err != nil {
			t.Fatal(err)
		}
		return string(doc)
	}
	for _, order := range []engine.Strategy{engine.TaskOrder, engine.HostOrder} {
		for _, tc := range cases {
			if tc.looped && order == engine.HostOrder {
				continue
			}
			t.Run(order.String()+"/"+tc.name, func(t *testing.T) {
				sink := &eventSinkSpy{}
				rs := newTestRunState(t, sink, "solo")
				rs.Status.PlayExecutionOrder = order
				rs.ParsedFlags.Forks = 1
				handlers := mustDecodeTasks(t, read(t, "handlers")).Scoped("", nil, nil, nil, nil)
				ts := mustDecodeTasks(t, read(t, tc.file)).Scoped("", nil, nil, nil, handlers)

				err := ts.Run(t.Context(), rs)
				rs.Stop()

				if (err != nil) != tc.dropped {
					t.Errorf("Run() = %v, want failure %v", err, tc.dropped)
				}
				if _, dropped := rs.Status.FailedHosts["solo"]; dropped != tc.dropped {
					t.Errorf("solo dropped = %v, want %v", dropped, tc.dropped)
				}
				var counts events.HostCounts
				var reported []events.TaskFailed
				for _, event := range sink.events() {
					switch e := event.(type) {
					case events.Summary:
						counts = e.Counts["solo"]
					case events.TaskFailed:
						if e.Task == "outer" {
							reported = append(reported, e)
						}
					}
				}
				if counts != tc.counts {
					t.Errorf("counts = %+v, want %+v", counts, tc.counts)
				}
				if !tc.reported {
					return
				}
				if len(reported) != 1 || !reported[0].Diagnostic || reported[0].Ignored == tc.dropped {
					t.Errorf("block failures = %+v, want one diagnostic with Ignored = %v", reported, !tc.dropped)
				}
			})
		}
	}
}

func TestBlockDecoding(t *testing.T) {
	t.Run("nested tasks with a retried child", func(t *testing.T) {
		ts := mustDecodeTasks(t, `
- !block
  name: outer
  tasks:
    - !shell
      name: inner
      cmd: echo hi
      save: result
      and: {retry: 3, delay: 1}
    - !block
      name: nested
      tasks:
        - !echo {name: deepest, msg: hi}
`)

		if len(ts) != 1 || ts[0].Block == nil {
			t.Fatalf("got %+v, want one block task", ts)
		}
		children := ts[0].Block.Tasks
		if len(children) != 2 {
			t.Fatalf("outer block has %d children, want 2", len(children))
		}
		inner, nested := children[0], children[1]
		if inner.Name != "inner" || inner.Save != "result" {
			t.Errorf("shell child name, save = %q, %q, want inner, result", inner.Name, inner.Save)
		}
		if shell, ok := inner.Module.(*modules.Shell); !ok || shell.Cmd != "echo hi" {
			t.Errorf("shell child module = %#v, want shell echo hi", inner.Module)
		}
		if inner.And == nil || inner.And.Retry != 3 || inner.And.Delay != 1 {
			t.Errorf("shell child and = %+v, want retry 3 and delay 1", inner.And)
		}
		if nested.Block == nil || len(nested.Block.Tasks) != 1 || nested.Block.Tasks[0].Name != "deepest" {
			t.Errorf("nested block = %+v, want one child named deepest", nested.Block)
		}
	})

	t.Run("capture default over mixed modules", func(t *testing.T) {
		ts := mustDecodeTasks(t, `
- !block
  output: {capture: none}
  tasks:
    - !shell {cmd: echo hi}
    - !facts {}
    - !echo {msg: hi}
`)

		err := Validate(ts, false, nil, nil)

		if err != nil {
			t.Errorf("Validate() = %v, want inherited capture ignored by non-shell modules", err)
		}
	})

	t.Run("no tasks", func(t *testing.T) {
		_, err := decodeTasks(t, "- !block {name: outer, tasks: []}\n")

		if err == nil || !strings.Contains(err.Error(), ErrEmptyBlock.Error()) {
			t.Errorf("decodeTasks() = %v, want ErrEmptyBlock", err)
		}
	})

	t.Run("explicit retry", func(t *testing.T) {
		_, err := decodeTasks(t, "- !block {and: {retry: 0}, tasks: [!fail ]}\n")

		if err == nil || !strings.Contains(err.Error(), ErrBlockRetryNotAllowed.Error()) {
			t.Errorf("decodeTasks() = %v, want ErrBlockRetryNotAllowed", err)
		}
	})
}

func TestBlockSaveNames(t *testing.T) {
	t.Run("duplicates allowed outside a saved block", func(t *testing.T) {
		ts := mustDecodeTasks(t, `
- !block
  name: unsaved
  tasks:
    - !echo {msg: a, save: result}
    - !echo {msg: b, save: result}
- !block
  name: first
  save: a
  tasks:
    - !echo {msg: x, save: shared}
- !block
  name: second
  save: b
  tasks:
    - !echo {msg: y, save: shared}
`)

		err := Validate(ts, false, nil, nil)

		if err != nil {
			t.Errorf("Validate() = %v, want nil", err)
		}
	})

	t.Run("nested duplicate rejected", func(t *testing.T) {
		ts := mustDecodeTasks(t, `
- !block
  name: outer
  tasks:
    - !block
      name: inner
      save: nested
      tasks:
        - !echo {msg: a, save: dup}
        - !echo {msg: b, save: dup}
`)

		err := Validate(ts, false, nil, nil)

		var dup *DuplicateBlockSaveError
		if !errors.As(err, &dup) || dup.Save != "dup" {
			t.Errorf("Validate() = %v, want DuplicateBlockSaveError for \"dup\"", err)
		}
	})
}

func TestBlockScope(t *testing.T) {
	t.Run("tags", func(t *testing.T) {
		ts := mustDecodeTasks(t, `
- !block
  name: outer
  with: {tags: [nginx]}
  tasks:
    - !echo {name: child, msg: hi}
    - !block
      name: inner
      with: {tags: [config]}
      tasks:
        - !echo {name: leaf, msg: hi}
- !echo {name: sibling, msg: bye}
`)

		scoped := ts.Scoped("web", nil, []string{"deploy"}, nil, nil)

		child, inner, sibling := scoped[0].Block.Tasks[0], scoped[0].Block.Tasks[1], scoped[1]
		leaf := inner.Block.Tasks[0]
		for _, tc := range []struct {
			task *Task
			tag  string
			want bool
		}{
			{task: child, tag: "nginx", want: true},
			{task: child, tag: "deploy", want: true},
			{task: leaf, tag: "nginx", want: true},
			{task: leaf, tag: "config", want: true},
			{task: sibling, tag: "nginx", want: false},
			{task: sibling, tag: "deploy", want: true},
		} {
			if got := tc.task.hasTag(tc.tag); got != tc.want {
				t.Errorf("%s has tag %s = %v, want %v", tc.task.Name, tc.tag, got, tc.want)
			}
		}
	})

	t.Run("sudo", func(t *testing.T) {
		ts := mustDecodeTasks(t, `
- !block
  name: outer
  with: {sudo: root}
  tasks:
    - !block
      name: inherited
      tasks:
        - !echo {name: leaf, msg: hi}
    - !block
      name: overridden
      with: {sudo: carol}
      tasks:
        - !echo {name: leaf, msg: hi}
    - !block
      name: disabled
      with: {sudo: false}
      tasks:
        - !echo {name: leaf, msg: hi}
`)

		scoped := ts.Scoped("", nil, nil, nil, nil)

		blocks := scoped[0].Block.Tasks
		for i, want := range []string{"root", "carol", ""} {
			leaf := blocks[i].Block.Tasks[0]
			if got := resolveSudo("cli-user", modules.SudoSetting{}, leaf.With, leaf.scope, nil); got != want {
				t.Errorf("sudo user in %s = %q, want %q", blocks[i].Name, got, want)
			}
		}
	})

	t.Run("capture", func(t *testing.T) {
		ts := mustDecodeTasks(t, `
- !block
  output: {capture: 1K}
  tasks:
    - !shell {cmd: inherited}
    - !shell {cmd: own, output: {capture: none}}
    - !block
      output: {capture: full}
      tasks:
        - !block
          output: {}
          tasks:
            - !shell {cmd: nearest block}
- !shell {cmd: sibling}
`)

		scoped := ts.Scoped("", nil, nil, nil, nil)

		outer := scoped[0].Block.Tasks
		for _, tc := range []struct {
			task *Task
			want connection.Capture
		}{
			{task: outer[0], want: connection.Capture{Mode: connection.CaptureBounded, Limit: 1024}},
			{task: outer[1], want: connection.Capture{Mode: connection.CaptureDiscard}},
			{task: outer[2].Block.Tasks[0].Block.Tasks[0], want: connection.Capture{Mode: connection.CaptureComplete}},
			{task: scoped[1], want: connection.Capture{}},
		} {
			if got := tc.task.effectiveCapture(); got != tc.want {
				t.Errorf("capture of %q = %+v, want %+v", tc.task.Module.(*modules.Shell).Cmd, got, tc.want)
			}
		}
	})

	t.Run("sensitivity", func(t *testing.T) {
		ts := mustDecodeTasks(t, `
- !block
  output: {sensitive: true}
  tasks:
    - !block
      output: {sensitive: false}
      tasks:
        - !echo {name: nested, msg: hi, output: {sensitive: false}}
- !echo {name: own, msg: hi, output: {sensitive: true}}
- !echo {name: sibling, msg: hi}
`)

		scoped := ts.Scoped("", nil, nil, nil, nil)

		nested := scoped[0].Block.Tasks[0].Block.Tasks[0]
		for task, want := range map[*Task]bool{nested: true, scoped[1]: true, scoped[2]: false} {
			if got := task.sensitive(); got != want {
				t.Errorf("sensitive of %q = %v, want %v", task.Name, got, want)
			}
		}
	})

	t.Run("delegation", func(t *testing.T) {
		ts := mustDecodeTasks(t, `
- !block
  name: outer
  with: {delegate_to: worker}
  tasks:
    - !echo {name: inherited, msg: hi}
    - !block
      name: inner
      with: {delegate_to: other}
      tasks:
        - !echo {name: overridden, msg: hi}
`)

		scoped := ts.Scoped("", nil, nil, nil, nil)

		inherited := scoped[0].Block.Tasks[0]
		if name, set := inherited.scope.effectiveDelegate(); !set || name != "worker" {
			t.Errorf("inherited delegate = (%q, %v), want (worker, true)", name, set)
		}
		overridden := scoped[0].Block.Tasks[1].Block.Tasks[0]
		if name, set := overridden.scope.effectiveDelegate(); !set || name != "other" {
			t.Errorf("overridden delegate = (%q, %v), want (other, true) from the nearest block", name, set)
		}
	})
}

func TestBlockTagSelection(t *testing.T) {
	t.Run("matching descendant", func(t *testing.T) {
		ts := mustDecodeTasks(t, `
- !block
  name: partial
  tasks:
    - !echo {name: matched, msg: hi, with: {tags: [keep]}}
    - !echo {name: unmatched, msg: hi}
- !block
  name: empty
  tasks:
    - !echo {name: hidden, msg: hi}
- !echo {name: untouched, msg: hi}
`)
		partial, empty, untouched := ts[0], ts[1], ts[2]

		selected, err := ts.Filter("keep")

		if err != nil {
			t.Fatalf("Filter: %v", err)
		}
		if !selected[partial] {
			t.Error("partial is not selected, want it kept for its matching child")
		}
		if got := partial.Block.Tasks; len(got) != 1 || got[0].Name != "matched" {
			t.Errorf("partial children = %v, want only matched", names(got))
		}
		if selected[empty] {
			t.Error("empty is selected, want a block without a match left out")
		}
		if selected[untouched] {
			t.Error("untouched is selected, want an untagged sibling left out")
		}
	})

	t.Run("block tag", func(t *testing.T) {
		ts := mustDecodeTasks(t, `
- !block
  name: outer
  with: {tags: [nginx]}
  tasks:
    - !echo {name: a, msg: hi}
    - !echo {name: b, msg: hi}
`).Scoped("", nil, nil, nil, nil)
		block := ts[0]

		selected, err := ts.Filter("nginx")

		if err != nil {
			t.Fatalf("Filter: %v", err)
		}
		if !selected[block] || len(block.Block.Tasks) != 2 {
			t.Errorf("block selected = %v with children %v, want it selected with both", selected[block], names(block.Block.Tasks))
		}
	})

	t.Run("block without selected children", func(t *testing.T) {
		ts := mustDecodeTasks(t, `
- !block
  tasks:
    - !echo {msg: hidden, with: {tags: [hidden]}}
`).Scoped("", nil, nil, nil, nil)

		got, err := selectTasks("NOT hidden", ts)

		if err != nil {
			t.Fatalf("selectTasks: %v", err)
		}
		if len(got) != 0 {
			t.Errorf("selected %d tasks, want 0", len(got))
		}
	})
}
