//go:build system

package system_test

import (
	"bufio"
	"bytes"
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
func runGear(t *testing.T, e guestEnv, inventoryPath, logPath string, extraVars ...string) (exitErr error, verdicts map[string]string) {
	t.Helper()
	args := []string{
		"-i", inventoryPath,
		"-p", "testdata/playbook.yml",
		"-u", e.User,
		"--ssh-key", e.KeyPath,
		"--ssh-port", e.Port,
		"--known-hosts", e.KnownHosts,
		"--log", logPath,
	}
	for _, v := range extraVars {
		args = append(args, "--extra-vars", v)
	}

	cmd := exec.Command(e.Binary, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	runErr := cmd.Run()
	if runErr != nil {
		t.Logf("gear output:\n%s", out.String())
	}
	return runErr, readVerdicts(t, logPath)
}

// readVerdicts collects the final verdict per task from the JSON-lines log,
// the same artifact an operator would inspect, rather than reaching into
// unexported engine state.
func readVerdicts(t *testing.T, logPath string) map[string]string {
	t.Helper()
	file, err := os.Open(logPath)
	if err != nil {
		t.Fatalf("opening log %s: %v", logPath, err)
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
		t.Fatalf("reading log %s: %v", logPath, err)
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
	inventoryPath := writeInventory(t, e)
	marker := "/home/" + e.User + "/gear-system-test-marker"

	env := vagrantEnv(e.VagrantDir, e.DotfileDir)
	if err := vagrant(env, "ssh", "-c", "rm -f "+marker); err != nil {
		t.Fatalf("clearing any leftover marker: %v", err)
	}

	dir := t.TempDir()
	firstLog := filepath.Join(dir, "first.jsonl")
	if err, verdicts := runGear(t, e, inventoryPath, firstLog, "marker="+marker); err != nil {
		t.Fatalf("first gear run: %v", err)
	} else if verdicts["create the smoke marker"] != "changed" {
		t.Errorf("first run verdict for the marker task = %q, want %q", verdicts["create the smoke marker"], "changed")
	}

	if !checkRemoteMarker(t, e, marker) {
		t.Fatal("marker not found on the guest after the first run")
	}

	secondLog := filepath.Join(dir, "second.jsonl")
	if err, verdicts := runGear(t, e, inventoryPath, secondLog, "marker="+marker); err != nil {
		t.Fatalf("second gear run: %v", err)
	} else if verdicts["create the smoke marker"] != "ok" {
		t.Errorf("second run verdict for the marker task = %q, want %q (no drift introduced)", verdicts["create the smoke marker"], "ok")
	}

	if !checkRemoteMarker(t, e, marker) {
		t.Fatal("marker should still be present after the unchanged repeat")
	}
}
