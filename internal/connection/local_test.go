package connection

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/tasks/exchange"
)

func newTestLocalHost(t *testing.T) *inventory.Host {
	t.Helper()
	return inventory.NewHost("localhost")
}

func TestLocalTwoCommandsOverOneConnection(t *testing.T) {
	host := newTestLocalHost(t)
	conn := NewLocal(host)
	ctx := context.Background()

	first := conn.Execute(ctx, "echo one", "")
	if first.CommandResult.RC != 0 || strings.TrimSpace(first.CommandResult.Out) != "one" {
		t.Fatalf("first command: rc=%d out=%q", first.CommandResult.RC, first.CommandResult.Out)
	}
	second := conn.Execute(ctx, "echo two", "")
	if second.CommandResult.RC != 0 || strings.TrimSpace(second.CommandResult.Out) != "two" {
		t.Fatalf("second command: rc=%d out=%q", second.CommandResult.RC, second.CommandResult.Out)
	}
}

func TestLocalExitCodePropagates(t *testing.T) {
	conn := NewLocal(newTestLocalHost(t))
	resp := conn.Execute(context.Background(), "exit 42", "")
	if resp.CommandResult.RC != 42 {
		t.Fatalf("RC = %d, want 42", resp.CommandResult.RC)
	}
}

func TestLocalStdoutAndStderrNotSwapped(t *testing.T) {
	conn := NewLocal(newTestLocalHost(t))
	resp := conn.Execute(context.Background(), "echo out-marker; echo err-marker 1>&2", "")
	if !strings.Contains(resp.CommandResult.Out, "out-marker") || strings.Contains(resp.CommandResult.Out, "err-marker") {
		t.Errorf("stdout = %q", resp.CommandResult.Out)
	}
	if !strings.Contains(resp.CommandResult.Err, "err-marker") || strings.Contains(resp.CommandResult.Err, "out-marker") {
		t.Errorf("stderr = %q", resp.CommandResult.Err)
	}
}

func TestLocalOutputRetainedOnFailure(t *testing.T) {
	conn := NewLocal(newTestLocalHost(t))
	resp := conn.Execute(context.Background(), "echo kept-on-failure; exit 1", "")
	if resp.CommandResult.RC != 1 {
		t.Fatalf("RC = %d, want 1", resp.CommandResult.RC)
	}
	if !strings.Contains(resp.CommandResult.Out, "kept-on-failure") {
		t.Errorf("Out = %q, want it to retain output from the failed command", resp.CommandResult.Out)
	}
}

func TestLocalOutputTruncatedAtCap(t *testing.T) {
	conn := NewLocal(newTestLocalHost(t))
	resp := conn.Execute(context.Background(), "yes a | head -c "+strconv.Itoa(captureLimit+1), "")
	out := resp.CommandResult.Out
	if !strings.Contains(out, "truncated 1 bytes") {
		t.Errorf("Out does not report the truncated byte count, last 40 chars: %q", out[len(out)-40:])
	}
}

func TestLocalEnvironmentIsQuotedNotInterpreted(t *testing.T) {
	host := newTestLocalHost(t)
	host.Environment["GREETING"] = "hi; touch /tmp/should-not-exist"
	conn := NewLocal(host)

	resp := conn.Execute(context.Background(), "echo $GREETING", "")
	if resp.CommandResult.RC != 0 {
		t.Fatalf("RC = %d, want 0; stderr=%q", resp.CommandResult.RC, resp.CommandResult.Err)
	}
	if strings.TrimSpace(resp.CommandResult.Out) != "hi; touch /tmp/should-not-exist" {
		t.Errorf("Out = %q, want the literal hostile value, not an interpreted command", resp.CommandResult.Out)
	}
}

func TestLocalContextCancellationAbortsCommand(t *testing.T) {
	conn := NewLocal(newTestLocalHost(t))
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()

	start := time.Now()
	resp := conn.Execute(ctx, "sleep 5", "")
	elapsed := time.Since(start)

	if elapsed > 3*time.Second {
		t.Fatalf("Execute took %v, want it to abandon the command near the context deadline plus its kill grace period", elapsed)
	}
	if resp.Type != exchange.Failed {
		t.Errorf("response.Type = %v, want Failed once the context is cancelled", resp.Type)
	}
}

func TestLocalWhoAmI(t *testing.T) {
	conn := NewLocal(newTestLocalHost(t))
	who, err := conn.WhoAmI(context.Background())
	if err != nil {
		t.Fatalf("WhoAmI() error = %v", err)
	}
	if who == "" {
		t.Error("WhoAmI() = \"\", want a username")
	}
}
