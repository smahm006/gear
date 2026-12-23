package render

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/events"
)

func renderEvents(t *testing.T, verbosity int, evts ...events.Event) string {
	t.Helper()
	var buf bytes.Buffer
	p := NewPlain(&buf, &buf, verbosity)
	for _, e := range evts {
		p.Handle(events.Envelope{Time: time.Unix(0, 0), Event: e})
	}
	return buf.String()
}

func TestPlainLevelZeroShowsBannersAndStatus(t *testing.T) {
	out := renderEvents(t, 0,
		events.TaskBanner{Task: "install nginx"},
		events.TaskStatus{Host: "h1", Verdict: events.VerdictChanged, Changes: []string{"mode"}},
	)
	if !strings.Contains(out, "TASK [install nginx]") {
		t.Errorf("output missing task banner: %q", out)
	}
	if !strings.Contains(out, "h1: changed (mode)") {
		t.Errorf("output missing host status: %q", out)
	}
}

func TestPlainLevelZeroHidesCommand(t *testing.T) {
	out := renderEvents(t, 0, events.TaskStatus{Host: "h1", Verdict: events.VerdictOK, Command: "stat /etc/passwd"})
	if strings.Contains(out, "stat /etc/passwd") {
		t.Errorf("level 0 output should not include the command: %q", out)
	}
}

func TestPlainVShowsCommand(t *testing.T) {
	out := renderEvents(t, 1, events.TaskStatus{Host: "h1", Verdict: events.VerdictOK, Command: "stat /etc/passwd"})
	if !strings.Contains(out, "stat /etc/passwd") {
		t.Errorf("-v output should include the command: %q", out)
	}
}

func TestPlainVVShowsCheckStatus(t *testing.T) {
	check := events.TaskCheckStatus{Host: "h1", Verdict: events.CheckNeedsModification, Changes: []string{"mode"}}

	out0 := renderEvents(t, 1, check)
	if strings.Contains(out0, "h1") {
		t.Errorf("-v output should not include the check verdict: %q", out0)
	}

	out2 := renderEvents(t, 2, check)
	if !strings.Contains(out2, "needs_modification") || !strings.Contains(out2, "mode") {
		t.Errorf("-vv output should include the check verdict and changed fields: %q", out2)
	}
}

func TestPlainVVVShowsOutput(t *testing.T) {
	status := events.TaskStatus{Host: "h1", Verdict: events.VerdictOK, Stdout: "hello", Stderr: "warn"}

	out2 := renderEvents(t, 2, status)
	if strings.Contains(out2, "hello") || strings.Contains(out2, "warn") {
		t.Errorf("-vv output should not include stdout/stderr: %q", out2)
	}

	out3 := renderEvents(t, 3, status)
	if !strings.Contains(out3, "hello") || !strings.Contains(out3, "warn") {
		t.Errorf("-vvv output should include stdout and stderr: %q", out3)
	}
}

func TestPlainFailureRendersFullAtEveryLevel(t *testing.T) {
	failed := events.TaskFailed{
		Host:    "h1",
		Message: "exit code 42",
		Command: "false",
		Stdout:  "partial output",
		Stderr:  "boom",
	}
	for level := 0; level <= 3; level++ {
		out := renderEvents(t, level, failed)
		for _, want := range []string{"FAILED", "exit code 42", "false", "partial output", "boom"} {
			if !strings.Contains(out, want) {
				t.Errorf("level %d: output missing %q: %q", level, want, out)
			}
		}
	}
}

func TestPlainIgnoredFailureIsMarkedDistinctlyFromFatal(t *testing.T) {
	fatal := renderEvents(t, 0, events.TaskFailed{Host: "h1", Message: "boom"})
	if !strings.Contains(fatal, "FAILED:") || strings.Contains(fatal, "ignored") {
		t.Errorf("a fatal failure must render plain FAILED, not ignored: %q", fatal)
	}

	ignored := renderEvents(t, 0, events.TaskFailed{Host: "h1", Message: "boom", Ignored: true})
	if !strings.Contains(ignored, "FAILED") || !strings.Contains(ignored, "ignored") {
		t.Errorf("an ignored failure must still say FAILED and mark itself ignored: %q", ignored)
	}
}

func TestPlainSummary(t *testing.T) {
	out := renderEvents(t, 0, events.Summary{
		Counts: map[string]events.HostCounts{
			"h1": {OK: 1, Changed: 2, Failed: 0, Skipped: 0},
		},
	})
	if !strings.Contains(out, "SUMMARY") {
		t.Errorf("output missing SUMMARY header: %q", out)
	}
	if !strings.Contains(out, "h1") || !strings.Contains(out, "ok=1") || !strings.Contains(out, "changed=2") {
		t.Errorf("output missing summary counts: %q", out)
	}
}

// TestPlainSummaryShowsPotentialDistinctFromSkipped proves D6: the
// summary line surfaces potential separately from skipped, so an operator
// can tell an unresolved shell preview's notification from an ordinary
// skip at a glance.
func TestPlainSummaryShowsPotentialDistinctFromSkipped(t *testing.T) {
	out := renderEvents(t, 0, events.Summary{
		Counts: map[string]events.HostCounts{
			"h1": {Skipped: 1, Potential: 2},
		},
	})
	if !strings.Contains(out, "skipped=1") || !strings.Contains(out, "potential=2") {
		t.Errorf("output missing distinct skipped/potential counts: %q", out)
	}
}

func TestPlainEchoIsVisibleAtLevelZero(t *testing.T) {
	out := renderEvents(t, 0, events.TaskEcho{Host: "h1", Message: "hello world"})
	if !strings.Contains(out, "h1: hello world") {
		t.Errorf("level 0 output missing echo message: %q", out)
	}
}

func TestPlainDebugHiddenBelowV(t *testing.T) {
	out := renderEvents(t, 0, events.TaskDebug{Host: "h1", Vars: map[string]interface{}{"env": "prod"}})
	if out != "" {
		t.Errorf("level 0 output should not include debug: %q", out)
	}
}

func TestPlainDebugShowsSelectedVarsAtV(t *testing.T) {
	out := renderEvents(t, 1, events.TaskDebug{Host: "h1", Vars: map[string]interface{}{"env": "prod", "count": 3}})
	if !strings.Contains(out, "h1: DEBUG") {
		t.Errorf("-v output missing debug banner: %q", out)
	}
	if !strings.Contains(out, "env: prod") || !strings.Contains(out, "count: 3") {
		t.Errorf("-v output missing selected vars: %q", out)
	}
}

func TestPlainDebugShowsMsgAtV(t *testing.T) {
	out := renderEvents(t, 1, events.TaskDebug{Host: "h1", Message: "cpu count is 4"})
	if !strings.Contains(out, "cpu count is 4") {
		t.Errorf("-v output missing debug message: %q", out)
	}
}

func TestPlainIdentifiesLateResults(t *testing.T) {
	out := renderEvents(t, 0, events.TaskBanner{Task: "next"}, events.TaskStatus{Host: "slow", Task: "previous", Role: "web"})
	if !strings.Contains(out, "slow [web/previous]: ok") {
		t.Errorf("late result missing its task in %q", out)
	}
}

func TestPlainRoutesWarningsSeparately(t *testing.T) {
	var out, warnings bytes.Buffer
	p := NewPlain(&out, &warnings, 0)
	p.Handle(events.Envelope{Event: events.Warning{Message: "duplicate variable"}})
	if out.Len() != 0 || warnings.String() != "warning: duplicate variable\n" {
		t.Errorf("output = %q, warnings = %q", out.String(), warnings.String())
	}
}

func TestPlainNotificationPreview(t *testing.T) {
	out := renderEvents(t, 0, events.NotificationPreview{Host: "a", Name: "reload", Potential: true}, events.NotificationPreview{Host: "b", Name: "reload"})
	for _, want := range []string{`a: potential notification "reload"`, `b: predicted notification "reload"`} {
		if !strings.Contains(out, want) {
			t.Errorf("output = %q, want %q", out, want)
		}
	}
}
