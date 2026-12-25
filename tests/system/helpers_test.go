//go:build system

package system_test

import (
	"bufio"
	"bytes"
	"context"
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

// assertChanged requires exactly the named tasks to have changed.
func assertChanged(t *testing.T, got outcome, want []string) {
	t.Helper()
	if names := got.changed(); !slices.Equal(names, want) {
		t.Errorf("changed tasks = %q, want %q\n%s", names, want, got.stdout)
	}
}

// assertVerdicts requires one task's verdicts, in order.
func assertVerdicts(t *testing.T, got outcome, task string, want ...string) {
	t.Helper()
	if verdicts := got.verdicts()[task]; !slices.Equal(verdicts, want) {
		t.Errorf("%s verdicts = %q, want %q\n%s", task, verdicts, want, got.stdout)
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
