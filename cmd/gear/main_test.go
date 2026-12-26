package main

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

const commandName = "gear-under-test"

// The test binary stands in for gear, under that name, so exit codes are
// observed for real.
func TestMain(m *testing.M) {
	if filepath.Base(os.Args[0]) == commandName {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestSyntaxCheckOffline(t *testing.T) {
	dir := t.TempDir()
	ssh, dials := countConnections(t, "tcp", "127.0.0.1:0")
	agent, agent_calls := countConnections(t, "unix", filepath.Join(dir, "agent"))
	command_marker := filepath.Join(dir, "command ran")
	log_path := filepath.Join(dir, "events.jsonl")

	// Any shell or sudo a local task or discovery reached for leaves a mark.
	sentinel := "#!/bin/sh\n: > '" + command_marker + "'\nexit 1\n"
	files := map[string]string{
		"bin/sh":   sentinel,
		"bin/sudo": sentinel,
		"inventory.yml": "web:\n  hosts:\n    remote:\n      vars: {gear_ssh_password: audit-token, gear_ssh_hostname: 127.0.0.1, gear_ssh_port: " +
			strconv.Itoa(ssh.(*net.TCPAddr).Port) + "}\n    localhost:\n      vars: {gear_connection: local}\n",
		"site.yml": "- groups: [web]\n  pre:\n    - !facts {}\n    - !shell {cmd: 'echo {{ .only_known_at_run_time }}', output: {capture: 1MiB}}\n" +
			"    - !echo {msg: '{{ .later }}', with: {delegate_to: '{{ .later }}'}}\n",
		"duplicate.yml":  "web: {hosts: {remote: {vars: {gear_connection: local, gear_ssh_password: audit-token, gear_connection: ssh}}}}\n",
		"host_key.yml":   "web: {hosts: {remote: {gear_ssh_password:audit-token}}}\n",
		"group_key.yml":  "web: {gear_ssh_password:audit-token, hosts: {remote: }}\n",
		"connection.yml": "web: {hosts: {remote: {vars: {gear_connection: audit-token}}}}\n",
		"sudo.yml":       "web: {hosts: {remote: {vars: {gear_sudo: {user: root, password: audit-token}}}}}\n",
		"timeout.yml":    "web: {hosts: {remote: {vars: {gear_ssh_timeout: audit-token}}}}\n",
		"capture.yml":    "- groups: [web]\n  pre: [!shell {cmd: audit-token, output: {capture: 1MB}}]\n",
		"broken.yml":     "- groups: [web]\n  pre: [!shell {cmd: '{{'}]\n",
	}
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, commandName)
	if err := os.Symlink(self, binary); err != nil {
		t.Fatal(err)
	}

	gear := func(t *testing.T, book string, args ...string) (stdout, stderr string, code int) {
		t.Helper()
		args = append([]string{
			"-i", filepath.Join(dir, "inventory.yml"), "-p", filepath.Join(dir, book),
			"--ssh-key", filepath.Join(dir, "missing key"), "--known-hosts", filepath.Join(dir, "missing known hosts"),
			"--log", log_path,
		}, args...)
		command := exec.CommandContext(t.Context(), binary, args...)
		// A coverage build warns on stderr unless the child has its own GOCOVERDIR.
		command.Env = []string{
			"HOME=" + dir, "PATH=" + filepath.Join(dir, "bin"), "SSH_AUTH_SOCK=" + agent.String(),
			"GOCOVERDIR=" + t.TempDir(),
		}
		var out, errs strings.Builder
		command.Stdout, command.Stderr = &out, &errs
		var exit *exec.ExitError
		if err := command.Run(); err != nil && !errors.As(err, &exit) {
			t.Fatal(err)
		}
		return out.String(), errs.String(), command.ProcessState.ExitCode()
	}

	assertOffline := func(t *testing.T) {
		t.Helper()
		if dials.Load() != 0 || agent_calls.Load() != 0 {
			t.Errorf("syntax check made %d connections and %d agent calls, want none", dials.Load(), agent_calls.Load())
		}
		for _, path := range []string{command_marker, log_path} {
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("syntax check created %s (stat error %v)", path, err)
			}
		}
	}

	t.Run("valid book", func(t *testing.T) {
		stdout, stderr, code := gear(t, "site.yml", "--syntax-check")

		if code != 0 || !strings.HasPrefix(stdout, "syntax check passed: ") || stderr != "" {
			t.Errorf("valid book: exit %d, stdout %q, stderr %q", code, stdout, stderr)
		}
		assertOffline(t)
	})

	t.Run("broken book", func(t *testing.T) {
		stdout, stderr, code := gear(t, "broken.yml", "--syntax-check")

		if code != 1 || stdout != "" || !strings.Contains(stderr, "broken.yml:2:") {
			t.Errorf("broken book: exit %d, stdout %q, stderr %q", code, stdout, stderr)
		}
		assertOffline(t)
	})

	// Nothing is registered for masking until the inventory has loaded.
	for _, tc := range []struct{ name, file, want string }{
		{name: "duplicate inventory key", file: "duplicate.yml", want: "duplicate.yml:1:"},
		{name: "password joined to host key", file: "host_key.yml", want: `host "remote": unknown key`},
		{name: "password joined to group key", file: "group_key.yml", want: `group "web"`},
		{name: "password as connection", file: "connection.yml", want: `host "remote": gear_connection`},
		{name: "password inside sudo", file: "sudo.yml", want: `host "remote": gear_sudo`},
		{name: "password as timeout", file: "timeout.yml", want: `host "remote": gear_ssh_timeout`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inventory := filepath.Join(dir, tc.file)

			stdout, stderr, code := gear(t, "site.yml", "--syntax-check", "-i", inventory)

			if code != 1 || stdout != "" || !strings.Contains(stderr, tc.want) || strings.Contains(stderr, "audit-token") {
				t.Errorf("inventory diagnostic: exit %d, want an error containing %q without credentials", code, tc.want)
			}
			assertOffline(t)
		})
	}

	t.Run("invalid capture after registration", func(t *testing.T) {
		stdout, stderr, code := gear(t, "capture.yml", "--syntax-check")

		if code != 1 || stdout != "" || !strings.Contains(stderr, "capture.yml:2:") ||
			!strings.Contains(stderr, "output.capture") || !strings.Contains(stderr, "cmd: ********") || strings.Contains(stderr, "audit-token") {
			t.Errorf("capture diagnostic: exit %d, want a positioned output.capture error with masked command", code)
		}
		assertOffline(t)
	})

	t.Run("combined with check", func(t *testing.T) {
		_, stderr, code := gear(t, "site.yml", "--syntax-check", "--check")

		if code != 1 || !strings.Contains(stderr, "cannot be combined") {
			t.Errorf("with --check: exit %d, stderr %q", code, stderr)
		}
		assertOffline(t)
	})

	// A passing syntax check says nothing about reaching the hosts. This runs
	// last because it dials the sentinels and writes the log.
	t.Run("real check fails", func(t *testing.T) {
		stdout, stderr, code := gear(t, "site.yml", "--check")

		if code != 1 {
			t.Errorf("real check: exit %d, stdout %q, stderr %q, want failure", code, stdout, stderr)
		}
	})
}

func TestSyntaxCheckInputs(t *testing.T) {
	for _, tt := range []struct{ name, flag, want string }{
		{name: "missing inventory", flag: "-p", want: "no inventory path"},
		{name: "missing playbook", flag: "-i", want: "no playbook path"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			args := []string{tt.flag, "unused.yml", "--syntax-check"}

			err := run(args)

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("run with only %s = %v, want %q", tt.flag, err, tt.want)
			}
		})
	}

	t.Run("shipped example", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("HOME", dir)
		t.Setenv("PATH", dir)
		t.Setenv("GEAR_ROLES_PATH", "")
		t.Setenv("GEAR_LOG", "")
		t.Setenv("SSH_AUTH_SOCK", "")

		err := run([]string{"--syntax-check", "-i", "../../examples/inventory/inventory.yml", "-p", "../../examples/playbook/playbook.yml"})

		if err != nil {
			t.Fatal(err)
		}
	})
}
