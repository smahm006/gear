//go:build system

package system_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// writeInventory names the guest independently of its address, so summaries
// and logs carry a stable host name.
func writeInventory(t *testing.T, e guestEnv) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "inventory.yml")
	content := fmt.Sprintf("guest:\n  hosts:\n    %s:\n      vars: {gear_ssh_hostname: %q}\n", hostName, e.Host)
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
		got := gearRun(t, e, inventory_path, "testdata/playbook.yml", "--extra-vars", "marker="+marker)
		assertSucceeded(t, got)
		if verdicts := got.verdicts()["create the smoke marker"]; !slices.Equal(verdicts, []string{want}) {
			t.Errorf("marker verdicts = %q, want %q", verdicts, want)
		}
		if err := vagrant(env, "ssh", "-c", `test -f "$HOME/gear-system-test-marker"`); err != nil {
			t.Fatalf("checking guest marker after %s: %v", want, err)
		}
	}
}
