package tasks

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
)

func TestReportDecoding(t *testing.T) {
	t.Run("explicit false", func(t *testing.T) {
		doc := "changed: false\n"

		r, err := decodeReport(t, doc)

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
	})

	t.Run("expression", func(t *testing.T) {
		doc := "failed: ne .rc 0\n"

		r, err := decodeReport(t, doc)

		if err != nil {
			t.Fatalf("Unmarshal(%q): %v", doc, err)
		}
		failed, err := r.Failed.Eval(map[string]any{"rc": 1})
		if err != nil || !failed {
			t.Fatalf("Failed.Eval(rc=1) = %v, %v, want true, nil", failed, err)
		}
	})

	t.Run("disallowed construct", func(t *testing.T) {
		doc := "failed: if .rc\n"

		_, err := decodeReport(t, doc)

		if err == nil || !strings.Contains(err.Error(), "if is not allowed in a condition") {
			t.Fatalf("Unmarshal(malformed) = %v, want the condition whitelist's own message", err)
		}
	})

	t.Run("list", func(t *testing.T) {
		doc := "changed: [1, 2]\n"

		_, err := decodeReport(t, doc)

		want := (&InvalidReportValueError{Field: "changed"}).Error()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("Unmarshal(list value) = %v, want it to contain %q", err, want)
		}
	})

	for _, tc := range []struct{ name, doc string }{
		{name: "changed_when", doc: "- !shell\n  cmd: echo hi\n  changed_when: \"false\"\n"},
		{name: "failed_when", doc: "- !shell\n  cmd: echo hi\n  failed_when: \"false\"\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodeTasks(t, tc.doc)

			if err == nil {
				t.Fatalf("decodeTasks(%q) = nil error, want the retired spelling rejected", tc.doc)
			}
		})
	}
}

func TestReportOutcome(t *testing.T) {
	t.Run("no expressions", func(t *testing.T) {
		r := &Report{}
		resp := &exchange.TaskResponse{Type: exchange.Created}

		err := r.apply(&engine.TaskOutcome{Response: resp}, nil, false)

		if err != nil || resp.Type != exchange.Created {
			t.Fatalf("apply = %+v, %v, want the original verdict untouched", resp, err)
		}
	})

	t.Run("existing error", func(t *testing.T) {
		boom := errors.New("boom")
		r := &Report{Failed: mustCondition(t, "false")}
		resp := &exchange.TaskResponse{Type: exchange.Failed, Error: boom}

		err := r.apply(&engine.TaskOutcome{Response: resp}, nil, false)

		if err != nil || resp.Error != boom || resp.Type != exchange.Failed {
			t.Fatalf("apply(infra error) = %+v, %v, want the original error and Failed type untouched", resp, err)
		}
	})

	t.Run("zero exit", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		task := shellReportTask(t, "true", &Report{Failed: mustCondition(t, "eq .rc 0")})

		err := task.Run(t.Context(), rs)

		if err == nil {
			t.Fatal("expected Task.Run to report the host failed under report.failed")
		}
		if len(rs.Status.FailedHosts) != 1 {
			t.Fatalf("FailedHosts = %v, want localhost", rs.Status.FailedHosts)
		}
	})

	t.Run("missing failed field", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		task := shellReportTask(t, "true", &Report{Failed: mustCondition(t, "eq .nonexistent_field 1")})

		err := task.Run(t.Context(), rs)

		if err == nil {
			t.Fatal("expected Task.Run to surface the undefined field as a real error")
		}
		if len(rs.Status.FailedHosts) != 1 {
			t.Fatalf("FailedHosts = %v, want localhost dropped on the evaluation error", rs.Status.FailedHosts)
		}
	})

	t.Run("skipped", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "localhost")
		task := shellReportTask(t, "true", &Report{Changed: mustCondition(t, "true"), Failed: mustCondition(t, "true")})
		task.condition = mustCondition(t, "false")

		err := task.Run(t.Context(), rs)
		rs.Stop()

		if err != nil {
			t.Fatalf("Task.Run: %v", err)
		}
		var verdicts []events.Verdict
		for _, e := range sink.events() {
			if status, ok := e.(events.TaskStatus); ok {
				verdicts = append(verdicts, status.Verdict)
			}
		}
		if len(verdicts) != 1 || verdicts[0] != events.VerdictSkipped {
			t.Errorf("verdicts = %v, want one Skipped - a false condition must not be reclassified by report", verdicts)
		}
	})

	t.Run("action still runs", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "marker")
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "localhost")
		task := shellReportTask(t, "install -m 0644 /dev/null '"+path+"'", &Report{Changed: mustCondition(t, "false")})

		err := task.Run(t.Context(), rs)
		rs.Stop()

		if err != nil {
			t.Fatalf("Task.Run: %v", err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("the file was never created despite report.changed: false: %v", err)
		}
		if info.Mode().Perm() != 0o644 {
			t.Errorf("mode = %v, want 0644 - the create action itself must be untouched by report", info.Mode().Perm())
		}
		result := rs.Status.HostVariables["localhost"]["result"].(map[string]any)
		if result["changed"] != false {
			t.Errorf("result[changed] = %v, want false", result["changed"])
		}
		if result["rc"] != 0 {
			t.Errorf("rc = %v, want 0", result["rc"])
		}
		for _, e := range sink.events() {
			if status, ok := e.(events.TaskStatus); ok && status.Verdict != events.VerdictOK {
				t.Errorf("Verdict = %v, want OK to agree with the saved changed=false", status.Verdict)
			}
		}
	})

	t.Run("setup failure", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		rs.Status.Hosts["localhost"].Environment["invalid key"] = "x"
		task := shellReportTask(t, "true", &Report{Failed: mustCondition(t, "false")})
		task.And = &modules.And{Errors: modules.ErrorsIgnore}

		err := task.Run(t.Context(), rs)

		if err == nil {
			t.Error("Task.Run accepted an invalid command environment")
		}
	})

	t.Run("matched task", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		rs.Status.HostVariables["localhost"]["changed"] = true
		task := &Task{Module: queryStub{verdict: exchange.NeedsNothing}, Report: &Report{Changed: mustCondition(t, "not .changed")}, Save: "result"}

		err := task.Run(t.Context(), rs)

		if err != nil {
			t.Fatal(err)
		}
		if got := rs.Runtime["localhost"]["result"].(map[string]any)["changed"]; got != true {
			t.Errorf("changed = %v, want true", got)
		}
	})

	for _, tc := range []struct {
		name  string
		check bool
	}{
		{name: "cleared query failure"},
		{name: "cleared query preview", check: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sink := &eventSinkSpy{}
			rs := newTestRunState(t, sink, "localhost")
			rs.ParsedFlags.CheckMode = tc.check
			failure := &exchange.TaskResponse{Type: exchange.Failed, Assignments: map[string]any{"partial": true}}
			report := &Report{Failed: mustCondition(t, "false"), Changed: mustCondition(t, ".failed")}
			task := &Task{Module: queryStub{failure: failure}, Report: report, Save: "result"}

			err := task.Run(t.Context(), rs)
			rs.Stop()

			if err != nil {
				t.Fatal(err)
			}
			got := rs.Runtime["localhost"]["result"].(map[string]any)
			if got["failed"] != false || got["changed"] != true {
				t.Errorf("result = %v, want failure cleared and changed judged on the raw result", got)
			}
			if _, ok := rs.Runtime["localhost"]["partial"]; ok || got["partial"] != nil {
				t.Errorf("result = %v, want no assignments from incomplete discovery", got)
			}
			if failed := taskFailedEventsFor(sink, "localhost"); len(failed) != 0 {
				t.Errorf("failures = %+v, want none", failed)
			}
		})
	}

	for _, tc := range []struct {
		name  string
		check bool
	}{
		{name: "cleared failure keeps facts"},
		{name: "cleared preview keeps facts", check: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The kernel read succeeds before the hostname read fails.
			dir := t.TempDir()
			for name, script := range map[string]string{"uname": "echo 'Linux 6.1 x86_64'", "hostname": "exit 1"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PATH", dir+":/usr/bin:/bin")
			rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
			rs.ParsedFlags.CheckMode = tc.check
			rs.Runtime["localhost"]["gear_facts"] = map[string]any{"hostname": "earlier"}
			ts := mustDecodeTasks(t, "- !facts {gather: [hostname, arch], report: {failed: false}, save: result}")

			err := ts.Run(t.Context(), rs)

			if err != nil {
				t.Fatal(err)
			}
			facts := rs.Runtime["localhost"]["gear_facts"].(map[string]any)
			if len(facts) != 1 || facts["hostname"] != "earlier" {
				t.Errorf("gear_facts = %v, want the last complete map", facts)
			}
			if got := rs.Runtime["localhost"]["result"].(map[string]any); got["failed"] != false || got["arch"] != nil {
				t.Errorf("result = %v, want the failure cleared and no partial facts", got)
			}
		})
	}

	t.Run("missing changed field", func(t *testing.T) {
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		task := shellReportTask(t, "exit 1", &Report{Changed: mustCondition(t, ".missing")})
		task.And = &modules.And{Errors: modules.ErrorsIgnore}

		err := task.Run(t.Context(), rs)

		if err == nil {
			t.Error("Task.Run ignored a missing report field")
		}
	})

	t.Run("report hides failure", func(t *testing.T) {
		sink := &eventSinkSpy{}
		rs := newTestRunState(t, sink, "solo")
		ts := mustDecodeTasks(t, `- !shell {cmd: exit 7, report: {failed: false}, save: result}`)

		err := ts.Run(t.Context(), rs)
		rs.Stop()

		if err != nil {
			t.Errorf("Run = %v, want nil", err)
		}
		if len(rs.Status.FailedHosts) != 0 {
			t.Errorf("failed hosts = %v, want none", rs.Status.FailedHosts)
		}
		result, _ := rs.Status.HostVariables["solo"]["result"].(map[string]any)
		if result["failed"] != false || result["rc"] != 7 {
			t.Errorf("result = %v, want exit code 7 accepted", result)
		}
		if failed := taskFailedEventsFor(sink, "solo"); len(failed) != 0 {
			t.Errorf("failures = %+v, want none", failed)
		}
	})
}

func TestReportPreview(t *testing.T) {
	for _, tc := range []struct {
		name, expr         string
		changed, uncertain bool
		skip_reason        any
	}{
		{name: "false", expr: "false"},
		{name: ".missing", expr: ".missing", changed: true, uncertain: true, skip_reason: "check_mode"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
			rs.ParsedFlags.CheckMode = true
			task := &Task{Module: queryStub{verdict: exchange.NeedsModification}, Report: &Report{Changed: mustCondition(t, tc.expr)}, Save: "result"}

			err := task.Run(t.Context(), rs)

			if err != nil {
				t.Fatal(err)
			}
			got := rs.Runtime["localhost"]["result"].(map[string]any)
			message, _ := got["msg"].(string)
			if got["state"] != "original" || got["changed"] != tc.changed || strings.Contains(message, "uncertain") != tc.uncertain {
				t.Errorf("preview = %v, want original state changed=%t uncertain=%t", got, tc.changed, tc.uncertain)
			}
			if tc.skip_reason != nil && (got["skipped"] != true || got["check_mode"] != true || got["skip_reason"] != tc.skip_reason) {
				t.Errorf("preview = %v, want skipped under check_mode", got)
			}
		})
	}
}
