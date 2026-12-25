package tasks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/templatex"
	"github.com/smahm006/gear/internal/yamlx"
)

func decodeReport(t *testing.T, doc string) (*Report, error) {
	t.Helper()
	var r Report
	err := yamlx.Unmarshal("", []byte(doc), &r)
	return &r, err
}

func TestReportUnmarshalYAMLDistinguishesBooleanFromOmission(t *testing.T) {
	r, err := decodeReport(t, "changed: false\n")
	if err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if r.Changed == nil {
		t.Fatal("Changed = nil, want an explicit false condition, not omission")
	}
	if r.Failed != nil {
		t.Fatal("Failed = non-nil, want nil - failed was never set")
	}
	changed, err := r.Changed.Eval(nil)
	if err != nil || changed {
		t.Fatalf("Changed.Eval = %v, %v, want false, nil", changed, err)
	}
}

func TestReportUnmarshalYAMLAcceptsBareAndQuotedExpressions(t *testing.T) {
	for _, doc := range []string{"failed: ne .rc 0\n", "failed: \"ne .rc 0\"\n"} {
		r, err := decodeReport(t, doc)
		if err != nil {
			t.Fatalf("Unmarshal(%q): %v", doc, err)
		}
		failed, err := r.Failed.Eval(map[string]interface{}{"rc": 1})
		if err != nil || !failed {
			t.Fatalf("Failed.Eval(rc=1) = %v, %v, want true, nil", failed, err)
		}
	}
}

func TestReportUnmarshalYAMLRejectsMalformedExpression(t *testing.T) {
	_, err := decodeReport(t, "failed: if .rc\n")
	if err == nil || !strings.Contains(err.Error(), "if is not allowed in a condition") {
		t.Fatalf("Unmarshal(malformed) = %v, want the condition whitelist's own message", err)
	}
}

func TestReportUnmarshalYAMLRejectsNonScalarValue(t *testing.T) {
	_, err := decodeReport(t, "changed: [1, 2]\n")
	want := (&InvalidReportValueError{Field: "changed"}).Error()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Unmarshal(list value) = %v, want it to contain %q", err, want)
	}
}

func TestReportMovesToTheTaskEnvelope(t *testing.T) {
	ts, err := decodeTasks(t, "- !shell\n  cmd: echo hi\n  report:\n    changed: false\n    failed: ne .rc 0\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	if ts[0].Report == nil || ts[0].Report.Changed == nil || ts[0].Report.Failed == nil {
		t.Fatalf("Report = %+v, want both axes parsed", ts[0].Report)
	}
}

func TestReportRetiresChangedWhenAndFailedWhen(t *testing.T) {
	for _, doc := range []string{
		"- !shell\n  cmd: echo hi\n  changed_when: \"false\"\n",
		"- !shell\n  cmd: echo hi\n  failed_when: \"false\"\n",
	} {
		if _, err := decodeTasks(t, doc); err == nil {
			t.Fatalf("decodeTasks(%q) = nil error, want the retired spelling rejected", doc)
		}
	}
}

func TestReportApplyIsANoOpWithNeitherAxisSet(t *testing.T) {
	r := &Report{}
	resp := &exchange.TaskResponse{Type: exchange.Created}
	err := r.apply(&engine.TaskOutcome{Response: resp}, nil, false)
	if err != nil || resp.Type != exchange.Created {
		t.Fatalf("apply = %+v, %v, want the original verdict untouched", resp, err)
	}
}

func TestReportApplyKeepsSkippedWorkSkipped(t *testing.T) {
	r := &Report{Changed: mustCondition(t, "true"), Failed: mustCondition(t, "true")}
	resp := &exchange.TaskResponse{Type: exchange.Skipped}
	err := r.apply(&engine.TaskOutcome{Response: resp}, nil, false)
	if err != nil || resp.Type != exchange.Skipped {
		t.Fatalf("apply(skipped) = %+v, %v, want Skipped untouched", resp, err)
	}
}

func TestReportApplyNeverMasksAnExistingResponseError(t *testing.T) {
	boom := errors.New("boom")
	r := &Report{Failed: mustCondition(t, "false")}
	resp := &exchange.TaskResponse{Type: exchange.Failed, Error: boom}
	err := r.apply(&engine.TaskOutcome{Response: resp}, nil, false)
	if err != nil || resp.Error != boom || resp.Type != exchange.Failed {
		t.Fatalf("apply(infra error) = %+v, %v, want the original error and Failed type untouched", resp, err)
	}
}

func mustCondition(t *testing.T, expr string) *templatex.Condition {
	t.Helper()
	c, err := parseReportExpr("test", nodeFor(t, expr))
	if err != nil {
		t.Fatalf("parseReportExpr(%q): %v", expr, err)
	}
	return c
}

func nodeFor(t *testing.T, expr string) *yamlx.Node {
	t.Helper()
	var holder struct {
		V yamlx.Node `yaml:"v"`
	}
	if err := yamlx.Unmarshal("", []byte("v: "+expr+"\n"), &holder); err != nil {
		t.Fatalf("decoding scalar %q: %v", expr, err)
	}
	return &holder.V
}

func shellReportTask(t *testing.T, cmd string, report *Report) *Task {
	t.Helper()
	m, err := modules.NewShell(cmd)
	if err != nil {
		t.Fatalf("NewShell: %v", err)
	}
	return &Task{Name: "t", Module: m, Report: report, Save: "result"}
}

func TestReportAcceptsANonzeroExit(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "localhost")
	task := shellReportTask(t, "exit 7", &Report{Failed: mustCondition(t, "false")})
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}
	if len(rs.Status.FailedHosts) != 0 {
		t.Fatalf("FailedHosts = %v, want none - report.failed: false accepted the nonzero exit", rs.Status.FailedHosts)
	}
	result := rs.Status.HostVariables["localhost"]["result"].(map[string]interface{})
	if result["failed"] != false {
		t.Errorf("result[failed] = %v, want false", result["failed"])
	}
}

func TestReportFailsAZeroExit(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "localhost")
	task := shellReportTask(t, "true", &Report{Failed: mustCondition(t, "eq .rc 0")})
	if err := task.Run(t.Context(), rs); err == nil {
		t.Fatal("expected Task.Run to report the host failed under report.failed")
	}
	if len(rs.Status.FailedHosts) != 1 {
		t.Fatalf("FailedHosts = %v, want localhost", rs.Status.FailedHosts)
	}
}

func TestReportChangedFalseSuppressesChangedOnSuccess(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "localhost")
	task := shellReportTask(t, "true", &Report{Changed: mustCondition(t, "false")})
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}
	result := rs.Status.HostVariables["localhost"]["result"].(map[string]interface{})
	if result["changed"] != false {
		t.Errorf("result[changed] = %v, want false", result["changed"])
	}
}

func TestReportMissingFieldIsAnErrorNotASilentMask(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "localhost")
	task := shellReportTask(t, "true", &Report{Failed: mustCondition(t, "eq .nonexistent_field 1")})
	if err := task.Run(t.Context(), rs); err == nil {
		t.Fatal("expected Task.Run to surface the undefined field as a real error")
	}
	if len(rs.Status.FailedHosts) != 1 {
		t.Fatalf("FailedHosts = %v, want localhost dropped on the evaluation error", rs.Status.FailedHosts)
	}
}

func TestReportInfrastructureFailureCannotBeMasked(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "localhost")
	task := &Task{Name: "boom", Module: &failingModuleStub{failErr: errors.New("boom")}, Report: &Report{Failed: mustCondition(t, "false")}}
	if err := task.Run(t.Context(), rs); err == nil {
		t.Fatal("expected a Go-level module error to still fail the host, report.failed notwithstanding")
	}
}

func TestReportKeepsASkippedConditionSkipped(t *testing.T) {
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "localhost")
	skip, err := templatex.ParseCondition("false")
	if err != nil {
		t.Fatalf("ParseCondition: %v", err)
	}
	task := shellReportTask(t, "true", &Report{Changed: mustCondition(t, "true")})
	task.condition = skip
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}
	rs.Stop()
	for _, e := range sink.events() {
		if ts, ok := e.(events.TaskStatus); ok && ts.Verdict != events.VerdictSkipped {
			t.Fatalf("Verdict = %v, want Skipped - a false condition must not be reclassified by report", ts.Verdict)
		}
	}
}

func TestReportOverrideRunsTheIdenticalActionButReportsNoChange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "marker")
	sink := &eventSinkSpy{}
	rs := newTestRunState(t, sink, "localhost")

	task := shellReportTask(t, "install -m 0644 /dev/null '"+path+"'", &Report{Changed: mustCondition(t, "false")})
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatalf("Task.Run: %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("the file was never created despite report.changed: false: %v", err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Errorf("mode = %v, want 0644 - the create action itself must be untouched by report", info.Mode().Perm())
	}

	result := rs.Status.HostVariables["localhost"]["result"].(map[string]interface{})
	if result["changed"] != false {
		t.Errorf("result[changed] = %v, want false", result["changed"])
	}
	if result["rc"] != 0 {
		t.Errorf("rc = %v, want 0", result["rc"])
	}

	rs.Stop()
	for _, e := range sink.events() {
		if ts, ok := e.(events.TaskStatus); ok && ts.Verdict != events.VerdictOK {
			t.Errorf("Verdict = %v, want OK to agree with the saved changed=false", ts.Verdict)
		}
	}
}

func TestReportCannotAcceptCommandSetupFailure(t *testing.T) {
	rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
	rs.Status.Hosts["localhost"].Environment["invalid key"] = "x"
	task := shellReportTask(t, "true", &Report{Failed: mustCondition(t, "false")})
	task.And = &modules.And{Errors: modules.ErrorsIgnore}
	if err := task.Run(t.Context(), rs); err == nil {
		t.Error("Task.Run accepted an invalid command environment")
	}
}

type queryStub struct {
	engine.Module
	verdict exchange.Request
}

func (m queryStub) Query(context.Context, connection.Connection, map[string]any) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: m.verdict, Observed: map[string]any{"state": "original"}}, nil
}

func TestReportMatchedTaskUsesRawResult(t *testing.T) {
	rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
	rs.Status.HostVariables["localhost"]["changed"] = true
	task := &Task{Module: queryStub{verdict: exchange.IsMatched}, Report: &Report{Changed: mustCondition(t, "not .changed")}, Save: "result"}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatal(err)
	}
	if got := rs.Runtime["localhost"]["result"].(map[string]any)["changed"]; got != true {
		t.Errorf("changed = %v, want true", got)
	}
}

func TestReportChecksBothExpressions(t *testing.T) {
	rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
	task := shellReportTask(t, "exit 1", &Report{Changed: mustCondition(t, ".missing")})
	task.And = &modules.And{Errors: modules.ErrorsIgnore}
	if err := task.Run(t.Context(), rs); err == nil {
		t.Error("Task.Run ignored a missing report field")
	}
}

func TestQueryPreviewReporting(t *testing.T) {
	for _, tc := range []struct {
		expr               string
		changed, uncertain bool
	}{
		{expr: "false"},
		{expr: ".missing", changed: true, uncertain: true},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
			rs.ParsedFlags.CheckMode = true
			task := &Task{Module: queryStub{verdict: exchange.NeedsModification}, Report: &Report{Changed: mustCondition(t, tc.expr)}, Save: "result"}
			if err := task.Run(t.Context(), rs); err != nil {
				t.Fatal(err)
			}
			got := rs.Runtime["localhost"]["result"].(map[string]any)
			message, _ := got["msg"].(string)
			if got["state"] != "original" || got["changed"] != tc.changed || strings.Contains(message, "uncertain") != tc.uncertain {
				t.Errorf("preview = %v, want original state changed=%t uncertain=%t", got, tc.changed, tc.uncertain)
			}
		})
	}
}
