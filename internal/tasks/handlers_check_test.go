package tasks

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
)

// previewModule predicts changes without touching the filesystem.
type previewModule struct {
	verdict exchange.Request
}

func (m *previewModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: m.verdict, Changes: []string{"mode"}}, nil
}
func (m *previewModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("mutating dispatch under --check")
}
func (m *previewModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("mutating dispatch under --check")
}
func (m *previewModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("mutating dispatch under --check")
}
func (m *previewModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	panic("mutating dispatch under --check")
}

func TestNotifyDefiniteDeliveryForPredictedChange(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "solo")
	rs.ParsedFlags.CheckMode = true

	handlers := Tasks{echoTask("restart nginx", "web changed")}.Scoped("", nil, nil, nil, nil)
	trigger := Tasks{{
		Name:   "configure",
		Module: &previewModule{verdict: exchange.NeedsModification},
		And:    &modules.And{Notify: "web changed"},
	}}.Scoped("", nil, nil, nil, handlers)

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()
	if got := echoMessages(sink.events(), "restart nginx"); len(got) != 1 {
		t.Fatalf("handler ran %d times for a predicted change, want exactly once: %v", len(got), got)
	}
}

func TestNotifySkipsOnMatchedTaskUnderCheck(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "solo")
	rs.ParsedFlags.CheckMode = true

	handlers := Tasks{echoTask("restart nginx", "web changed")}.Scoped("", nil, nil, nil, nil)
	trigger := Tasks{{
		Name:   "configure",
		Module: &previewModule{verdict: exchange.IsMatched},
		And:    &modules.And{Notify: "web changed"},
	}}.Scoped("", nil, nil, nil, handlers)

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()
	if got := echoMessages(sink.events(), "restart nginx"); len(got) != 0 {
		t.Fatalf("a matched task must never notify, even under --check, got %v", got)
	}
}

func TestNotifyPotentialForOmittedShellReportUnderCheck(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "solo")
	rs.ParsedFlags.CheckMode = true

	handlers := Tasks{echoTask("restart nginx", "web changed")}.Scoped("", nil, nil, nil, nil)
	trigger := Tasks{{
		Name:   "configure",
		Module: shellModule(t, "echo hi"),
		And:    &modules.And{Notify: "web changed"},
	}}.Scoped("", nil, nil, nil, handlers)

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()
	if got := echoMessages(sink.events(), "restart nginx"); len(got) != 1 {
		t.Fatalf("an unresolved shell preview must simulate a potential notification, got %d runs: %v", len(got), got)
	}
}

func TestNotifySuppressedByKnownFalseReportUnderCheck(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "solo")
	rs.ParsedFlags.CheckMode = true

	handlers := Tasks{echoTask("restart nginx", "web changed")}.Scoped("", nil, nil, nil, nil)
	trigger := Tasks{{
		Name:   "configure",
		Module: shellModule(t, "echo hi"),
		Report: &Report{Changed: mustCondition(t, "false")},
		And:    &modules.And{Notify: "web changed"},
	}}.Scoped("", nil, nil, nil, handlers)

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()
	if got := echoMessages(sink.events(), "restart nginx"); len(got) != 0 {
		t.Fatalf("a known false report.changed must rule a preview's notification out, got %v", got)
	}
}

func TestNotifyUnresolvableShellReportUnderCheckStaysPotential(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "solo")
	rs.ParsedFlags.CheckMode = true

	handlers := Tasks{echoTask("restart nginx", "web changed")}.Scoped("", nil, nil, nil, nil)
	trigger := Tasks{{
		Name:   "configure",
		Module: shellModule(t, "echo hi"),
		Report: &Report{Changed: mustCondition(t, `ne (trim .out) "active"`)},
		And:    &modules.And{Notify: "web changed"},
	}}.Scoped("", nil, nil, nil, handlers)

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()
	if got := echoMessages(sink.events(), "restart nginx"); len(got) != 1 {
		t.Fatalf("an unresolvable report.changed must stay potential, not be ruled out, got %d runs: %v", len(got), got)
	}
}

func TestNotifySkipsOnFalseConditionUnderCheck(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "solo")
	rs.ParsedFlags.CheckMode = true

	handlers := Tasks{echoTask("restart nginx", "web changed")}.Scoped("", nil, nil, nil, nil)
	trigger := Tasks{{
		Name:      "configure",
		Module:    shellModule(t, "echo hi"),
		condition: mustCondition(t, "false"),
		And:       &modules.And{Notify: "web changed"},
	}}.Scoped("", nil, nil, nil, handlers)

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()
	if got := echoMessages(sink.events(), "restart nginx"); len(got) != 0 {
		t.Fatalf("a false condition must never notify, got %v", got)
	}
}

func TestNotifyPotentialNeverRetriesOrFabricatesShellOutput(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "solo")
	rs.ParsedFlags.CheckMode = true

	trigger := Tasks{{
		Name:   "configure",
		Module: shellModule(t, "echo hi"),
		Save:   "cpu",
		And:    &modules.And{Retry: 5, Notify: "web changed"},
	}}.Scoped("", nil, nil, nil, Tasks{echoTask("restart nginx", "web changed")}.Scoped("", nil, nil, nil, nil))

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()

	var previews int
	for _, e := range sink.events() {
		if cs, ok := e.(events.TaskCheckStatus); ok && cs.Task == "configure" {
			previews++
		}
	}
	if previews != 1 {
		t.Fatalf("configure previewed %d times, want exactly 1 - a skipped shell must never retry", previews)
	}
	result := rs.Status.HostVariables["solo"]["cpu"].(map[string]interface{})
	for _, field := range []string{"rc", "out", "err"} {
		if _, ok := result[field]; ok {
			t.Fatalf("result[%q] = %v, want no fabricated command output on a preview", field, result[field])
		}
	}
}

func TestNotifyPotentialPropagatesThroughBlockAggregate(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "solo")
	rs.ParsedFlags.CheckMode = true

	handlers := Tasks{echoTask("restart nginx", "configuration changed")}.Scoped("", nil, nil, nil, nil)
	block := &Task{
		Name: "configure",
		Block: &Block{Tasks: Tasks{
			{Name: "a", Module: shellModule(t, "echo hi")},
		}},
		And: &modules.And{Notify: "configuration changed"},
	}
	trigger := Tasks{block}.Scoped("", nil, nil, nil, handlers)

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()
	if got := echoMessages(sink.events(), "restart nginx"); len(got) != 1 {
		t.Fatalf("block aggregate potential notify fired %d times, want exactly once: %v", len(got), got)
	}
}

func TestNotifyPotentialPropagatesThroughLoopAggregate(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "solo")
	rs.ParsedFlags.CheckMode = true

	handlers := Tasks{echoTask("restart nginx", "services changed")}.Scoped("", nil, nil, nil, nil)
	loop := &Task{
		Name:   "restart services",
		Module: shellModule(t, "echo hi"),
		With:   &modules.With{Items: &modules.ItemsSpec{Literal: []interface{}{"a", "b"}}},
		And:    &modules.And{Notify: "services changed"},
	}
	trigger := Tasks{loop}.Scoped("", nil, nil, nil, handlers)

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()
	if got := echoMessages(sink.events(), "restart nginx"); len(got) != 1 {
		t.Fatalf("loop aggregate potential notify fired %d times, want exactly once: %v", len(got), got)
	}
}

func TestNotifyPotentialDispatchDoesNotDuplicateLeafCounts(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "solo")
	rs.ParsedFlags.CheckMode = true

	handlers := Tasks{echoTask("restart nginx", "configuration changed")}.Scoped("", nil, nil, nil, nil)
	block := &Task{
		Name: "configure",
		Block: &Block{Tasks: Tasks{
			{Name: "a", Module: shellModule(t, "echo hi")},
		}},
		And: &modules.And{Notify: "configuration changed"},
	}
	trigger := Tasks{block}.Scoped("", nil, nil, nil, handlers)

	if err := trigger.Run(t.Context(), rs); err != nil {
		t.Fatalf("Run: %v", err)
	}
	rs.Stop()

	var summary events.Summary
	for _, e := range sink.events() {
		if s, ok := e.(events.Summary); ok {
			summary = s
		}
	}
	if got := summary.Counts["solo"].Potential; got != 1 {
		t.Fatalf("Potential = %d, want exactly 1 (one leaf, the block aggregate never published)", got)
	}
}

func TestNotifyPreviewUsesOnlyAvailableEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, doc string
		want      int
	}{
		{name: "host rc cannot substitute for missing output", want: 1, doc: `
- !shell
  cmd: echo hi
  report: {changed: eq .rc 0}
  and: {notify: update}
`},
		{name: "explicitly unchanged block suppresses potential", doc: `
- !block
  report: {changed: false}
  and: {notify: update}
  tasks:
    - !shell {cmd: echo hi}
`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sink := &eventSinkSpy{}
			rs := newTestRunState(t, sink, "solo")
			rs.ParsedFlags.CheckMode = true
			rs.Save("solo", map[string]any{"rc": 1})
			handlers := Tasks{echoTask("handler", "update")}.Scoped("", nil, nil, nil, nil)
			ts := mustDecodeTasks(t, tc.doc).Scoped("", nil, nil, nil, handlers)
			if err := ts.Run(t.Context(), rs); err != nil {
				t.Fatal(err)
			}
			rs.Stop()
			if got := len(echoMessages(sink.events(), "handler")); got != tc.want {
				t.Errorf("handler deliveries = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestNotifyPreviewNestedHandlerLeavesFileIntact(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "solo")
	rs.ParsedFlags.CheckMode = true
	path := filepath.Join(t.TempDir(), "marker")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	rs.Save("solo", map[string]any{"marker": path})
	handlers := mustDecodeTasks(t, `
- !block
  with: {subscribe: update, items: [one, two]}
  tasks:
    - !shell {cmd: "printf changed > '{{ .marker }}'"}
`).Scoped("", nil, nil, nil, nil)
	ts := mustDecodeTasks(t, `
- !shell
  cmd: "printf changed > '{{ .marker }}'"
  with: {items: [a, b]}
  and: {notify: update}
`).Scoped("", nil, nil, nil, handlers)
	if err := ts.Run(t.Context(), rs); err != nil {
		t.Fatal(err)
	}
	rs.Stop()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "original" {
		t.Errorf("marker = %q, %v, want original", data, err)
	}
	var previews int
	var counts events.HostCounts
	for _, event := range sink.events() {
		switch e := event.(type) {
		case events.NotificationPreview:
			if e.Host == "solo" && e.Name == "update" && e.Potential {
				previews++
			}
		case events.Summary:
			counts = e.Counts["solo"]
		}
	}
	if previews != 1 || counts != (events.HostCounts{Potential: 2, Skipped: 2}) {
		t.Errorf("previews=%d, counts=%+v, want one notification, two potential items and two skips", previews, counts)
	}
}
