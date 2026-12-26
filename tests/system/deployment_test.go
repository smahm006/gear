//go:build system

// The role based deployment in testdata/deployment. Gear is driven only as a
// subprocess and the guest is read only through vagrant ssh, so neither side of
// an assertion depends on the other.

package system_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

const (
	hostName = "vm"
	playbook = "testdata/deployment/playbook.yaml"
)

// orders names each execution order. apply_args select it for apply and repeat,
// which the task row leaves empty so those runs use the CLI default.
var orders = []struct {
	name       string
	apply_args []string
}{
	{name: "task"},
	{name: "host", apply_args: []string{"--execution-order", "host"}},
}

func TestDeploymentConverges(t *testing.T) {
	for _, order := range orders {
		t.Run(order.name, func(t *testing.T) {
			d := newDeployment(t)
			args := []string{"--execution-order", order.name}

			absent := d.state(t)
			checked := d.run(t, append(args, "--syntax-check")...)
			if checked.code != 0 || checked.stderr != "" || len(checked.records) != 0 ||
				checked.stdout != "syntax check passed: "+playbook+"\n" {
				t.Fatalf("syntax check exit = %d, stdout %q, stderr %q, log records %d", checked.code, checked.stdout, checked.stderr, len(checked.records))
			}

			preview := d.run(t, append(args, "--check", "-vv")...)
			assertSucceeded(t, preview)
			assertPreview(t, preview)
			if got := d.state(t); got != absent {
				t.Fatalf("syntax check or preview touched the guest:\n%s\nwas:\n%s", got, absent)
			}

			const diagnostic = "diagnostic gear-system-test-debian12"
			applied := d.run(t, order.apply_args...)
			assertSucceeded(t, applied)
			if got := applied.verdicts("operator file"); !slices.Equal(got, []string{"changed"}) {
				t.Errorf("apply operator file verdicts = %q, want [changed]", got)
			}
			if strings.Contains(applied.stdout, diagnostic) {
				t.Errorf("default apply printed %q on stdout", diagnostic)
			}
			if len(applied.ofKind("task_debug")) != 0 || bytes.Contains(applied.log, []byte(diagnostic)) {
				t.Error("default apply logged a debug event or diagnostic text")
			}
			assertChanged(t, applied, []string{
				"configuration content", "configuration file", "directory",
				"operator file", "restart service", "unit definition",
			})
			assertRestarts(t, applied, 2)
			d.assertConverged(t, "restart", "wrote", "restart")
			want_echo := []string{
				"gear-system-test-debian12 restarted",
				"gear-system-test-debian12 restarted",
				"gear-system-test-debian12 deployed by " + d.env.User + " token=********",
			}
			if got := applied.messages("task_echo"); !slices.Equal(got, want_echo) {
				t.Errorf("echoes = %q, want %q", got, want_echo)
			}
			for _, message := range want_echo {
				if !strings.Contains(applied.stdout, message) {
					t.Errorf("stdout lacks %q:\n%s", message, applied.stdout)
				}
			}

			converged := d.state(t)
			repeated := d.run(t, append(order.apply_args, "-v")...)
			assertSucceeded(t, repeated)
			if got := repeated.verdicts("operator file"); !slices.Equal(got, []string{"ok"}) {
				t.Errorf("repeat operator file verdicts = %q, want [ok]", got)
			}
			if got := repeated.messages("task_debug"); !slices.Equal(got, []string{diagnostic}) ||
				!strings.Contains(repeated.stdout, diagnostic) {
				t.Errorf("verbose repeat diagnostics = %q, want %q in the log and stdout:\n%s", got, diagnostic, repeated.stdout)
			}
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

func TestDeploymentRecovers(t *testing.T) {
	for _, order := range orders {
		t.Run(order.name, func(t *testing.T) {
			d := newDeployment(t)
			args := []string{"--execution-order", order.name}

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
			for _, task := range []string{"service running", "service state"} {
				if got := halted.verdicts(task); len(got) != 0 {
					t.Errorf("%s verdicts after halt = %q, want none", task, got)
				}
			}
			// The immediate handlers had already run when the play failed.
			assertRestarts(t, halted, 2)
			d.assertConverged(t, "restart", "wrote", "restart")

			recovered := d.run(t, append(args, "-vvv")...)

			assertSucceeded(t, recovered)
			assertChanged(t, recovered, nil)
			if !strings.Contains(recovered.stdout, "stderr: child-diagnostic") || strings.Contains(recovered.stderr, "child-diagnostic") {
				t.Error("child diagnostic should appear only on the CLI stdout stream")
			}
			if !slices.ContainsFunc(recovered.ofKind("task_status"), func(r record) bool {
				return r.Task == "issue token" && r.Stdout == "" && r.Stderr == "child-diagnostic\n"
			}) {
				t.Error("missing sensitive status with only child stderr in JSONL")
			}
			if !strings.Contains(recovered.stdout, "token=********") {
				t.Error("fresh run did not publish the masked saved token")
			}
			// The service was already active before recovery. Require the final play to run.
			if got := recovered.verdicts("service state"); !slices.Equal(got, []string{"ok"}) {
				t.Errorf("recovered service state verdicts = %q, want [ok]", got)
			}
			d.assertConverged(t, "restart", "wrote", "restart")
		})
	}
}
