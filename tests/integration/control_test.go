//go:build integration

package integration_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/events/render"
)

// TestControlsWithRemoteData combines facts and a shell result with set,
// assert, echo, debug and fail, in both normal and check mode.
func TestControlsWithRemoteData(t *testing.T) {
	forBothOrders(t, func(t *testing.T, f fixture) {
		for _, check := range []bool{false, true} {
			var args []string
			if check {
				args = []string{"--check"}
			}
			got := f.run(t, "testdata/control.yml", args...)
			for _, host := range sources {
				// The container hostname equals its inventory name.
				inspect := one[events.TaskDebug](t, got, host, "inspect").Vars
				facts, _ := inspect["gear_facts"].(map[string]any)
				if len(facts) != 3 || facts["hostname"] != host || facts["os_type"] != "linux" || facts["os_release_major"] != "13" {
					t.Errorf("%s check=%t facts = %v", host, check, facts)
				}
				if inspect["gear_check_mode"] != check {
					t.Errorf("%s gear_check_mode = %#v, want %t", host, inspect["gear_check_mode"], check)
				}
				if gathered := saved(t, got, host, "inspect", "gathered"); gathered["changed"] != false || gathered["hostname"] != host {
					t.Errorf("%s check=%t gathered = %v", host, check, gathered)
				}

				if e := one[events.TaskEcho](t, got, host, "announce"); e.Message != host+" "+f.dirs[host] {
					t.Errorf("%s echo = %q", host, e.Message)
				}
				if e := one[events.TaskStatus](t, got, host, "platform"); e.Verdict != events.VerdictOK {
					t.Errorf("%s assert = %v, want ok", host, e.Verdict)
				}
				persisted := host
				if !check {
					persisted += " 8 node " + host
					derived := one[events.TaskDebug](t, got, host, "derived").Vars
					if derived["workers"] != int64(8) || derived["settings.enabled"] != true || derived["settings.label"] != "node "+host {
						t.Errorf("%s derived = %#v, want typed values", host, derived)
					}
				}
				if e := one[events.TaskDebug](t, got, host, "persisted"); e.Message != persisted {
					t.Errorf("%s check=%t persisted = %q, want %q", host, check, e.Message, persisted)
				}
			}
			failed := one[events.TaskFailed](t, got, "web02", "reject")
			if failed.Message != "web02 is not allowed" || !failed.Ignored {
				t.Errorf("check=%t reject = %+v", check, failed)
			}
			if e := one[events.TaskStatus](t, got, "web01", "reject"); e.Verdict != events.VerdictSkipped {
				t.Errorf("check=%t web01 reject = %v, want skipped", check, e.Verdict)
			}
			assertDebugVisibility(t, got)
		}
	})
}

// assertDebugVisibility replays a run through the plain renderer: echo is
// always shown, debug only from -v.
func assertDebugVisibility(t *testing.T, got transcript) {
	t.Helper()
	for verbosity, want := range []bool{false, true} {
		var out, warnings bytes.Buffer
		sink := render.NewPlain(&out, &warnings, verbosity)
		for _, env := range got.all {
			sink.Handle(env)
		}
		text := out.String()
		if !strings.Contains(text, "announce") {
			t.Errorf("verbosity %d hides echo:\n%s", verbosity, text)
		}
		if shown := strings.Contains(text, "persisted"); shown != want {
			t.Errorf("verbosity %d shows debug = %t, want %t:\n%s", verbosity, shown, want, text)
		}
	}
}

// TestControlsNeedNoSSH points the inventory at a closed port. Local
// controls must succeed there while !facts, which needs the host, fails.
func TestControlsNeedNoSSH(t *testing.T) {
	forBothOrders(t, func(t *testing.T, f fixture) {
		f.cfg.SSHKeyPath += ".missing"
		f.hosts = "targets:\n  hosts:\n    offline:\n      vars: {gear_ssh_hostname: \"127.0.0.1\", gear_ssh_port: \"1\"}\n"

		got := f.run(t, "testdata/control_local.yml")
		if e := one[events.TaskEcho](t, got, "offline", "announce"); e.Message != "answer 42" {
			t.Errorf("echo = %q", e.Message)
		}
		if e := one[events.TaskFailed](t, got, "offline", "reject"); e.Message != "fail: explicit failure" {
			t.Errorf("fail = %+v", e)
		}

		if _, err := f.try(t, "testdata/control_dial.yml"); err == nil {
			t.Error("facts succeeded on an unreachable host")
		}
	})
}
