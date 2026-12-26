//go:build integration

package integration_test

import (
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/events"
)

func TestShellContract(t *testing.T) {
	forBothOrders(t, func(t *testing.T, f fixture) {
		got := f.failEverywhere(t, "testdata/shell/test_shell_contract.yaml", "exhausted")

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
			for name, got := range map[string]struct{ data, fill string }{
				"stdout": {data: bounded.Stdout, fill: "o"},
				"stderr": {data: bounded.Stderr, fill: "e"},
			} {
				if got.data != strings.Repeat(got.fill, 64*1024) {
					t.Errorf("%s bounded %s: %d bytes ending %q", host, name, len(got.data), got.data[max(0, len(got.data)-40):])
				}
			}
			if want := (events.Truncation{StdoutDiscarded: 34464, StderrDiscarded: 4464}); bounded.Truncation != want {
				t.Errorf("%s bounded truncation = %+v, want %+v", host, bounded.Truncation, want)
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

			exhausted := one[events.TaskFailed](t, got, host, "exhausted")
			if exhausted.RC != 7 || exhausted.Stderr != "broken\n" || exhausted.Ignored {
				t.Errorf("%s exhausted = %+v, want rc 7 failure", host, exhausted)
			}
			if n := f.exec(t, host, "grep", "-c", "attempt", f.dirs[host]+"/exhausted"); n != "2" {
				t.Errorf("%s ran the failing command %s times, want 2", host, n)
			}
			if left := f.exec(t, host, "find", f.dirs[host], "-name", "unreached"); left != "" {
				t.Errorf("%s ran a task after failing: %q", host, left)
			}
		}
	})
}

func TestShellPreview(t *testing.T) {
	forBothOrders(t, func(t *testing.T, f fixture) {
		f.untouched(t, func() {
			got := f.run(t, "testdata/shell/test_shell_contract.yaml", "--check")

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
	})
}
