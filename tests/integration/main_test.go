//go:build integration

// Package integration_test drives Gear against real Debian SSH containers.
// Build with -tags=integration; it never runs under plain "go test ./...".
package integration_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type target struct {
	Role    string `json:"role"`
	ID      string `json:"id"`
	Addr    string `json:"addr"`
	HostKey string `json:"host_key"`
}

// TestMain keeps Docker cleanup in the parent so it survives a child panic.
func TestMain(m *testing.M) {
	if _, child := os.LookupEnv("GEAR_TEST_TARGETS"); child {
		os.Exit(m.Run())
	}
	if err := runSuite(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func docker(args ...string) (string, error) {
	timeout := 30 * time.Second
	if args[0] == "build" || args[0] == "save" {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.WaitDelay = 5 * time.Second
	if args[0] == "build" {
		cmd.Stderr = os.Stderr
	}
	out, err := cmd.Output()
	if err != nil {
		// Output keeps stderr in the error unless it was streamed.
		var exit *exec.ExitError
		if errors.As(err, &exit) && len(exit.Stderr) > 0 {
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
		}
		return "", fmt.Errorf("docker %v: %w", args, errors.Join(err, ctx.Err()))
	}
	return strings.TrimSpace(string(out)), nil
}

func runSuite() (err error) {
	dir, err := os.MkdirTemp("", "gear-integration-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()

	key_path, pub_line, err := generateClientKey(dir)
	if err != nil {
		return err
	}

	started := time.Now()
	fmt.Println("[integration] Building Debian image...")
	image_file := filepath.Join(dir, "image")
	// Attestations would give every build a new ID and leave its image behind.
	if _, err := docker("build", "--provenance=false", "--iidfile", image_file, "."); err != nil {
		return err
	}
	image_id, err := os.ReadFile(image_file)
	if err != nil {
		return err
	}
	image := strings.TrimSpace(string(image_id))
	fmt.Printf("[integration] Image ready (%.1fs).\n", time.Since(started).Seconds())

	// Include containers created by the child's rollback test, even if
	// that child crashes between docker create and cleanup.
	label := "gear-integration-test=" + filepath.Base(dir)
	defer func() {
		stopping := time.Now()
		fmt.Println("[integration] Removing containers...")
		if cleanup_err := removeSuiteContainers(label); cleanup_err != nil {
			err = errors.Join(err, cleanup_err)
			return
		}
		fmt.Printf("[integration] Containers removed (%.1fs).\n", time.Since(stopping).Seconds())
	}()
	fmt.Println("[integration] Starting web01, web02 and controller...")
	targets, err := startTargets(label, pub_line, []roleImage{
		{role: "web01", image: image}, {role: "web02", image: image}, {role: "controller", image: image},
	})
	if err != nil {
		return err
	}

	known := filepath.Join(dir, "known_hosts")
	if err := writeKnownHosts(known, targets); err != nil {
		return err
	}
	fmt.Println("[integration] Checking SSH authentication...")
	if err := authenticateTargets(key_path, known, targets); err != nil {
		return err
	}
	raw, err := json.Marshal(suiteEnv{Label: label, Targets: targets, KeyPath: key_path, KnownHosts: known, Image: image})
	if err != nil {
		return err
	}
	suite := exec.Command(os.Args[0], os.Args[1:]...)
	suite.Env = append(os.Environ(), "GEAR_TEST_TARGETS="+string(raw), "SSH_AUTH_SOCK=")
	suite.Stdout, suite.Stderr = os.Stdout, os.Stderr
	fmt.Printf("[integration] All %d hosts ready (%.1fs). Running tests...\n", len(targets), time.Since(started).Seconds())
	testing_started := time.Now()
	err = suite.Run()
	fmt.Printf("[integration] Tests finished (%.1fs).\n", time.Since(testing_started).Seconds())
	if err != nil {
		return fmt.Errorf("running tests: %w", err)
	}
	return nil
}

// roleImage pairs a container's hostname with the image it should run.
// Every production caller uses the same image for each role; a test gives
// one role a nonexistent image to force a deterministic startup failure.
type roleImage struct{ role, image string }

func (t *target) start() error {
	if _, err := docker("start", t.ID); err != nil {
		return err
	}
	addr, err := docker("port", t.ID, "22/tcp")
	if err != nil {
		return err
	}
	t.Addr = addr
	if err := waitForSSHD(addr); err != nil {
		return err
	}
	t.HostKey, err = docker("exec", t.ID, "cat", "/etc/ssh/ssh_host_ed25519_key.pub")
	return err
}

// The SSH banner alone says nothing about the installed credentials.
// A socket deadline also bounds the handshake after TCP connects.
func authenticateTargets(key_path, known string, targets []target) error {
	key, err := os.ReadFile(key_path)
	if err != nil {
		return err
	}
	signer, err := ssh.ParsePrivateKey(key)
	if err != nil {
		return err
	}
	verify, err := knownhosts.New(known)
	if err != nil {
		return err
	}
	cfg := &ssh.ClientConfig{User: "gear", Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)}, HostKeyCallback: verify}
	for _, tgt := range targets {
		if err := tgt.authenticate(cfg); err != nil {
			return fmt.Errorf("authenticating %s: %w", tgt.Role, err)
		}
	}
	return nil
}

func (t target) authenticate(cfg *ssh.ClientConfig) error {
	deadline := time.Now().Add(5 * time.Second)
	conn, err := net.DialTimeout("tcp", t.Addr, time.Until(deadline))
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	client, channels, requests, err := ssh.NewClientConn(conn, t.Addr, cfg)
	if err != nil {
		return err
	}
	return ssh.NewClient(client, channels, requests).Close()
}

func suiteContainers(label string) ([]string, error) {
	out, err := docker("ps", "-aq", "--no-trunc", "--filter", "label="+label)
	return strings.Fields(out), err
}

func removeSuiteContainers(label string) error {
	ids, err := suiteContainers(label)
	if err != nil || len(ids) == 0 {
		return err
	}
	_, err = docker(append([]string{"rm", "-f"}, ids...)...)
	return err
}

func stopTargets(targets []target) error {
	var errs []error
	for _, t := range targets {
		if _, err := docker("rm", "-f", t.ID); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func waitForSSHD(addr string) error {
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			if err := conn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
				conn.Close()
				return err
			}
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
