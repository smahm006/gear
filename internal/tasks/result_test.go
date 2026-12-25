package tasks

import (
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/events"
)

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
