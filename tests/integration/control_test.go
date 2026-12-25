//go:build integration

package integration_test

import (
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/events"
)

func TestControlsWithRemoteData(t *testing.T) {
	for _, mode := range []struct {
		name  string
		check bool
	}{
		{name: "apply", check: false},
		{name: "preview", check: true},
	} {
		t.Run(mode.name, func(t *testing.T) {
			forBothOrdersShared(t, func(t *testing.T, c coordination) {
				const book = "testdata/control/test_controls_with_remote_data.yaml"

				var got transcript
				if mode.check {
					// The preview skips cpus, so its output cannot be consumed.
					got = c.failEverywhere(t, book, "consume", "--check")
				} else {
					got = c.run(t, book)
				}

				for _, host := range sources {
					// The container hostname equals its inventory name.
					inspect := one[events.TaskDebug](t, got, host, "inspect").Vars
					facts, _ := inspect["gear_facts"].(map[string]any)
					if len(facts) != 3 || facts["hostname"] != host || facts["os_type"] != "linux" || facts["os_release_major"] != "13" {
						t.Errorf("%s facts = %v", host, facts)
					}
					if inspect["gear_check_mode"] != mode.check {
						t.Errorf("%s gear_check_mode = %#v, want %t", host, inspect["gear_check_mode"], mode.check)
					}
					for _, task := range []string{"inspect", "recalled"} {
						if gathered := saved(t, got, host, task, "gathered"); gathered["changed"] != false || gathered["hostname"] != host {
							t.Errorf("%s %s gathered = %v", host, task, gathered)
						}
					}

					if e := one[events.TaskEcho](t, got, host, "announce"); e.Message != host+" "+c.dirs[host] {
						t.Errorf("%s echo = %q", host, e.Message)
					}
					if e := one[events.TaskStatus](t, got, host, "platform"); e.Verdict != events.VerdictOK {
						t.Errorf("%s assert = %v, want ok", host, e.Verdict)
					}

					persisted := host + " " + host + " on " + host
					if mode.check {
						failed := one[events.TaskFailed](t, got, host, "consume")
						if !strings.Contains(failed.Message, "cpu.out is unavailable because the producing task was skipped") {
							t.Errorf("%s consume = %q", host, failed.Message)
						}
					} else {
						persisted += " 8 node " + host
						derived := one[events.TaskDebug](t, got, host, "derived").Vars
						if derived["workers"] != int64(8) || derived["settings.enabled"] != true || derived["settings.label"] != "node "+host {
							t.Errorf("%s derived = %#v, want typed values", host, derived)
						}
						// Both hosts report 4. Stderr identifies the source across plays.
						cpu := saved(t, got, host, "recalled", "cpu")
						if stdout(cpu) != "4" || cpu["err"] != host+"\n" {
							t.Errorf("%s recalled cpu = %v, want stdout 4 and stderr %q", host, cpu, host+"\n")
						}
						if e := one[events.TaskEcho](t, got, host, "consume"); e.Message != "4" {
							t.Errorf("%s consume = %q, want 4", host, e.Message)
						}
					}
					if e := one[events.TaskDebug](t, got, host, "persisted"); e.Message != persisted {
						t.Errorf("%s persisted = %q, want %q", host, e.Message, persisted)
					}

					discovered := saved(t, got, host, "full", "discovered")
					for name, want := range map[string]string{
						"os_type":          "linux",
						"os_flavor":        "debian",
						"os_family":        "debian",
						"os_release":       "13",
						"os_release_major": "13",
						"hostname":         host,
					} {
						if discovered[name] != want {
							t.Errorf("%s discovered %s = %#v, want %q", host, name, discovered[name], want)
						}
					}
					if arch, _ := discovered["arch"].(string); arch == "" {
						t.Errorf("%s discovered arch = %#v, want the container's architecture", host, discovered["arch"])
					}
				}

				failed := one[events.TaskFailed](t, got, "web02", "reject")
				if failed.Message != "web02 is not allowed" || !failed.Ignored {
					t.Errorf("reject = %+v", failed)
				}
				if e := one[events.TaskStatus](t, got, "web01", "reject"); e.Verdict != events.VerdictSkipped {
					t.Errorf("web01 reject = %v, want skipped", e.Verdict)
				}
			})
		})
	}
}
