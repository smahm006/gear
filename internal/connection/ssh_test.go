package connection

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/inventory"
)

func TestSSHExecute(t *testing.T) {
	t.Run("reuses the connection and preserves results", func(t *testing.T) {
		marker := filepath.Join(t.TempDir(), "injected")
		greeting := "hi; touch " + marker
		host, cfg := newTestSSHHost(t, startTestSSHServer(t, testSSHPassword))
		host.Environment["GREETING"] = greeting
		conn := NewSSH(host, cfg)
		ctx := context.Background()
		if err := conn.Connect(ctx); err != nil {
			t.Fatalf("Connect() error = %v", err)
		}
		t.Cleanup(func() { conn.Close(context.Background()) })

		first := conn.Execute(ctx, "echo out-marker; echo err-marker 1>&2; exit 42", "")
		second := conn.Execute(ctx, "echo $GREETING", "")

		if got := first.CommandResult; got.RC != 42 || got.Out != "out-marker\n" || got.Err != "err-marker\n" {
			t.Errorf("first command: rc=%d out=%q err=%q, want rc 42 with each stream kept apart", got.RC, got.Out, got.Err)
		}
		if got := second.CommandResult; got.RC != 0 || got.Out != greeting+"\n" || got.Err != "" {
			t.Errorf("second command: rc=%d out=%q err=%q, want rc 0 and the literal value %q", got.RC, got.Out, got.Err, greeting)
		}
		if _, err := os.Stat(marker); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("Stat(%s) = %v, want the environment value left uninterpreted", marker, err)
		}
	})

	t.Run("truncates at the cap", func(t *testing.T) {
		conn := connectedSSH(t, startTestSSHServer(t, testSSHPassword))

		// One byte over the cap of printable 'a's, so the whole buffer fills
		// and the overflow is exactly one byte.
		resp := conn.Execute(context.Background(), "yes a | head -c "+strconv.Itoa(captureLimit+1), "")

		out := resp.CommandResult.Out
		if !strings.Contains(out, "truncated 1 bytes") {
			t.Errorf("Out does not report the truncated byte count, last 40 chars: %q", out[len(out)-40:])
		}
		kept := strings.TrimSuffix(out, "\n... [truncated 1 bytes]")
		if len(kept) != captureLimit {
			t.Errorf("kept %d bytes, want exactly %d", len(kept), captureLimit)
		}
	})

	t.Run("cancels", func(t *testing.T) {
		conn := connectedSSH(t, startTestSSHServer(t, testSSHPassword))
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()

		start := time.Now()
		resp := conn.Execute(ctx, "sleep 5", "")
		elapsed := time.Since(start)

		if elapsed > 2*time.Second {
			t.Fatalf("Execute took %v, want it to abandon the command near the context deadline", elapsed)
		}
		if resp.Type != exchange.Failed {
			t.Errorf("response.Type = %v, want Failed once the context is cancelled", resp.Type)
		}
		if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			t.Fatalf("ctx.Err() = %v, want DeadlineExceeded", ctx.Err())
		}
	})
}

func TestSSHConnect(t *testing.T) {
	t.Run("closes the agent after the handshake", func(t *testing.T) {
		host, cfg := newTestSSHHost(t, startTestSSHServer(t, testSSHPassword))
		cfg.SSHAgentSocket = filepath.Join(t.TempDir(), "agent")
		listener, err := net.Listen("unix", cfg.SSHAgentSocket)
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		conn := NewSSH(host, cfg)
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()

		// The password-only test server rejects public key authentication.
		if err := conn.Connect(ctx); err == nil {
			conn.Close(t.Context())
			t.Fatal("Connect unexpectedly succeeded")
		}

		if err := listener.(*net.UnixListener).SetDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		socket, err := listener.Accept()
		if err != nil {
			t.Fatal(err)
		}
		defer socket.Close()
		if err := socket.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
			t.Fatal(err)
		}
		if _, err := socket.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
			t.Errorf("agent read after handshake = %v, want EOF", err)
		}
	})

	// A peer that accepts the connection but never speaks SSH must not hold a
	// cancelled run open.
	t.Run("cancellation interrupts the handshake", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listening: %v", err)
		}
		defer listener.Close()
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go func() {
			peer, err := listener.Accept()
			if err != nil {
				return
			}
			defer peer.Close()
			// The client's version line proves the handshake has started.
			if _, err := peer.Read(make([]byte, 1)); err != nil {
				return
			}
			cancel()
			<-t.Context().Done()
		}()
		host := inventory.NewHost("silent")
		hostname, port, err := net.SplitHostPort(listener.Addr().String())
		if err != nil {
			t.Fatalf("SplitHostPort: %v", err)
		}
		host.Variables["gear_ssh_hostname"] = hostname
		host.Variables["gear_ssh_port"] = port
		conn := NewSSH(host, &cli.Config{SSHUser: "test", InsecureHostKeys: true})

		done := make(chan error, 1)
		go func() { done <- conn.Connect(ctx) }()

		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("Connect = %v, want context.Canceled", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Connect still blocked in the handshake after cancellation")
		}
	})
}
