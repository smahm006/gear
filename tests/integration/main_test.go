//go:build integration

// Package integration_test drives Gear against real Debian SSH containers.
// Build with -tags=integration; it never runs under plain "go test ./...".
package integration_test

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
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
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("docker %v: %w", args, err)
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
	image, err := docker("build", "-q", ".")
	if err != nil {
		return err
	}

	// Include containers created by the child's rollback test, even if
	// that child crashes between docker create and cleanup.
	label := "gear-integration-test=" + filepath.Base(dir)
	defer func() {
		fmt.Println("[integration] Removing containers...")
		if cleanup_err := removeSuiteContainers(label); cleanup_err != nil {
			err = errors.Join(err, cleanup_err)
			return
		}
		fmt.Println("[integration] Containers removed.")
	}()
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
	return suite.Run()
}

// generateClientKey creates a throwaway client keypair outside any image
// layer. Only its public half is ever handed to a container.
func generateClientKey(dir string) (key_path, public_line string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	block, err := ssh.MarshalPrivateKey(priv, "gear-integration-test")
	if err != nil {
		return "", "", err
	}
	key_path = filepath.Join(dir, "id_ed25519")
	if err := os.WriteFile(key_path, pem.EncodeToMemory(block), 0600); err != nil {
		return "", "", err
	}
	ssh_pub, err := ssh.NewPublicKey(pub)
	if err != nil {
		return "", "", err
	}
	return key_path, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(ssh_pub))), nil
}

// roleImage pairs a container's hostname with the image it should run.
// Every production caller uses the same image for each role; a test gives
// one role a nonexistent image to force a deterministic startup failure.
type roleImage struct{ role, image string }

// Register each container before starting it. Even a failed start or
// port lookup leaves a container that the parent must remove.
func startTargets(label, public_key string, specs []roleImage) ([]target, error) {
	targets := make([]target, len(specs))
	for i, spec := range specs {
		fmt.Printf("[integration] Starting %s...\n", spec.role)
		id, err := docker("create", "--pull=never",
			"--hostname", spec.role, "--label", label,
			"-e", "GEAR_TEST_PUBKEY="+public_key, "-e", "GEAR_TEST_PATH="+spec.role,
			"-p", "127.0.0.1::22", spec.image)
		if err != nil {
			return nil, errors.Join(err, stopTargets(targets[:i]))
		}
		targets[i] = target{Role: spec.role, ID: id}
		if err := targets[i].start(); err != nil {
			return nil, errors.Join(err, stopTargets(targets[:i+1]))
		}
	}
	return targets, nil
}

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

func writeKnownHosts(path string, targets []target) error {
	var sb strings.Builder
	for _, t := range targets {
		host, port, err := net.SplitHostPort(t.Addr)
		if err != nil {
			return err
		}
		fmt.Fprintf(&sb, "[%s]:%s %s\n", host, port, t.HostKey)
	}
	return os.WriteFile(path, []byte(sb.String()), 0600)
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
