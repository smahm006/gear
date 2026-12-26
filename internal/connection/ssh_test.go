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
	"golang.org/x/crypto/ssh"
)

func TestSSHExecute(t *testing.T) {
	t.Run("reuses the connection and preserves results", func(t *testing.T) {
		marker := filepath.Join(t.TempDir(), "injected")
		greeting := "hi; touch " + marker
		host, cfg := newTestSSHHost(t, startTestSSHServer(t, testSSHPassword))
		host.Environment["GREETING"] = greeting
		conn := NewSSH(host, cfg)
		ctx := t.Context()
		if err := conn.Connect(ctx); err != nil {
			t.Fatalf("Connect() error = %v", err)
		}
		t.Cleanup(func() { conn.Close(context.Background()) })

		first := conn.Execute(ctx, "echo out-marker; echo err-marker 1>&2; exit 42", "", Capture{})
		second := conn.Execute(ctx, "echo $GREETING", "", Capture{})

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

		resp := conn.Execute(t.Context(), "yes a | head -c "+strconv.Itoa(DefaultCaptureLimit+1), "", Capture{})

		got := resp.CommandResult
		if len(got.Out) != DefaultCaptureLimit || got.OutDiscarded != 1 || strings.Trim(got.Out, "a\n") != "" {
			t.Errorf("Out = %d bytes, %d discarded, want %d clean bytes and 1 discarded", len(got.Out), got.OutDiscarded, DefaultCaptureLimit)
		}
	})

	t.Run("cancels", func(t *testing.T) {
		conn := connectedSSH(t, startTestSSHServer(t, testSSHPassword))
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()

		start := time.Now()
		resp := conn.Execute(ctx, "echo early; echo warn >&2; exec sleep 5", "", Capture{})
		elapsed := time.Since(start)

		if elapsed > 2*time.Second {
			t.Fatalf("Execute took %v, want it to abandon the command near the context deadline", elapsed)
		}
		if resp.Type != exchange.Failed {
			t.Errorf("response.Type = %v, want Failed once the context is cancelled", resp.Type)
		}
		if got := resp.CommandResult; got.RC != noExitStatus || got.Out != "early\n" || got.Err != "warn\n" {
			t.Errorf("rc=%d out=%q err=%q, want no status and only what the command wrote", got.RC, got.Out, got.Err)
		}
		if !errors.Is(resp.Error, context.DeadlineExceeded) {
			t.Errorf("Error = %v, want DeadlineExceeded", resp.Error)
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

	t.Run("session outlives the timeout", func(t *testing.T) {
		host, cfg := newTestSSHHost(t, startTestSSHServer(t, testSSHPassword))
		host.Variables["gear_ssh_timeout"] = 1
		conn := NewSSH(host, cfg)
		if err := conn.Connect(t.Context()); err != nil {
			t.Fatalf("Connect() error = %v", err)
		}
		t.Cleanup(func() { conn.Close(context.Background()) })

		resp := conn.Execute(t.Context(), "sleep 1.2; echo alive", "", Capture{})

		if got := resp.CommandResult; resp.Error != nil || got.Out != "alive\n" {
			t.Errorf("Execute past the timeout: out=%q error=%v, want the session left open", got.Out, resp.Error)
		}
	})

	t.Run("caller deadline", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listening: %v", err)
		}
		defer listener.Close()
		host := inventory.NewHost("silent")
		hostname, port, err := net.SplitHostPort(listener.Addr().String())
		if err != nil {
			t.Fatalf("SplitHostPort: %v", err)
		}
		host.Variables["gear_ssh_hostname"] = hostname
		host.Variables["gear_ssh_port"] = port
		target := NewCache(&cli.Config{SSHUser: "test", InsecureHostKeys: true}).For(host)
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()

		_, err = target.Connect(ctx, "")

		if !errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "gear_ssh_timeout") {
			t.Errorf("Connect = %v, want the caller's deadline", err)
		}
		if err := target.Err(); err != nil {
			t.Errorf("Err() = %v after the caller's deadline, want nil", err)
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

func TestSSHEstablishmentTimeout(t *testing.T) {
	t.Run("default", func(t *testing.T) {
		host := inventory.NewHost("web")

		got := sshTimeout(host)

		if got != 15*time.Second {
			t.Errorf("sshTimeout = %v, want 15s", got)
		}
	})

	t.Run("silent peer", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listening: %v", err)
		}
		defer listener.Close()
		closed := make(chan error, 1)
		go func() {
			peer, err := listener.Accept()
			if err != nil {
				closed <- err
				return
			}
			defer peer.Close()
			peer.SetReadDeadline(time.Now().Add(5 * time.Second))
			// Reading to EOF returns nil once the client hangs up.
			_, err = io.Copy(io.Discard, peer)
			closed <- err
		}()
		host := inventory.NewHost("silent")
		hostname, port, err := net.SplitHostPort(listener.Addr().String())
		if err != nil {
			t.Fatalf("SplitHostPort: %v", err)
		}
		host.Variables["gear_ssh_hostname"] = hostname
		host.Variables["gear_ssh_port"] = port
		host.Variables["gear_ssh_timeout"] = 1
		target := NewCache(&cli.Config{SSHUser: "test", InsecureHostKeys: true}).For(host)
		// The caller's deadline only stops a hung test.
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()

		start := time.Now()
		_, first := target.Connect(ctx, "")
		elapsed := time.Since(start)
		_, second := target.Connect(ctx, "")

		if !errors.Is(first, context.DeadlineExceeded) || !strings.Contains(first.Error(), "gear_ssh_timeout of 1s") {
			t.Errorf("Connect = %v, want the expired gear_ssh_timeout", first)
		}
		if elapsed < time.Second || elapsed > 3*time.Second {
			t.Errorf("Connect took %v, want about 1s", elapsed)
		}
		select {
		case err := <-closed:
			if err != nil {
				t.Errorf("peer read = %v, want the socket closed", err)
			}
		case <-ctx.Done():
			t.Fatal("silent peer did not observe a closed connection")
		}
		var withdrawn *WithdrawnError
		if !errors.As(second, &withdrawn) || withdrawn.Cause != first {
			t.Errorf("second Connect = %v, want *WithdrawnError carrying %v", second, first)
		}
	})

	// The server spends part of the budget before the handshake, then the
	// agent never answers. A budget restarted for authentication runs long.
	t.Run("blocked agent", func(t *testing.T) {
		config := &ssh.ServerConfig{
			PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) {
				return nil, errors.New("public key rejected")
			},
		}
		signer := newTestEd25519Signer(t)
		config.AddHostKey(signer)
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("listening: %v", err)
		}
		defer listener.Close()
		go func() {
			peer, err := listener.Accept()
			if err != nil {
				return
			}
			defer peer.Close()
			time.Sleep(1200 * time.Millisecond)
			ssh.NewServerConn(peer, config)
		}()
		srv := &testSSHServer{addr: listener.Addr().String()}
		host, cfg := newTestSSHHostWithKey(t, srv, srv.hostKeyLine(signer))
		host.Variables["gear_ssh_timeout"] = 2
		cfg.SSHAgentSocket = filepath.Join(t.TempDir(), "agent")
		agent, err := net.Listen("unix", cfg.SSHAgentSocket)
		if err != nil {
			t.Fatal(err)
		}
		defer agent.Close()
		type request struct {
			bytes int64
			err   error
		}
		asked := make(chan request, 1)
		go func() {
			socket, err := agent.Accept()
			if err != nil {
				asked <- request{err: err}
				return
			}
			defer socket.Close()
			socket.SetReadDeadline(time.Now().Add(5 * time.Second))
			n, err := io.Copy(io.Discard, socket)
			asked <- request{n, err}
		}()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()

		start := time.Now()
		err = NewSSH(host, cfg).Connect(ctx)
		elapsed := time.Since(start)

		if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "gear_ssh_timeout of 2s") {
			t.Errorf("Connect = %v, want the expired gear_ssh_timeout", err)
		}
		if elapsed < 2*time.Second || elapsed > 3*time.Second {
			t.Errorf("Connect took %v, want one 2s budget", elapsed)
		}
		select {
		case got := <-asked:
			if got.bytes == 0 || got.err != nil {
				t.Errorf("agent read %d bytes then %v, want a request followed by the socket closing", got.bytes, got.err)
			}
		case <-ctx.Done():
			t.Fatal("agent did not observe a closed connection")
		}
	})
}
