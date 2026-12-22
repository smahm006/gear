//go:build system

package system_test

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// runGear invokes the built binary as a real subprocess against the Vagrant
// guest - the released interface, not any of Gear's own internal packages -
// and reports its exit status alongside the task verdicts it logged.
func runGear(t *testing.T, e guestEnv, inventory_path, log_path string, extra_vars ...string) (map[string]string, error) {
	t.Helper()
	args := []string{
		"-i", inventory_path,
		"-p", "testdata/playbook.yml",
		"-u", e.User,
		"--ssh-key", e.KeyPath,
		"--ssh-port", e.Port,
		"--known-hosts", e.KnownHosts,
		"--log", log_path,
	}
	for _, v := range extra_vars {
		args = append(args, "--extra-vars", v)
	}

	cmd := exec.CommandContext(t.Context(), e.Binary, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("gear: %w\n%s", err, out)
	}
	return readVerdicts(t, log_path), nil
}

// readVerdicts collects the final verdict per task from the JSON-lines log,
// the same artifact an operator would inspect, rather than reaching into
// unexported engine state.
func readVerdicts(t *testing.T, log_path string) map[string]string {
	t.Helper()
	file, err := os.Open(log_path)
	if err != nil {
		t.Fatalf("opening log %s: %v", log_path, err)
	}
	defer file.Close()

	verdicts := map[string]string{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		var l struct {
			Kind    string `json:"kind"`
			Task    string `json:"task"`
			Verdict string `json:"verdict"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &l); err != nil {
			t.Fatalf("parsing log line %q: %v", scanner.Text(), err)
		}
		if l.Kind == "task_status" {
			verdicts[l.Task] = l.Verdict
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("reading log %s: %v", log_path, err)
	}
	return verdicts
}

func writeInventory(t *testing.T, e guestEnv) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "inventory.yml")
	content := fmt.Sprintf("guest:\n  hosts:\n    %s: {}\n", e.Host)
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatalf("writing inventory: %v", err)
	}
	return path
}

// TestCLISmoke drives the compiled gear binary against the Vagrant guest
// end to end: a convergent first run that creates the marker, an unchanged
// repeat proving idempotency, and independent verification of the marker's
// presence through vagrant ssh rather than Gear's own report of success.
func TestCLISmoke(t *testing.T) {
	e := loadGuestEnv(t)
	inventory_path := writeInventory(t, e)
	marker := "/home/" + e.User + "/gear-system-test-marker"

	env := vagrantEnv(e.VagrantDir)
	for _, want := range []string{"changed", "ok"} {
		log_path := filepath.Join(t.TempDir(), "gear.jsonl")
		verdicts, err := runGear(t, e, inventory_path, log_path, "marker="+marker)
		if err != nil {
			t.Fatal(err)
		}
		if got := verdicts["create the smoke marker"]; got != want {
			t.Errorf("marker verdict = %q, want %q", got, want)
		}
		if err := vagrant(env, "ssh", "-c", `test -f "$HOME/gear-system-test-marker"`); err != nil {
			t.Fatalf("checking guest marker after %s: %v", want, err)
		}
	}
}
