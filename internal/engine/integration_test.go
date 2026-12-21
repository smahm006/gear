//go:build integration

package engine_test

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/cli"
)

// TestMain keeps Docker ownership in the parent. A panic in a test goroutine
// terminates the test process without unwinding defers on the main goroutine.
func TestMain(m *testing.M) {
	if _, child := os.LookupEnv("GEAR_TEST_CONTAINER"); child {
		os.Exit(m.Run())
	}
	if err := runWithSSHD(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func docker(args ...string) (string, error) {
	cmd := exec.Command("docker", args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("docker %v: %w", args, err)
	}
	return strings.TrimSpace(string(out)), nil
}

func runWithSSHD() (err error) {
	image, err := docker("build", "-q", "../../docker")
	if err != nil {
		return err
	}
	id, err := docker("run", "-d", "-p", "127.0.0.1::22", image)
	if err != nil {
		return err
	}
	defer func() {
		if _, cleanup := docker("rm", "-f", id); cleanup != nil {
			err = errors.Join(err, cleanup)
		}
	}()
	addr, err := docker("port", id, "22/tcp")
	if err != nil {
		return err
	}
	if err := waitForSSHD(addr); err != nil {
		return err
	}
	suite := exec.Command(os.Args[0], os.Args[1:]...)
	suite.Env = append(os.Environ(), "GEAR_TEST_CONTAINER="+id)
	suite.Stdout, suite.Stderr = os.Stdout, os.Stderr
	return suite.Run()
}

func waitForSSHD(addr string) error {
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			conn.SetReadDeadline(time.Now().Add(time.Second))
			banner, _ := bufio.NewReader(conn).ReadString('\n')
			conn.Close()
			if strings.HasPrefix(banner, "SSH-2.0-") {
				return nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for sshd at %s", addr)
}

func TestSSHConvergence(t *testing.T) {
	id, _ := os.LookupEnv("GEAR_TEST_CONTAINER")
	run := func(args ...string) string {
		t.Helper()
		out, err := docker(args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	addr := run("port", id, "22/tcp")
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	key := filepath.Join(dir, "id_ed25519")
	run("cp", id+":/home/gear/.ssh/id_ed25519", key)
	known := filepath.Join(dir, "known_hosts")
	public := run("exec", id, "cat", "/etc/ssh/ssh_host_ed25519_key.pub")
	if err := os.WriteFile(known, []byte("["+host+"]:"+port+" "+public+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := &cli.Config{SSHUser: "gear", SSHPort: port, SSHKeyPath: key, KnownHostsPath: known}
	const path = "/home/gear/marker"
	proveConvergence(t, cfg, host, path, cli.StrategyLockstep, func() {
		run("exec", id, "chmod", "0600", path)
	})
}
