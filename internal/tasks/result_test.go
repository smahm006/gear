// Tests for D1/D38's saved-result contract: the task-level save keyword,
// skip_reason/check_mode metadata, stale-save replacement and the
// unavailable-output diagnostic for a skipped producer's missing fields.

package tasks

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/templar"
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

func TestConditionSkipSavesSkipReasonAndUnavailableOutput(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")

	condition, err := templar.ParseCondition("false")
	if err != nil {
		t.Fatalf("ParseCondition: %v", err)
	}
	task := &Task{Name: "never runs", Module: &recordingModule{}, condition: condition, Save: "cpu"}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}

	saved, ok := rs.Status.HostVariables["localhost"]["cpu"].(map[string]interface{})
	if !ok {
		t.Fatalf("cpu = %#v, want a saved map", rs.Status.HostVariables["localhost"]["cpu"])
	}
	if saved["skipped"] != true || saved["skip_reason"] != "condition" {
		t.Fatalf("skipped/skip_reason = %v/%v, want true/condition", saved["skipped"], saved["skip_reason"])
	}
	if saved["changed"] != false || saved["failed"] != false {
		t.Fatalf("changed/failed = %v/%v, want false/false", saved["changed"], saved["failed"])
	}
	if _, present := saved["out"]; present {
		t.Fatalf("saved[out] = %v, want absent - the producing task never ran", saved["out"])
	}

	_, err = templar.Resolve("{{ .cpu.out }}", rs.Status.HostVariables["localhost"])
	var unavailable *templar.UnavailableSkippedFieldError
	if !errors.As(err, &unavailable) {
		t.Fatalf("Resolve(.cpu.out) = %v, want *templar.UnavailableSkippedFieldError", err)
	}
}

func TestCheckModeSaveReportsSkipReasonAndPredictedChange(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "localhost")
	rs.ParsedFlags.CheckMode = true

	task := &Task{
		Name:   "preview",
		Module: fieldsModule{verdict: exchange.NeedsModification},
		Save:   "preview",
	}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}

	saved, ok := rs.Status.HostVariables["localhost"]["preview"].(map[string]interface{})
	if !ok {
		t.Fatalf("preview = %#v, want a saved map", rs.Status.HostVariables["localhost"]["preview"])
	}
	if saved["skipped"] != true || saved["skip_reason"] != "check_mode" {
		t.Fatalf("skipped/skip_reason = %v/%v, want true/check_mode", saved["skipped"], saved["skip_reason"])
	}
	if saved["check_mode"] != true {
		t.Fatalf("check_mode = %v, want true", saved["check_mode"])
	}
	if saved["changed"] != true {
		t.Fatalf("changed = %v, want true - check mode found a difference it would have fixed", saved["changed"])
	}
}

func TestSaveReplacesStalePriorValueWholesale(t *testing.T) {
	sink := &collectSink{}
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

func TestSkippedShellOutputInCommand(t *testing.T) {
	for _, check := range []bool{false, true} {
		sink := &collectSink{}
		rs := newTestRunState(t, sink, "localhost")
		rs.ParsedFlags.CheckMode = check
		ts, err := decodeTasks(t, `- !shell
  cmd: echo cpu
  with: {condition: ".gear_check_mode"}
  save: cpu
- !shell
  cmd: echo {{ .cpu.out }}
  with: {condition: not .cpu.skipped}
- !shell
  cmd: echo {{ .cpu.out }}
`)
		if err != nil {
			t.Fatal(err)
		}
		if err := ts.Run(t.Context(), rs); err == nil {
			t.Fatal("unguarded output read succeeded")
		}
		rs.Stop()
		saved := rs.Runtime["localhost"]["cpu"].(map[string]any)
		if saved["changed"] != false || saved["skipped"] != true || saved["out"] != nil {
			t.Errorf("saved shell = %v, want skipped without change or output", saved)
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
			t.Errorf("check=%v skips=%d failure=%q", check, skips, message)
		}
	}
}

// TestShellSaveIsPerHostAndDoesNotLeak runs one shell task, templated
// against a variable that differs per host, across two hosts at once and
// checks save lands only in the host that produced it.
func TestShellSaveIsPerHostAndDoesNotLeak(t *testing.T) {
	sink := &collectSink{}
	rs := newTestRunState(t, sink, "alpha", "beta")
	rs.Status.HostVariables["alpha"]["label"] = "alpha-value"
	rs.Status.HostVariables["beta"]["label"] = "beta-value"

	task := &Task{Name: "save per host", Module: shellModule(t, "echo {{ .label }}"), Save: "captured"}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}

	alphaSaved, ok := rs.Status.HostVariables["alpha"]["captured"].(map[string]interface{})
	if !ok {
		t.Fatalf("alpha captured = %#v, want a saved map", rs.Status.HostVariables["alpha"]["captured"])
	}
	if !strings.Contains(alphaSaved["out"].(string), "alpha-value") {
		t.Errorf("alpha captured.out = %q, want it to contain alpha's own output", alphaSaved["out"])
	}

	betaSaved, ok := rs.Status.HostVariables["beta"]["captured"].(map[string]interface{})
	if !ok {
		t.Fatalf("beta captured = %#v, want a saved map", rs.Status.HostVariables["beta"]["captured"])
	}
	if !strings.Contains(betaSaved["out"].(string), "beta-value") {
		t.Errorf("beta captured.out = %q, want it to contain beta's own output", betaSaved["out"])
	}

	if strings.Contains(alphaSaved["out"].(string), "beta-value") {
		t.Error("alpha's saved output contains beta's value - save leaked across hosts")
	}
	if strings.Contains(betaSaved["out"].(string), "alpha-value") {
		t.Error("beta's saved output contains alpha's value - save leaked across hosts")
	}

	// Neither host's own label leaked into the other's variable map.
	if rs.Status.HostVariables["alpha"]["label"] != "alpha-value" {
		t.Errorf("alpha label = %v, want unchanged", rs.Status.HostVariables["alpha"]["label"])
	}
	if rs.Status.HostVariables["beta"]["label"] != "beta-value" {
		t.Errorf("beta label = %v, want unchanged", rs.Status.HostVariables["beta"]["label"])
	}
}
