//go:build system

// The harness for the role based deployment in testdata/deployment. Gear is
// driven only as a subprocess and the guest is read only through vagrant ssh,
// so neither side of an assertion depends on the other.

package system_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	hostName = "vm"
	playbook = "testdata/deployment/playbook.yml"
)

// record is the part of a JSONL line the workflows assert on.
type record struct {
	Kind      string                    `json:"kind"`
	Task      string                    `json:"task"`
	Verdict   string                    `json:"verdict"`
	Changes   []string                  `json:"changes"`
	Stdout    string                    `json:"stdout"`
	Stderr    string                    `json:"stderr"`
	RC        *int                      `json:"rc"`
	Message   string                    `json:"message"`
	Ignored   bool                      `json:"ignored"`
	Potential bool                      `json:"potential"`
	Predicted *bool                     `json:"predicted_change"`
	Counts    map[string]map[string]int `json:"counts"`
}

// outcome is everything one invocation of the binary produced.
type outcome struct {
	code           int
	stdout, stderr string
	records        []record
}

// gearRun invokes the built binary against the guest and collects its exit
// status, both streams and the event log, if it wrote one.
func gearRun(t *testing.T, e guestEnv, inventory, book string, args ...string) outcome {
	t.Helper()
	log_path := filepath.Join(t.TempDir(), "gear.jsonl")
	argv := append([]string{
		"-i", inventory,
		"-p", book,
		"-u", e.User,
		"--ssh-key", e.KeyPath,
		"--ssh-port", e.Port,
		"--known-hosts", e.KnownHosts,
		"--log", log_path,
	}, args...)

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.Binary, argv...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || ctx.Err() != nil) {
		t.Fatalf("running gear: %v\n%s", errors.Join(err, ctx.Err()), stderr.String())
	}
	got := outcome{code: cmd.ProcessState.ExitCode(), stdout: stdout.String(), stderr: stderr.String()}
	got.records = readLog(t, log_path)
	return got
}

// readLog decodes the JSON-lines log. A run that stops before scheduling
// writes none.
func readLog(t *testing.T, path string) []record {
	t.Helper()
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatalf("opening log: %v", err)
	}
	defer file.Close()

	var records []record
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var r record
		if err := json.Unmarshal(scanner.Bytes(), &r); err != nil {
			t.Fatalf("parsing log line %q: %v", scanner.Text(), err)
		}
		records = append(records, r)
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("reading log: %v", err)
	}
	return records
}

// ofKind returns the records of one kind, in order.
func (o outcome) ofKind(kind string) []record {
	var found []record
	for _, r := range o.records {
		if r.Kind == kind {
			found = append(found, r)
		}
	}
	return found
}

// verdicts lists each task's verdicts in order, from the status records of
// either a normal or a check run.
func (o outcome) verdicts() map[string][]string {
	got := map[string][]string{}
	for _, r := range o.records {
		if r.Kind == "task_status" || r.Kind == "task_check_status" {
			got[r.Task] = append(got[r.Task], r.Verdict)
		}
	}
	return got
}

// changed names the tasks that reported a change, or whose query predicted
// one in check mode, sorted. A shell preview is never proof of a change.
func (o outcome) changed() []string {
	var names []string
	for _, r := range o.records {
		applied := r.Kind == "task_status" && r.Verdict == "changed"
		predicted := r.Kind == "task_check_status" && r.Verdict != "would_execute" &&
			r.Predicted != nil && *r.Predicted
		if applied || predicted {
			names = append(names, r.Task)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func (o outcome) messages(kind string) []string {
	var got []string
	for _, r := range o.ofKind(kind) {
		got = append(got, r.Message)
	}
	return got
}

// deployment is one isolated instance of the fixture on the guest.
type deployment struct {
	env                      guestEnv
	inventory                string
	root, unit, operatorFile string
}

// newDeployment reserves unused guest paths and removes them, and the unit,
// when the test ends however it ended.
func newDeployment(t *testing.T) deployment {
	t.Helper()
	e := loadGuestEnv(t)
	id := "gear-l3-" + strings.ToLower(rand.Text()[:8])
	d := deployment{
		env:          e,
		inventory:    writeInventory(t, e),
		root:         "/var/tmp/" + id,
		unit:         id + ".service",
		operatorFile: "/var/tmp/" + id + ".operator",
	}
	t.Cleanup(func() {
		d.sudo(t, fmt.Sprintf(`systemctl stop %[1]s 2>/dev/null
rm -rf %[2]s %[3]s /etc/systemd/system/%[1]s
systemctl daemon-reload
! systemctl is-active --quiet %[1]s && test ! -e %[2]s && test ! -e %[3]s && test ! -e /etc/systemd/system/%[1]s`,
			d.unit, d.root, d.operatorFile))
	})
	return d
}

func (d deployment) run(t *testing.T, args ...string) outcome {
	t.Helper()
	return gearRun(t, d.env, d.inventory, playbook, append([]string{
		"--extra-vars", "root=" + d.root,
		"--extra-vars", "unit=" + d.unit,
		"--extra-vars", "operator_file=" + d.operatorFile,
	}, args...)...)
}

// sudo runs a script as root on the guest without going through Gear.
func (d deployment) sudo(t *testing.T, script string) string {
	t.Helper()
	quoted := "'" + strings.ReplaceAll(script, "'", `'\''`) + "'"
	out, err := vagrantOutput(vagrantEnv(d.env.VagrantDir), "ssh", "-c", "sudo sh -c "+quoted)
	if err != nil {
		t.Fatalf("guest script %q: %v\n%s", script, err, out)
	}
	return strings.TrimSpace(strings.ReplaceAll(out, "\r\n", "\n"))
}

// state is what the guest holds for this deployment. Modification times and
// the service's start time make any write or restart visible.
func (d deployment) state(t *testing.T) string {
	t.Helper()
	return d.sudo(t, fmt.Sprintf(`for p in %[1]s %[1]s/app.conf %[1]s/loaded %[1]s/journal %[2]s /etc/systemd/system/%[3]s; do
  stat -c '%%n %%a %%U %%s %%y' "$p" 2>/dev/null || echo "$p absent"
done
echo "active=$(systemctl is-active %[3]s)"
systemctl show -p MainPID -p ExecMainStartTimestampMonotonic %[3]s`, d.root, d.operatorFile, d.unit))
}

// assertConverged checks the deployed guest and the order in which content
// writes and handler restarts happened.
func (d deployment) assertConverged(t *testing.T, journal ...string) {
	t.Helper()
	got := d.sudo(t, fmt.Sprintf(`stat -c '%%a %%U' %[1]s/app.conf %[2]s
cat %[1]s/app.conf %[1]s/loaded
systemctl is-active %[3]s
echo journal: $(cat %[1]s/journal)`, d.root, d.operatorFile, d.unit))
	want := strings.Join([]string{
		"640 root",
		"600 " + d.env.User,
		"banner=gear-system-test-debian12",
		"banner=gear-system-test-debian12",
		"active",
		"journal: " + strings.Join(journal, " "),
	}, "\n")
	if got != want {
		t.Errorf("guest state:\n%s\nwant:\n%s", got, want)
	}
}

// assertSucceeded checks the exit status, a silent stderr and that the
// printed summary agrees with the logged one.
func assertSucceeded(t *testing.T, got outcome) {
	t.Helper()
	if got.code != 0 || got.stderr != "" {
		t.Fatalf("gear exit = %d, stderr %q\n%s", got.code, got.stderr, got.stdout)
	}
	assertSummary(t, got, 0)
}

func assertSummary(t *testing.T, got outcome, failed int) {
	t.Helper()
	summaries := got.ofKind("summary")
	if len(summaries) != 1 {
		t.Fatalf("logged %d summaries, want 1", len(summaries))
	}
	c := summaries[0].Counts[hostName]
	line := fmt.Sprintf("ok=%d changed=%d failed=%d skipped=%d potential=%d",
		c["OK"], c["Changed"], c["Failed"], c["Skipped"], c["Potential"])
	if !strings.Contains(got.stdout, line) || c["Failed"] != failed {
		t.Errorf("logged summary %q with failed=%d wanted, stdout:\n%s", line, failed, got.stdout)
	}
}
