// Tests for D15's per-host loop execution through Task.Run: saved
// aggregates lookup-able by index or key, per-host item counts, restored
// outer scope and an explicit empty source never opening a connection.

package tasks

import (
	"errors"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/templar"
)

func TestTaskRunLoopKeyedLookupByName(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")

	task := &Task{
		Name:   "check services",
		Module: shellModule(t, "echo {{ .item }}"),
		With:   &modules.With{Items: &modules.ItemsSpec{Literal: []interface{}{"nginx", "redis", "postgres"}}, Key: "item"},
		Save:   "services",
	}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}

	vars := rs.Status.HostVariables["localhost"]
	redisOut, err := templar.Lookup(vars, "services.results.redis.out")
	if err != nil {
		t.Fatalf("Lookup(services.results.redis.out): %v", err)
	}
	if !strings.Contains(redisOut.(string), "redis") {
		t.Fatalf("services.results.redis.out = %q, want it to contain redis", redisOut)
	}
}

func TestTaskRunLoopUnkeyedLookupByIndex(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")

	task := &Task{
		Name:   "check services",
		Module: shellModule(t, "echo {{ .item }}"),
		With:   &modules.With{Items: &modules.ItemsSpec{Literal: []interface{}{"nginx", "redis", "postgres"}}},
		Save:   "services",
	}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}

	vars := rs.Status.HostVariables["localhost"]
	byIndex, err := templar.Resolve("{{ (index .services.results 2).out }}", vars)
	if err != nil {
		t.Fatalf("index lookup: %v", err)
	}
	if !strings.Contains(byIndex.(string), "postgres") {
		t.Fatalf("index 2 out = %q, want it to contain postgres", byIndex)
	}
}

func TestTaskRunLoopDirectDictionarySortedAndNestedAccess(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")

	task := &Task{
		Name:   "report ports",
		Module: shellModule(t, "echo {{ .item.key }}:{{ .item.value }}"),
		With:   &modules.With{Items: &modules.ItemsSpec{LiteralMap: map[string]interface{}{"redis": 6379, "nginx": 80}}},
		Save:   "ports",
	}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}

	vars := rs.Status.HostVariables["localhost"]
	out, err := templar.Lookup(vars, "ports.results.nginx.item.value")
	if err != nil {
		t.Fatalf("Lookup(ports.results.nginx.item.value): %v", err)
	}
	if out != 80 {
		t.Fatalf("ports.results.nginx.item.value = %v, want 80", out)
	}
}

func TestTaskRunLoopPerHostDifferingLengths(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "short", "long")
	rs.Save("short", map[string]interface{}{"my_list": []interface{}{"a", "b"}})
	rs.Save("long", map[string]interface{}{"my_list": []interface{}{"a", "b", "c", "d"}})

	task := &Task{
		Name:   "fan out",
		Module: shellModule(t, "echo {{ .item }}"),
		With:   &modules.With{Items: &modules.ItemsSpec{VarName: "my_list"}},
		Save:   "out",
	}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}

	shortResults := rs.Status.HostVariables["short"]["out"].(map[string]interface{})["results"].([]interface{})
	longResults := rs.Status.HostVariables["long"]["out"].(map[string]interface{})["results"].([]interface{})
	if len(shortResults) != 2 || len(longResults) != 4 {
		t.Fatalf("short/long result counts = %d/%d, want 2/4 - items resolve per host, not play-wide", len(shortResults), len(longResults))
	}
}

func TestTaskRunLoopExplicitEmptyNeverOpensConnection(t *testing.T) {
	sink := &collectSink{}
	rs := unreachableRunState(t, sink)

	task := &Task{
		Name:   "fan out",
		Module: shellModule(t, "echo {{ .item }}"),
		With:   &modules.With{Items: &modules.ItemsSpec{Literal: []interface{}{}}},
		Save:   "out",
	}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v - an explicit empty collection must never dial a connection", err)
	}

	saved, ok := rs.Status.HostVariables["unreachable"]["out"].(map[string]interface{})
	if !ok {
		t.Fatalf("out = %#v, want a saved empty-shape result", rs.Status.HostVariables["unreachable"]["out"])
	}
	if saved["skip_reason"] != "empty_items" {
		t.Fatalf("skip_reason = %v, want empty_items", saved["skip_reason"])
	}
	list, ok := saved["results"].([]interface{})
	if !ok || len(list) != 0 {
		t.Fatalf("results = %#v, want a non-nil empty list", saved["results"])
	}
}

func TestTaskRunLoopPerItemConditionSkipsUnavailableOutputDiagnostic(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")

	condition, err := templar.ParseCondition(`ne .item "b"`)
	if err != nil {
		t.Fatalf("ParseCondition: %v", err)
	}
	task := &Task{
		Name:      "check services",
		Module:    shellModule(t, "echo {{ .item }}"),
		With:      &modules.With{Items: &modules.ItemsSpec{Literal: []interface{}{"a", "b", "c"}}},
		Save:      "out",
		condition: condition,
	}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}

	vars := rs.Status.HostVariables["localhost"]
	skipped, err := templar.Resolve("{{ (index .out.results 1).skipped }}", vars)
	if err != nil {
		t.Fatalf("resolve results[1].skipped: %v", err)
	}
	if skipped != true {
		t.Fatalf("results[1].skipped = %v, want true - item b's condition is false", skipped)
	}
	_, err = templar.Resolve("{{ (index .out.results 1).rc }}", vars)
	var unavailable *templar.UnavailableSkippedFieldError
	if !errors.As(err, &unavailable) {
		t.Fatalf("resolve results[1].rc error = %v, want *UnavailableSkippedFieldError - same diagnostic as a top-level skip", err)
	}
}

func TestTaskRunLoopDoesNotLeakItemIntoNextTask(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")

	loop := &Task{
		Name:   "loop",
		Module: shellModule(t, "echo {{ .item }}"),
		With:   &modules.With{Items: &modules.ItemsSpec{Literal: []interface{}{"a", "b"}}},
	}
	after := &Task{Name: "after", Module: shellModule(t, "echo {{ .item }}")}

	err := Tasks{loop, after}.Run(t.Context(), rs)
	if err == nil {
		t.Fatal("expected the non-looping task after a loop to fail - .item must not leak from the loop's own scope")
	}
	if !strings.Contains(err.Error(), "no live hosts remain") {
		t.Fatalf("err = %v, want the host to drop because .item is undefined outside the loop", err)
	}
}

func TestLoopSourceFailureIsVisible(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "solo")
	ts := mustDecodeTasks(t, `- !echo {name: list, msg: ok, with: {items: missing}}`)
	if err := ts.Run(t.Context(), rs); err == nil {
		t.Fatal("Run succeeded with a missing loop source")
	}
	rs.Stop()
	for _, ev := range sink.events() {
		if failure, ok := ev.(events.TaskFailed); ok && strings.Contains(failure.Message, "missing") {
			return
		}
	}
	t.Error("missing loop source produced no diagnostic")
}

func TestLoopOverSavedChanges(t *testing.T) {
	rs := newTestRunState(t, &collectSink{}, "localhost")
	rs.ParsedFlags.CheckMode = true
	ts := mustDecodeTasks(t, "- !echo {msg: '{{ .item }}', with: {items: made.changes, key: item}, save: said}\n")
	ts = append(Tasks{&Task{Module: &previewModule{verdict: exchange.NeedsModification}, Save: "made"}}, ts...)
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	results := rs.Status.HostVariables["localhost"]["said"].(map[string]any)["results"].(map[string]any)
	if _, ok := results["mode"]; !ok || len(results) != 1 {
		t.Errorf("results = %v, want exactly the changed field \"mode\"", results)
	}
}

func TestEmptyLoopStillAnnouncesItsTask(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")
	ts := mustDecodeTasks(t, "- !echo {name: nothing, msg: hi, with: {items: []}}\n")
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatal(err)
	}
	rs.Stop()
	var announced []string
	for _, e := range sink.events() {
		if banner, ok := e.(events.TaskBanner); ok {
			announced = append(announced, banner.Task)
		}
	}
	if len(announced) != 1 || announced[0] != "nothing" {
		t.Errorf("announced tasks = %q, want [nothing]", announced)
	}
}
