//go:build integration

// Package integration_test drives Gear against real Debian SSH containers.
// Build with -tags=integration; it never runs under plain "go test ./...".
package integration_test

import (
	"bufio"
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
)

// roles names the three containers this suite provisions: two independent
// sources and one shared target the sources can later delegate through.
var roles = []string{"web01", "web02", "controller"}

// target is one running SSH container, handed to the child test process as
// JSON so it never has to touch Docker itself beyond "docker exec"/"docker
// logs" for its own assertions.
type target struct {
	Role    string `json:"role"`
	ID      string `json:"id"`
	Addr    string `json:"addr"`
	HostKey string `json:"host_key"`
}

// TestMain keeps Docker ownership in the parent. A panic in a test goroutine
// terminates the test process without unwinding defers on the main goroutine,
// so provisioning and cleanup live here, outside of go test's own control
// flow, and survive a crashing child.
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
	cmd := exec.Command("docker", args...)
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
	defer os.RemoveAll(dir)

	keyPath, pubLine, err := generateClientKey(dir)
	if err != nil {
		return err
	}

	image, err := docker("build", "-q", ".")
	if err != nil {
		return err
	}

	specs := make([]roleImage, len(roles))
	for i, role := range roles {
		specs[i] = roleImage{role: role, image: image}
	}
	targets, err := startTargets(pubLine, specs)
	if err != nil {
		return err
	}
	defer func() {
		if cleanup := stopTargets(targets); cleanup != nil {
			err = errors.Join(err, cleanup)
		}
	}()

	known := filepath.Join(dir, "known_hosts")
	if err := writeKnownHosts(known, targets); err != nil {
		return err
	}
	targetsJSON, err := json.Marshal(targets)
	if err != nil {
		return err
	}

	suite := exec.Command(os.Args[0], os.Args[1:]...)
	suite.Env = append(os.Environ(),
		"GEAR_TEST_TARGETS="+string(targetsJSON),
		"GEAR_TEST_KEY="+keyPath,
		"GEAR_TEST_KNOWN_HOSTS="+known,
		"GEAR_TEST_IMAGE="+image,
	)
	suite.Stdout, suite.Stderr = os.Stdout, os.Stderr
	return suite.Run()
}

// generateClientKey creates a throwaway client keypair outside any image
// layer. Only its public half is ever handed to a container.
func generateClientKey(dir string) (keyPath, publicLine string, err error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	block, err := ssh.MarshalPrivateKey(priv, "gear-integration-test")
	if err != nil {
		return "", "", err
	}
	keyPath = filepath.Join(dir, "id_ed25519")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(block), 0600); err != nil {
		return "", "", err
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		return "", "", err
	}
	return keyPath, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub))), nil
}

// roleImage pairs a container's hostname with the image it should run.
// Every production caller uses the same image for each role; a test gives
// one role a nonexistent image to force a deterministic startup failure.
type roleImage struct{ role, image string }

// startTargets starts one container per spec in order. A later failure
// rolls back every container already started, so a partial startup never
// leaks a container.
func startTargets(pubLine string, specs []roleImage) (started []*target, err error) {
	defer func() {
		if err != nil {
			if cleanup := stopTargets(started); cleanup != nil {
				err = errors.Join(err, cleanup)
			}
			started = nil
		}
	}()
	for _, spec := range specs {
		t, startErr := startTarget(spec.image, spec.role, pubLine)
		if startErr != nil {
			return started, startErr
		}
		started = append(started, t)
	}
	return started, nil
}

func startTarget(image, role, pubLine string) (*target, error) {
	id, err := docker("run", "-d",
		"--hostname", role,
		"--label", "gear-integration-test=1",
		"-e", "GEAR_TEST_PUBKEY="+pubLine,
		"-e", "GEAR_TEST_PATH="+role,
		"-p", "127.0.0.1::22",
		image,
	)
	if err != nil {
		return nil, err
	}
	t := &target{Role: role, ID: id}
	addr, err := docker("port", id, "22/tcp")
	if err != nil {
		return t, err
	}
	t.Addr = addr
	if err := waitForSSHD(addr); err != nil {
		return t, err
	}
	hostKey, err := docker("exec", id, "cat", "/etc/ssh/ssh_host_ed25519_key.pub")
	if err != nil {
		return t, err
	}
	t.HostKey = hostKey
	return t, nil
}

func stopTargets(targets []*target) error {
	var errs []error
	for _, t := range targets {
		if t.ID == "" {
			continue
		}
		if _, err := docker("rm", "-f", t.ID); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func writeKnownHosts(path string, targets []*target) error {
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
