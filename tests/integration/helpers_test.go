//go:build integration

package integration_test

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/events"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/secrets"
)

// forBothOrders runs scenario once per execution order, each with its own
// empty directory on every source.
func forBothOrders(t *testing.T, scenario func(t *testing.T, f fixture)) {
	t.Helper()
	for _, order := range []string{"task", "host"} {
		t.Run(order, func(t *testing.T) { scenario(t, newFixture(t, order)) })
	}
}

func forBothOrdersShared(t *testing.T, scenario func(t *testing.T, c coordination)) {
	t.Helper()
	forBothOrders(t, func(t *testing.T, f fixture) { scenario(t, newCoordination(t, f)) })
}

func runPlay(t *testing.T, cfg *cli.Config, hosts, book string, args ...string) transcript {
	t.Helper()
	got, err := tryPlayContext(t.Context(), t, cfg, hosts, book, args...)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return got
}

// tryPlayContext runs book and returns the run's own error. Loading must
// succeed, and event delivery is drained before it returns.
func tryPlayContext(ctx context.Context, t *testing.T, cfg *cli.Config, hosts, book string, args ...string) (transcript, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "inventory.yml")
	if err := os.WriteFile(path, []byte(hosts), 0600); err != nil {
		t.Fatal(err)
	}
	inv := inventory.NewInventory()
	if err := inv.Load(path); err != nil {
		t.Fatal(err)
	}
	flags, err := cli.Parse(append([]string{"-i", path, "-p", book}, args...))
	if err != nil {
		t.Fatal(err)
	}
	p := playbook.NewPlaybook()
	if err := p.Load(flags, cfg, inv); err != nil {
		t.Fatal(err)
	}
	var got transcript
	rs := state.NewRunState(flags, cfg, inv, secrets.NewRegistry(), &got)
	err = p.Run(ctx, rs)
	rs.Stop()
	return got, err
}

// one returns the only event of type E that host produced for task.
func one[E events.Event](t *testing.T, got transcript, host, task string) E {
	t.Helper()
	var found E
	var count int
	for _, env := range got.all {
		e, ok := env.Event.(E)
		if !ok {
			continue
		}
		if h, name := origin(env.Event); h == host && name == task {
			found = e
			count++
		}
	}
	if count != 1 {
		t.Fatalf("%s/%q produced %d %T events, want 1", host, task, count, found)
	}
	return found
}

func origin(e events.Event) (host, task string) {
	switch e := e.(type) {
	case events.TaskStatus:
		return e.Host, e.Task
	case events.TaskCheckStatus:
		return e.Host, e.Task
	case events.TaskFailed:
		return e.Host, e.Task
	case events.TaskEcho:
		return e.Host, e.Task
	case events.TaskDebug:
		return e.Host, e.Task
	case events.HostConnectFailed:
		return e.Host, e.Task
	}
	return "", ""
}

// saved returns what a !debug task selected from the host's variables.
func saved(t *testing.T, got transcript, host, task, path string) map[string]any {
	t.Helper()
	value := one[events.TaskDebug](t, got, host, task).Vars[path]
	result, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("%s: %s = %#v, want a saved result", host, path, value)
	}
	return result
}

// stdout is the trimmed output of a saved shell result, or "" without one.
func stdout(result any) string {
	fields, _ := result.(map[string]any)
	out, _ := fields["out"].(string)
	return strings.TrimSpace(out)
}

// await blocks until path exists in container id, ctx ends or a deadline passes.
func await(ctx context.Context, id, path string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	for {
		// The wait itself runs in the container, to spare one exec per poll.
		_, err := docker("exec", id, "timeout", "1", "sh", "-c", `until [ -e "$1" ]; do sleep 0.05; done`, "sh", path)
		if err == nil || ctx.Err() != nil {
			return err
		}
	}
}

func checkLayer(t *testing.T, name string, layer io.Reader) {
	t.Helper()
	// Docker saves either a plain tar or a gzip-compressed layer.
	reader := bufio.NewReader(layer)
	magic, err := reader.Peek(2)
	if err != nil {
		t.Fatal(err)
	}
	var contents io.Reader = reader
	if string(magic) == "\x1f\x8b" {
		compressed, err := gzip.NewReader(reader)
		if err != nil {
			t.Fatal(err)
		}
		defer compressed.Close()
		contents = compressed
	}
	tr := tar.NewReader(contents)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatalf("reading layer %s: %v", name, err)
		}
		switch path.Base(header.Name) {
		case "id_ed25519", "id_rsa", "id_ecdsa", "id_dsa",
			"ssh_host_ed25519_key", "ssh_host_rsa_key", "ssh_host_ecdsa_key", "ssh_host_dsa_key":
			t.Errorf("image layer %s contains private key %s", name, header.Name)
		}
	}
}

// dockerLogs returns both streams of a container's log. sshd writes to
// stderr, which docker omits.
func dockerLogs(ctx context.Context, id string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "logs", id)
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("docker logs %s: %w", id, err)
	}
	return string(out), nil
}
