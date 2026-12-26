//go:build system

package system_test

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
	got := gearRun(t, d.env, d.inventory, playbook, append([]string{
		"--extra-vars", "root=" + d.root,
		"--extra-vars", "unit=" + d.unit,
		"--extra-vars", "operator_file=" + d.operatorFile,
	}, args...)...)

	// Check before any failure message can print the captured output.
	for stream, data := range map[string]string{"stdout": got.stdout, "stderr": got.stderr, "JSONL": string(got.log)} {
		if strings.Contains(data, "private-command") || strings.Contains(data, "private-value") {
			t.Fatalf("%s exposed the sensitive command or saved token", stream)
		}
	}
	return got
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
  stat -c '%%n %%f %%a %%U %%s %%y' "$p" 2>/dev/null || echo "$p absent"
done
echo "active=$(systemctl is-active %[3]s)"
systemctl show -p MainPID -p ExecMainStartTimestampMonotonic %[3]s`, d.root, d.operatorFile, d.unit))
}

// assertConverged checks the deployed guest and the order in which content
// writes and handler restarts happened.
func (d deployment) assertConverged(t *testing.T, journal ...string) {
	t.Helper()
	got := d.sudo(t, fmt.Sprintf(`test -f %[2]s || { echo "expected regular operator file %[2]s"; exit 1; }
stat -c '%%a %%U' %[1]s/app.conf %[2]s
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

// writeKnownHosts pins the guest's own host key to its ssh-config address,
// bracket-and-port form so it matches regardless of the port vagrant chose.
func writeKnownHosts(path, host, port, host_key_line string) error {
	fields := strings.Fields(host_key_line)
	if len(fields) < 2 {
		return fmt.Errorf("malformed host key %q", host_key_line)
	}
	line := fmt.Sprintf("[%s]:%s %s %s\n", host, port, fields[0], fields[1])
	return os.WriteFile(path, []byte(line), 0600)
}

func loadGuestEnv(t *testing.T) guestEnv {
	t.Helper()
	raw, ok := os.LookupEnv(guestEnvVar)
	if !ok {
		t.Fatal("GEAR_SYSTEM_ENV not set: this test must run under TestMain's child process")
	}
	var guest guestEnv
	if err := json.Unmarshal([]byte(raw), &guest); err != nil {
		t.Fatalf("decoding guest configuration: %v", err)
	}
	return guest
}
