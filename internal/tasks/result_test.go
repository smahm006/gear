package tasks

import (
	"context"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/exchange"
)

// fieldsModule reports a fixed verdict and fields, letting a test control
// exactly what one run's save should contain.
type fieldsModule struct {
	verdict exchange.Request
	resp    exchange.Response
	fields  map[string]interface{}
}

func (m fieldsModule) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: m.verdict}, nil
}
func (m fieldsModule) act() (*exchange.TaskResponse, error) {
	resp := exchange.NewTaskResponse()
	resp.Type = m.resp
	resp.Fields = m.fields
	return resp, nil
}
func (m fieldsModule) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act()
}
func (m fieldsModule) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act()
}
func (m fieldsModule) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act()
}
func (m fieldsModule) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return m.act()
}

func TestSaveReplacesStalePriorValueWholesale(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "localhost")

	first := &Task{
		Name:   "first",
		Module: fieldsModule{verdict: exchange.Execute, resp: exchange.Executed, fields: map[string]interface{}{"a": 1, "b": 2}},
		Save:   "result",
	}
	if err := first.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run (first): %v", err)
	}

	second := &Task{
		Name:   "second",
		Module: fieldsModule{verdict: exchange.Execute, resp: exchange.Executed, fields: map[string]interface{}{"c": 3}},
		Save:   "result",
	}
	if err := second.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run (second): %v", err)
	}

	saved, ok := rs.Status.HostVariables["localhost"]["result"].(map[string]interface{})
	if !ok {
		t.Fatalf("result = %#v, want a saved map", rs.Status.HostVariables["localhost"]["result"])
	}
	if saved["c"] != 3 {
		t.Fatalf("result[c] = %v, want 3", saved["c"])
	}
	if _, present := saved["a"]; present {
		t.Fatalf("result[a] = %v, want absent - the second save must replace the first wholesale", saved["a"])
	}
	if _, present := saved["b"]; present {
		t.Fatalf("result[b] = %v, want absent - the second save must replace the first wholesale", saved["b"])
	}
}

func TestSkippedOutput(t *testing.T) {
	for _, tc := range []struct {
		name        string
		check       bool
		skip_reason string
	}{
		{name: "condition", skip_reason: "condition"},
		{name: "check mode", check: true, skip_reason: "check_mode"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sink := &eventSinkSpy{}
			rs := newTestRunState(t, sink, "localhost")
			rs.ParsedFlags.CheckMode = tc.check
			ts := mustDecodeTasks(t, `- !shell
  cmd: echo cpu
  with: {condition: ".gear_check_mode"}
  save: cpu
- !shell
  cmd: echo {{ .cpu.out }}
  with: {condition: not .cpu.skipped}
- !shell
  cmd: echo {{ .cpu.out }}
`)

			err := ts.Run(t.Context(), rs)
			rs.Stop()

			if err == nil {
				t.Fatal("unguarded output read succeeded")
			}
			saved := rs.Runtime["localhost"]["cpu"].(map[string]any)
			if saved["changed"] != false || saved["failed"] != false || saved["skipped"] != true || saved["out"] != nil {
				t.Errorf("saved shell = %v, want skipped without change, failure or output", saved)
			}
			if saved["skip_reason"] != tc.skip_reason {
				t.Errorf("skip_reason = %v, want %q", saved["skip_reason"], tc.skip_reason)
			}
			var skips int
			var message string
			for _, event := range sink.events() {
				switch e := event.(type) {
				case events.TaskStatus:
					if e.Verdict == events.VerdictSkipped {
						skips++
					}
				case events.TaskFailed:
					message = e.Message
				}
			}
			if skips == 0 || !strings.Contains(message, "cpu.out is unavailable because the producing task was skipped") {
				t.Errorf("skips=%d failure=%q", skips, message)
			}
		})
	}
}
