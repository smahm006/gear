//go:build system

package system_test

import (
	"slices"
	"strings"
	"testing"
)

var orders = []string{"task", "host"}

// TestDeploymentConverges takes one deployment through preview, apply,
// repeat, drift, repair preview and repair.
func TestDeploymentConverges(t *testing.T) {
	for _, order := range orders {
		t.Run(order, func(t *testing.T) {
			d := newDeployment(t)
			args := []string{"--execution-order", order}

			absent := d.state(t)
			checked := d.run(t, append(args, "--syntax-check")...)
			if checked.code != 0 || checked.stderr != "" || checked.records != nil ||
				checked.stdout != "syntax check passed: "+playbook+"\n" {
				t.Fatalf("syntax check = %+v", checked)
			}

			preview := d.run(t, append(args, "--check")...)
			assertSucceeded(t, preview)
			assertPreview(t, preview)
			if got := d.state(t); got != absent {
				t.Fatalf("syntax check or preview touched the guest:\n%s\nwas:\n%s", got, absent)
			}

			applied := d.run(t, args...)
			assertSucceeded(t, applied)
			assertChanged(t, applied, []string{
				"configuration content", "configuration file", "directory",
				"operator file", "restart service", "unit definition",
			})
			assertRestarts(t, applied, 2)
			d.assertConverged(t, "restart", "wrote", "restart")
			wantEcho := []string{
				"gear-system-test-debian12 restarted",
				"gear-system-test-debian12 restarted",
				"gear-system-test-debian12 deployed by " + d.env.User,
			}
			if got := applied.messages("task_echo"); !slices.Equal(got, wantEcho) {
				t.Errorf("echoes = %q, want %q", got, wantEcho)
			}
			for _, message := range wantEcho {
				if !strings.Contains(applied.stdout, message) {
					t.Errorf("stdout lacks %q:\n%s", message, applied.stdout)
				}
			}

			converged := d.state(t)
			repeated := d.run(t, args...)
			assertSucceeded(t, repeated)
			assertChanged(t, repeated, nil)
			assertRestarts(t, repeated, 0)
			if got := d.state(t); got != converged {
				t.Errorf("unchanged repeat touched the guest:\n%s\nwas:\n%s", got, converged)
			}

			d.sudo(t, "echo banner=tampered > "+d.root+"/app.conf && chmod 600 "+d.root+"/app.conf && "+
				"chmod 644 "+d.operatorFile+" && systemctl stop "+d.unit)
			drifted := d.state(t)

			repair_preview := d.run(t, append(args, "--check")...)
			assertSucceeded(t, repair_preview)
			assertPreview(t, repair_preview)
			if got := d.state(t); got != drifted {
				t.Fatalf("repair preview touched the guest:\n%s\nwas:\n%s", got, drifted)
			}

			repaired := d.run(t, args...)
			assertSucceeded(t, repaired)
			assertChanged(t, repaired, []string{
				"configuration content", "configuration file", "operator file", "restart service",
			})
			assertRestarts(t, repaired, 2)
			d.assertConverged(t, "restart", "wrote", "restart", "restart", "wrote", "restart")
		})
	}
}

// TestDeploymentRecovers halts a deployment part way, checks what did and
// did not happen, then converges it with a second run.
func TestDeploymentRecovers(t *testing.T) {
	for _, order := range orders {
		t.Run(order, func(t *testing.T) {
			d := newDeployment(t)
			args := []string{"--execution-order", order}

			halted := d.run(t, append(args, "--extra-vars", "halt=true")...)
			if halted.code != 1 || !strings.HasPrefix(halted.stderr, "error: ") {
				t.Fatalf("gear exit = %d, stderr %q, want a failed run\n%s", halted.code, halted.stderr, halted.stdout)
			}
			assertSummary(t, halted, 2)

			failures := halted.ofKind("task_failed")
			if len(failures) != 2 {
				t.Fatalf("failures = %+v, want the probe and the halt", failures)
			}
			probe, halt := failures[0], failures[1]
			if probe.Task != "probe" || !probe.Ignored || probe.RC == nil || *probe.RC != 3 ||
				strings.TrimSpace(probe.Stdout) != "probe-out" || strings.TrimSpace(probe.Stderr) != "probe-err" {
				t.Errorf("probe failure = %+v", probe)
			}
			if halt.Task != "halt" || halt.Ignored || halt.Message != "deployment halted" {
				t.Errorf("halt failure = %+v", halt)
			}
			for _, want := range []string{"FAILED (ignored)", "stdout: probe-out", "stderr: probe-err", "deployment halted"} {
				if !strings.Contains(halted.stdout, want) {
					t.Errorf("stdout lacks %q:\n%s", want, halted.stdout)
				}
			}
			verdicts := halted.verdicts()
			if verdicts["service running"] != nil || verdicts["service state"] != nil {
				t.Errorf("tasks ran after the halt: %v", verdicts)
			}
			// The immediate handlers had already run when the play failed.
			assertRestarts(t, halted, 2)
			d.assertConverged(t, "restart", "wrote", "restart")

			recovered := d.run(t, args...)
			assertSucceeded(t, recovered)
			assertChanged(t, recovered, nil)
			d.assertConverged(t, "restart", "wrote", "restart")
		})
	}
}

// assertChanged requires exactly the named tasks to have changed.
func assertChanged(t *testing.T, got outcome, want []string) {
	t.Helper()
	if names := got.changed(); !slices.Equal(names, want) {
		t.Errorf("changed tasks = %q, want %q\n%s", names, want, got.stdout)
	}
}

// assertRestarts counts handler executions in the event log.
func assertRestarts(t *testing.T, got outcome, want int) {
	t.Helper()
	if runs := got.verdicts()["restart service"]; len(runs) != want {
		t.Errorf("restart service ran %d times, want %d\n%s", len(runs), want, got.stdout)
	}
}

func assertPreview(t *testing.T, got outcome) {
	t.Helper()
	assertChanged(t, got, nil)
	verdicts := got.verdicts()
	for task, want := range map[string]string{
		"configuration file":    "would_execute",
		"operator file":         "would_execute",
		"configuration content": "would_execute",
		"identity":              "would_execute",
		"service state":         "would_execute",
	} {
		if !slices.Equal(verdicts[task], []string{want}) {
			t.Errorf("%s verdicts = %q, want %q", task, verdicts[task], want)
		}
	}
	notifications := got.ofKind("notification_preview")
	if len(notifications) != 2 ||
		notifications[0].Task != "configuration file" || !notifications[0].Potential ||
		notifications[1].Task != "configuration content" || !notifications[1].Potential {
		t.Errorf("notification previews = %+v, want two potential notifications", notifications)
	}
	for _, r := range got.records {
		if r.Stdout != "" || r.Stderr != "" || r.RC != nil {
			t.Errorf("preview invented a command result: %+v", r)
		}
	}
}

// TestSyntaxCheckRejects covers the failing side of offline validation.
func TestSyntaxCheckRejects(t *testing.T) {
	d := newDeployment(t)
	got := gearRun(t, d.env, d.inventory, "testdata/invalid.yml", "--syntax-check")
	if got.code != 1 || got.stdout != "" || got.records != nil ||
		!strings.Contains(got.stderr, "testdata/invalid.yml") || !strings.Contains(got.stderr, "colour") {
		t.Errorf("syntax check of an invalid playbook = %+v", got)
	}
}
