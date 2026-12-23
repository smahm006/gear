//go:build integration

package integration_test

import (
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/events"
)

// TestShellContract covers exit codes, separate bounded streams, retry
// accounting, report overrides, escalation and saved results.
func TestShellContract(t *testing.T) {
	forBothOrders(t, func(t *testing.T, f fixture) {
		got := f.run(t, "testdata/shell.yml")
		for _, host := range sources {
			failed := one[events.TaskFailed](t, got, host, "streams")
			if failed.RC != 3 || failed.Stdout != "out" || failed.Stderr != "err" || !failed.Ignored {
				t.Errorf("%s streams event = %+v, want ignored rc 3 with separate streams", host, failed)
			}
			streams := saved(t, got, host, "results", "streams")
			if streams["rc"] != 3 || streams["out"] != "out" || streams["err"] != "err" || streams["failed"] != true {
				t.Errorf("%s streams = %v", host, streams)
			}

			bounded := one[events.TaskStatus](t, got, host, "bounded")
			for name, want := range map[string]struct{ got, fill, note string }{
				"stdout": {got: bounded.Stdout, fill: "o", note: "\n... [truncated 34464 bytes]"},
				"stderr": {got: bounded.Stderr, fill: "e", note: "\n... [truncated 4464 bytes]"},
			} {
				if want.got != strings.Repeat(want.fill, 64*1024)+want.note {
					t.Errorf("%s bounded %s: %d bytes ending %q", host, name, len(want.got), want.got[max(0, len(want.got)-40):])
				}
			}

			retried := saved(t, got, host, "results", "retried")
			if retried["attempts"] != 3 || retried["failed"] != false || retried["rc"] != 0 {
				t.Errorf("%s retried = %v, want success on the third attempt", host, retried)
			}
			if n := f.exec(t, host, "grep", "-c", "attempt", f.dirs[host]+"/attempts"); n != "3" {
				t.Errorf("%s ran the retried command %s times, want 3", host, n)
			}

			overridden := saved(t, got, host, "results", "overridden")
			if overridden["rc"] != 1 || overridden["failed"] != false || overridden["changed"] != false {
				t.Errorf("%s overridden = %v, want rc 1 reported ok", host, overridden)
			}
			if e := one[events.TaskStatus](t, got, host, "overridden"); e.Verdict != events.VerdictOK {
				t.Errorf("%s overridden verdict = %v, want ok", host, e.Verdict)
			}

			if escalated := saved(t, got, host, "results", "escalated"); escalated["out"] != "root\n" {
				t.Errorf("%s escalated = %v, want root", host, escalated)
			}
		}
	})
}

// TestShellPreview proves --check runs no command and saves no invented
// exit status or output.
func TestShellPreview(t *testing.T) {
	forBothOrders(t, func(t *testing.T, f fixture) {
		f.untouched(t, func() {
			got := f.run(t, "testdata/shell.yml", "--check")
			for _, host := range sources {
				if e := one[events.TaskCheckStatus](t, got, host, "streams"); e.Verdict != events.CheckWouldExecute {
					t.Errorf("%s preview = %v, want would_execute", host, e.Verdict)
				}
				for _, name := range []string{"streams", "retried", "overridden", "escalated"} {
					result := saved(t, got, host, "results", name)
					if result["skipped"] != true || result["skip_reason"] != "check_mode" || result["check_mode"] != true {
						t.Errorf("%s %s = %v, want a check mode skip", host, name, result)
					}
					for _, field := range []string{"rc", "out", "err", "attempts"} {
						if value, ok := result[field]; ok {
							t.Errorf("%s %s.%s = %#v, want no synthetic value", host, name, field, value)
						}
					}
				}
			}
		})

		got := f.failEverywhere(t, "testdata/shell_output.yml", "--check")
		for _, host := range sources {
			failed := one[events.TaskFailed](t, got, host, "consume")
			if !strings.Contains(failed.Message, "cpu.out is unavailable because the producing task was skipped") {
				t.Errorf("%s consume = %q, want the unavailable diagnostic", host, failed.Message)
			}
		}
	})
}

// TestShellFailure proves exhausted retries stop the host.
func TestShellFailure(t *testing.T) {
	forBothOrders(t, func(t *testing.T, f fixture) {
		got := f.failEverywhere(t, "testdata/shell_failure.yml")
		for _, host := range sources {
			failed := one[events.TaskFailed](t, got, host, "exhausted")
			if failed.RC != 7 || failed.Stderr != "broken\n" || failed.Ignored {
				t.Errorf("%s exhausted = %+v, want rc 7 failure", host, failed)
			}
			if n := f.exec(t, host, "grep", "-c", "attempt", f.dirs[host]+"/attempts"); n != "2" {
				t.Errorf("%s ran the failing command %s times, want 2", host, n)
			}
			if left := f.exec(t, host, "find", f.dirs[host], "-name", "unreached"); left != "" {
				t.Errorf("%s ran a task after failing: %q", host, left)
			}
		}
	})
}
