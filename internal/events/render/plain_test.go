package render

import (
	"bytes"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/events"
)

func TestPlainVerbosity(t *testing.T) {
	stream := []events.Event{
		events.TaskBanner{Task: "install nginx"},
		events.TaskStatus{
			Host: "h1", Verdict: events.VerdictChanged, Changes: []string{"mode"},
			Command: "stat /etc/passwd", Stdout: "status out", Stderr: "status warn",
		},
		events.TaskCheckStatus{Host: "h1", Verdict: events.CheckNeedsModification, Changes: []string{"owner"}},
		events.TaskFailed{Host: "h1", Message: "exit code 42", Command: "false", Stdout: "partial output", Stderr: "boom"},
	}
	always := []string{"TASK [install nginx]", "h1: changed (mode)", "FAILED: exit code 42", "$ false", "stdout: partial output", "stderr: boom"}
	for _, tc := range []struct {
		name   string
		level  int
		shown  []string
		hidden []string
	}{
		{name: "level 0", level: 0, hidden: []string{"ignored", "stat /etc/passwd", "needs_modification", "status out", "status warn"}},
		{name: "level 1", level: 1, shown: []string{"$ stat /etc/passwd"}, hidden: []string{"needs_modification", "status out", "status warn"}},
		{name: "level 2", level: 2, shown: []string{"$ stat /etc/passwd", "check needs_modification (owner)"}, hidden: []string{"status out", "status warn"}},
		{name: "level 3", level: 3, shown: []string{"$ stat /etc/passwd", "check needs_modification (owner)", "stdout: status out", "stderr: status warn"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := renderEvents(t, tc.level, stream...)

			for _, want := range append(tc.shown, always...) {
				if !strings.Contains(out, want) {
					t.Errorf("output = %q, want %q", out, want)
				}
			}
			for _, hidden := range tc.hidden {
				if strings.Contains(out, hidden) {
					t.Errorf("output = %q, want no %q", out, hidden)
				}
			}
		})
	}
}

func TestPlainEvents(t *testing.T) {
	t.Run("exact transcript", func(t *testing.T) {
		var out, warnings bytes.Buffer
		p := NewPlain(&out, &warnings, 0)
		stream := []events.Event{
			events.TaskBanner{Task: "next"},
			events.TaskStatus{Host: "slow", Task: "previous", Role: "web"},
			events.TaskEcho{Host: "h1", Task: "next", Message: "hello world"},
			events.TaskDebug{Host: "h1", Task: "next", Message: "cpu count is 4"},
			events.TaskFailed{Host: "h1", Task: "next", Message: "boom", Ignored: true},
			events.NotificationPreview{Host: "a", Name: "reload", Potential: true},
			events.NotificationPreview{Host: "b", Name: "reload"},
			events.Warning{Message: "duplicate variable"},
			events.Summary{Counts: map[string]events.HostCounts{"h1": {OK: 1, Changed: 2, Skipped: 1, Potential: 2}}},
		}

		for _, event := range stream {
			p.Handle(events.Envelope{Event: event})
		}

		want := `TASK [next]
  slow [web/previous]: ok
  h1: hello world
  h1: FAILED (ignored): boom
  a: potential notification "reload"
  b: predicted notification "reload"
SUMMARY
  h1                   ok=1 changed=2 failed=0 skipped=1 potential=2
`
		if out.String() != want {
			t.Errorf("output = %q, want %q", out.String(), want)
		}
		if want := "warning: duplicate variable\n"; warnings.String() != want {
			t.Errorf("warnings = %q, want %q", warnings.String(), want)
		}
	})
}

func TestCapturePresentation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status events.TaskStatus
		want   string
	}{
		{
			name: "both streams truncated",
			status: events.TaskStatus{
				Stdout: "out", Stderr: "err",
				Truncation: events.Truncation{StdoutDiscarded: 34464, StderrDiscarded: 4464},
			},
			want: "    stdout: out\n    ... [stdout truncated 34464 bytes]\n    stderr: err\n    ... [stderr truncated 4464 bytes]\n",
		},
		{
			name:   "notice written by the command",
			status: events.TaskStatus{Stdout: "... [stdout truncated 9 bytes]"},
			want:   "    stdout: ... [stdout truncated 9 bytes]\n",
		},
		{
			name:   "split character",
			status: events.TaskStatus{Stdout: "a\xe2\x82", Truncation: events.Truncation{StdoutDiscarded: 1}},
			want:   "    stdout: a\uFFFD\n    ... [stdout truncated 1 bytes]\n",
		},
		{
			name: "intentional discard",
			status: events.TaskStatus{
				Stderr:     "err",
				Truncation: events.Truncation{StdoutDiscarded: 9, StdoutOmitted: true},
			},
			want: "    stderr: err\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.status.Host = "h1"

			out := renderEvents(t, 3, tc.status)

			if want := "  h1: ok\n" + tc.want; out != want {
				t.Errorf("output = %q, want %q", out, want)
			}
		})
	}
}
