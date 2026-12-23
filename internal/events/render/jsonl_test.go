package render

import (
	"bufio"
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/events"
)

func TestJSONLRoundTrips(t *testing.T) {
	start := time.Unix(1000, 0)
	var buf bytes.Buffer
	j := NewJSONL(&buf, "run-123", start, 0)

	j.Handle(events.Envelope{Time: start, Event: events.PlaybookStart{Playbook: "site.yml"}})
	j.Handle(events.Envelope{Time: start, Event: events.PlayStart{Play: "web"}})
	j.Handle(events.Envelope{Time: start.Add(5 * time.Second), Event: events.TaskBanner{Task: "install nginx"}})
	j.Handle(events.Envelope{
		Time: start.Add(6 * time.Second),
		Event: events.TaskStatus{
			Host: "h1", Task: "install nginx", Verdict: events.VerdictChanged,
			Changes: []string{"mode"}, Command: "touch /tmp/x", RC: 0,
		},
	})
	j.Handle(events.Envelope{
		Time:  start.Add(7 * time.Second),
		Event: events.Summary{Counts: map[string]events.HostCounts{"h1": {Changed: 1}}},
	})

	lines := parseLines(t, &buf)
	if len(lines) != 5 {
		t.Fatalf("got %d lines, want 5", len(lines))
	}

	for _, l := range lines {
		if l.RunID != "run-123" {
			t.Errorf("line %q: RunID = %q, want run-123", l.Kind, l.RunID)
		}
	}

	status := lines[3]
	if status.Kind != "task_status" {
		t.Fatalf("lines[3].Kind = %q, want task_status", status.Kind)
	}
	if status.Playbook != "site.yml" || status.Play != "web" {
		t.Errorf("task_status line missing stamped context: %+v", status)
	}
	if status.Host != "h1" || status.Task != "install nginx" || status.Verdict != "changed" {
		t.Errorf("task_status line = %+v, want host h1, task install nginx, verdict changed", status)
	}
	if status.Elapsed != 6 {
		t.Errorf("task_status Elapsed = %v, want 6", status.Elapsed)
	}
	if status.RC == nil || *status.RC != 0 {
		t.Errorf("task_status RC = %v, want pointer to 0", status.RC)
	}

	summary := lines[4]
	if summary.Kind != "summary" {
		t.Fatalf("lines[4].Kind = %q, want summary", summary.Kind)
	}
	if summary.Counts["h1"].Changed != 1 {
		t.Errorf("summary Counts[h1].Changed = %d, want 1", summary.Counts["h1"].Changed)
	}
}

func TestJSONLHostConnectFailedCarriesError(t *testing.T) {
	var buf bytes.Buffer
	j := NewJSONL(&buf, "run-1", time.Unix(0, 0), 0)
	j.Handle(events.Envelope{
		Time:  time.Unix(0, 0),
		Event: events.HostConnectFailed{Host: "h1", Err: errString("dial tcp: refused")},
	})

	lines := parseLines(t, &buf)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1", len(lines))
	}
	if lines[0].Error != "dial tcp: refused" {
		t.Errorf("Error = %q, want %q", lines[0].Error, "dial tcp: refused")
	}
}

func TestJSONLTaskFailedCarriesIgnored(t *testing.T) {
	var buf bytes.Buffer
	j := NewJSONL(&buf, "run-1", time.Unix(0, 0), 0)
	j.Handle(events.Envelope{
		Time:  time.Unix(0, 0),
		Event: events.TaskFailed{Host: "h1", Message: "boom", Ignored: true},
	})

	lines := parseLines(t, &buf)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1", len(lines))
	}
	if !lines[0].Ignored {
		t.Error("Ignored = false, want true - and.errors: ignore must be visible in the log line")
	}
}

func TestJSONLEchoAlwaysEmitted(t *testing.T) {
	var buf bytes.Buffer
	j := NewJSONL(&buf, "run-1", time.Unix(0, 0), 0)
	j.Handle(events.Envelope{Event: events.TaskEcho{Host: "h1", Message: "hi"}})

	lines := parseLines(t, &buf)
	if len(lines) != 1 || lines[0].Kind != "task_echo" || lines[0].Message != "hi" {
		t.Fatalf("lines = %+v, want one task_echo line with message hi", lines)
	}
}

func TestJSONLDebugSuppressedBelowV(t *testing.T) {
	var buf bytes.Buffer
	j := NewJSONL(&buf, "run-1", time.Unix(0, 0), 0)
	j.Handle(events.Envelope{Event: events.TaskDebug{Host: "h1", Vars: map[string]interface{}{"env": "prod"}}})

	if lines := parseLines(t, &buf); len(lines) != 0 {
		t.Fatalf("lines = %+v, want none below -v", lines)
	}
}

func TestJSONLDebugEmittedAtV(t *testing.T) {
	var buf bytes.Buffer
	j := NewJSONL(&buf, "run-1", time.Unix(0, 0), 1)
	j.Handle(events.Envelope{Event: events.TaskDebug{Host: "h1", Vars: map[string]interface{}{"env": "prod"}}})

	lines := parseLines(t, &buf)
	if len(lines) != 1 || lines[0].Kind != "task_debug" {
		t.Fatalf("lines = %+v, want one task_debug line", lines)
	}
	if lines[0].Vars["env"] != "prod" {
		t.Errorf("Vars[env] = %v, want prod", lines[0].Vars["env"])
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func parseLines(t *testing.T, buf *bytes.Buffer) []line {
	t.Helper()
	var lines []line
	scanner := bufio.NewScanner(buf)
	for scanner.Scan() {
		var l line
		if err := json.Unmarshal(scanner.Bytes(), &l); err != nil {
			t.Fatalf("Unmarshal(%q) error = %v", scanner.Text(), err)
		}
		lines = append(lines, l)
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scanner error = %v", err)
	}
	return lines
}

func TestJSONLInterleavedRoles(t *testing.T) {
	var buf bytes.Buffer
	j := NewJSONL(&buf, "run", time.Time{}, 0)
	for _, event := range []events.Event{
		events.RoleStart{Role: "first"},
		events.RoleStart{Role: "second"},
		events.TaskStatus{Host: "slow", Role: "first", Task: "install"},
		events.TaskStatus{Host: "fast", Task: "post"},
	} {
		j.Handle(events.Envelope{Event: event})
	}
	lines := parseLines(t, &buf)
	if len(lines) != 4 || lines[2].Role != "first" || lines[3].Role != "" {
		t.Errorf("interleaved roles = %+v", lines)
	}
}

// TestJSONLCheckStatusCarriesPotential proves D6: a check-mode shell
// preview whose notification could not be ruled out carries that
// uncertainty through to the log line, distinct from an ordinary
// omitted-field preview.
func TestJSONLCheckStatusCarriesPotential(t *testing.T) {
	var buf bytes.Buffer
	j := NewJSONL(&buf, "run-1", time.Unix(0, 0), 0)
	j.Handle(events.Envelope{Event: events.TaskCheckStatus{Host: "h1", Verdict: events.CheckWouldExecute, Potential: true}})

	lines := parseLines(t, &buf)
	if len(lines) != 1 || lines[0].Kind != "task_check_status" || !lines[0].Potential {
		t.Fatalf("lines = %+v, want one task_check_status line with potential=true", lines)
	}
}

func TestJSONLSummaryCarriesPotentialCount(t *testing.T) {
	var buf bytes.Buffer
	j := NewJSONL(&buf, "run-1", time.Unix(0, 0), 0)
	j.Handle(events.Envelope{Event: events.Summary{Counts: map[string]events.HostCounts{"h1": {Potential: 1}}}})

	lines := parseLines(t, &buf)
	if len(lines) != 1 || lines[0].Counts["h1"].Potential != 1 {
		t.Fatalf("lines = %+v, want summary Counts[h1].Potential = 1", lines)
	}
}

func TestJSONLSkipHasNoExitStatus(t *testing.T) {
	var buf bytes.Buffer
	j := NewJSONL(&buf, "run", time.Time{}, 0)
	j.Handle(events.Envelope{Event: events.TaskStatus{Verdict: events.VerdictSkipped}})
	if got := parseLines(t, &buf)[0]; got.RC != nil {
		t.Errorf("skipped task rc = %d, want omitted", *got.RC)
	}
}

func TestInterleavedControlOutput(t *testing.T) {
	stream := []events.Event{
		events.PlayStart{Play: "deploy"},
		events.TaskBanner{Role: "web", Task: "inspect", Debug: true},
		events.TaskBanner{Role: "db", Task: "announce"},
		events.TaskEcho{Host: "fast", Role: "db", Task: "announce", Iteration: 1, Message: "ready"},
		events.TaskDebug{Host: "slow", Role: "web", Task: "inspect", Iteration: 2, Vars: map[string]any{"enabled": true}},
	}
	for level := 0; level <= 3; level++ {
		plain := renderEvents(t, level, stream...)
		var buf bytes.Buffer
		sink := NewJSONL(&buf, "review", time.Time{}, level)
		for _, event := range stream {
			sink.Handle(events.Envelope{Event: event})
		}
		lines := parseLines(t, &buf)
		if !strings.Contains(plain, "fast [iteration 1]: ready") {
			t.Errorf("plain(%d) missing echo: %q", level, plain)
		}
		if level == 0 {
			if strings.Contains(plain, "inspect") || strings.Contains(plain, "enabled") || len(lines) != 3 || lines[2].Kind != "task_echo" {
				t.Errorf("default output = %q, %+v, want only play, echo banner and echo", plain, lines)
			}
			continue
		}
		if !strings.Contains(plain, "TASK [inspect]") || !strings.Contains(plain, "slow [web/inspect] [iteration 2]: DEBUG") || !strings.Contains(plain, "enabled: true") {
			t.Errorf("plain(%d) lost debug context: %q", level, plain)
		}
		if len(lines) != 5 {
			t.Fatalf("JSONL(%d) = %+v, want five records", level, lines)
		}
		echo, debug := lines[3], lines[4]
		if echo.Play != "deploy" || echo.Host != "fast" || echo.Role != "db" || echo.Task != "announce" || echo.Iteration != 1 || debug.Play != "deploy" || debug.Host != "slow" || debug.Role != "web" || debug.Task != "inspect" || debug.Iteration != 2 || debug.Vars["enabled"] != true {
			t.Errorf("JSONL(%d) lost context: %+v", level, lines)
		}
	}
}

func TestJSONLNotificationPreview(t *testing.T) {
	var buf bytes.Buffer
	j := NewJSONL(&buf, "test", time.Time{}, 0)
	j.Handle(events.Envelope{Event: events.NotificationPreview{Host: "a", Name: "reload", Potential: true}})
	lines := parseLines(t, &buf)
	if len(lines) != 1 || lines[0].Kind != "notification_preview" || !lines[0].Potential || lines[0].Host != "a" || lines[0].Message != "reload" {
		t.Errorf("notification preview = %+v, want potential reload on a", lines)
	}
}

func TestJSONLDebugKeepsValuesJSONCannotRepresent(t *testing.T) {
	var buf bytes.Buffer
	sink := NewJSONL(&buf, "run", time.Now(), 1)
	sink.Handle(events.Envelope{Time: time.Now(), Event: events.TaskDebug{Host: "web", Vars: map[string]any{
		"limit": math.Inf(1),
		"ports": []any{map[any]any{80: "http"}},
	}}})
	lines := parseLines(t, &buf)
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want the debug event kept", len(lines))
	}
	want := map[string]any{"limit": "+Inf", "ports": []any{map[string]any{"80": "http"}}}
	if !reflect.DeepEqual(lines[0].Vars, want) {
		t.Errorf("vars = %v, want %v", lines[0].Vars, want)
	}
}
