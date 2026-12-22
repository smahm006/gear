//go:build integration

// Package integration_test drives Gear against real Debian SSH containers.
// Build with -tags=integration; it never runs under plain "go test ./...".
package integration_test

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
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
	image, err := docker("build", "-q", ".")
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
