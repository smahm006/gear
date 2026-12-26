//go:build integration

package integration_test

import (
	"encoding/json"
	"fmt"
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

			kept := saved(t, got, host, "results", "bounded")
			if kept["out"] != strings.Repeat("o", 64*1024) || kept["err"] != strings.Repeat("e", 64*1024) {
				t.Errorf("%s saved bounded streams hold %d and %d bytes, want 65536 captured bytes each", host, len(fmt.Sprint(kept["out"])), len(fmt.Sprint(kept["err"])))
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

func TestSensitiveShell(t *testing.T) {
	const book = "testdata/shell/test_sensitive_shell.yaml"
	const token = "synthetic-token"
	published := func(t *testing.T, got transcript) string {
		t.Helper()
		data, err := json.Marshal(got.all)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	t.Run("apply", func(t *testing.T) {
		forBothOrders(t, func(t *testing.T, f fixture) {
			got := f.run(t, book)

			if strings.Contains(published(t, got), token) {
				t.Error("a subscriber received the sensitive value")
			}
			for _, host := range sources {
				secret := one[events.TaskStatus](t, got, host, "generate")
				if secret.Stdout != "" || secret.Stderr != strings.Repeat("e", 64*1024) {
					t.Errorf("%s generate shows %d stdout and %d stderr bytes, want only bounded stderr", host, len(secret.Stdout), len(secret.Stderr))
				}
				if want := (events.Truncation{StderrDiscarded: 4464}); secret.Truncation != want {
					t.Errorf("%s generate truncation = %+v, want %+v", host, secret.Truncation, want)
				}
				if e := one[events.TaskStatus](t, got, host, "consume"); e.Stdout != "********" {
					t.Errorf("%s consume stdout = %q, want it masked", host, e.Stdout)
				}
				if e := one[events.TaskEcho](t, got, host, "recall"); e.Message != "********" {
					t.Errorf("%s recall = %q, want it masked in a later play", host, e.Message)
				}
				if used := f.exec(t, host, "cat", f.dirs[host]+"/used"); used != token {
					t.Errorf("%s used = %q, want the saved value unchanged", host, used)
				}
				if ran := f.exec(t, host, "cat", f.dirs[host]+"/ran"); ran != "run" {
					t.Errorf("%s generate ran as %q, want once", host, ran)
				}
			}
		})
	})

	t.Run("preview", func(t *testing.T) {
		forBothOrders(t, func(t *testing.T, f fixture) {
			f.untouched(t, func() {
				got := f.run(t, book, "--check")

				if strings.Contains(published(t, got), token) {
					t.Error("a subscriber received the previewed command")
				}
				for _, host := range sources {
					e := one[events.TaskCheckStatus](t, got, host, "generate")
					if e.Verdict != events.CheckWouldExecute || len(e.Changes) != 0 {
						t.Errorf("%s preview = %+v, want would_execute without changes", host, e)
					}
				}
			})
		})
	})
}
