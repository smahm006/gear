package connection

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

const testSSHPassword = "hunter2"

// newTestSSHHost builds a host wired to dial srv over loopback, verifying
// against a known_hosts file written with srv's real key.
func newTestSSHHost(t *testing.T, srv *testSSHServer) (*inventory.Host, *cli.Config) {
	t.Helper()
	hostname, port, err := net.SplitHostPort(srv.addr)
	if err != nil {
		t.Fatalf("splitting server address %q: %v", srv.addr, err)
	}

	knownHostsPath := filepath.Join(t.TempDir(), "known_hosts")
	line := srv.knownHostsLine(srv.addr)
	if err := os.WriteFile(knownHostsPath, []byte(line+"\n"), 0o600); err != nil {
		t.Fatalf("writing known_hosts: %v", err)
	}

	host := inventory.NewHost(hostname)
	host.Variables["gear_ssh_port"] = port
	host.Variables["gear_ssh_password"] = testSSHPassword

	cfg := &cli.Config{
		SSHUser:        "testuser",
		KnownHostsPath: knownHostsPath,
	}
	return host, cfg
}

func connectedSSH(t *testing.T, srv *testSSHServer) *SSH {
	t.Helper()
	host, cfg := newTestSSHHost(t, srv)
	conn := NewSSH(host, cfg)
	if err := conn.Connect(context.Background()); err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	return conn
}

func TestSSHTwoCommandsOverOneConnection(t *testing.T) {
	srv := startTestSSHServer(t, testSSHPassword)
	conn := connectedSSH(t, srv)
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

func TestSSHExitCodePropagates(t *testing.T) {
	srv := startTestSSHServer(t, testSSHPassword)
	conn := connectedSSH(t, srv)

	resp := conn.Execute(context.Background(), "exit 42", "")
	if resp.CommandResult.RC != 42 {
		t.Fatalf("RC = %d, want 42", resp.CommandResult.RC)
	}
}

func TestSSHStdoutAndStderrNotSwapped(t *testing.T) {
	srv := startTestSSHServer(t, testSSHPassword)
	conn := connectedSSH(t, srv)

	resp := conn.Execute(context.Background(), "echo out-marker; echo err-marker 1>&2", "")
	if !strings.Contains(resp.CommandResult.Out, "out-marker") {
		t.Errorf("stdout = %q, want to contain %q", resp.CommandResult.Out, "out-marker")
	}
	if strings.Contains(resp.CommandResult.Out, "err-marker") {
		t.Errorf("stdout = %q, must not contain stderr content", resp.CommandResult.Out)
	}
	if !strings.Contains(resp.CommandResult.Err, "err-marker") {
		t.Errorf("stderr = %q, want to contain %q", resp.CommandResult.Err, "err-marker")
	}
	if strings.Contains(resp.CommandResult.Err, "out-marker") {
		t.Errorf("stderr = %q, must not contain stdout content", resp.CommandResult.Err)
	}
}

func TestSSHOutputRetainedOnFailure(t *testing.T) {
	srv := startTestSSHServer(t, testSSHPassword)
	conn := connectedSSH(t, srv)

	resp := conn.Execute(context.Background(), "echo kept-on-failure; exit 1", "")
	if resp.CommandResult.RC != 1 {
		t.Fatalf("RC = %d, want 1", resp.CommandResult.RC)
	}
	if !strings.Contains(resp.CommandResult.Out, "kept-on-failure") {
		t.Errorf("Out = %q, want it to retain output from the failed command", resp.CommandResult.Out)
	}
}

func TestSSHOutputTruncatedAtCap(t *testing.T) {
	srv := startTestSSHServer(t, testSSHPassword)
	conn := connectedSSH(t, srv)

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
}

func TestSSHEnvironmentIsQuotedNotInterpreted(t *testing.T) {
	srv := startTestSSHServer(t, testSSHPassword)
	host, cfg := newTestSSHHost(t, srv)
	host.Environment["GREETING"] = "hi; touch /tmp/should-not-exist"
	conn := NewSSH(host, cfg)
	if err := conn.Connect(context.Background()); err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })

	resp := conn.Execute(context.Background(), "echo $GREETING", "")
	if resp.CommandResult.RC != 0 {
		t.Fatalf("RC = %d, want 0; stderr=%q", resp.CommandResult.RC, resp.CommandResult.Err)
	}
	if strings.TrimSpace(resp.CommandResult.Out) != "hi; touch /tmp/should-not-exist" {
		t.Errorf("Out = %q, want the literal hostile value, not an interpreted command", resp.CommandResult.Out)
	}
}

func TestSSHKnownHostsMismatchRefuses(t *testing.T) {
	srv := startTestSSHServer(t, testSSHPassword)
	host, cfg := newTestSSHHost(t, srv)

	knownHostsPath := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(knownHostsPath, []byte(wrongHostKeyLine(t, srv.addr)+"\n"), 0o600); err != nil {
		t.Fatalf("writing known_hosts: %v", err)
	}
	cfg.KnownHostsPath = knownHostsPath

	conn := NewSSH(host, cfg)
	err := conn.Connect(context.Background())
	if err == nil {
		t.Fatal("Connect() error = nil, want a host key mismatch")
	}
}

// A server usually holds several host keys while known_hosts records only one
// of them, so the client has to ask for a type it can verify.
func TestSSHNegotiatesRecordedHostKeyType(t *testing.T) {
	ecdsaKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generating ecdsa key: %v", err)
	}
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generating rsa key: %v", err)
	}
	ecdsaSigner := testSigner(t, ecdsaKey)
	rsaSigner := testSigner(t, rsaKey)
	srv := startTestSSHServer(t, testSSHPassword, ecdsaSigner, rsaSigner)
	addr := knownhosts.Normalize(srv.addr)

	tests := []struct {
		name    string
		line    string
		wantErr bool
	}{
		{name: "ed25519", line: srv.knownHostsLine(srv.addr)},
		{name: "ecdsa", line: knownhosts.Line([]string{addr}, ecdsaSigner.PublicKey())},
		{name: "rsa", line: knownhosts.Line([]string{addr}, rsaSigner.PublicKey())},
		{name: "changed key", line: wrongHostKeyLine(t, srv.addr), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			host, cfg := newTestSSHHost(t, srv)
			if err := os.WriteFile(cfg.KnownHostsPath, []byte(tt.line+"\n"), 0o600); err != nil {
				t.Fatalf("writing known_hosts: %v", err)
			}

			conn := NewSSH(host, cfg)
			err := conn.Connect(context.Background())
			defer conn.Close(context.Background())
			if (err != nil) != tt.wantErr {
				t.Errorf("Connect() error = %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}

// Preferring the recorded key types must not demote certificates, or a host
// trusted through @cert-authority would present a plain key and be refused.
func TestSSHCertificateAuthorityOutranksPlainKeys(t *testing.T) {
	_, caPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generating authority key: %v", err)
	}
	ca := testSigner(t, caPrivate)
	_, hostPrivate, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generating certified key: %v", err)
	}
	certified := testSigner(t, hostPrivate)
	cert := &ssh.Certificate{
		Key:             certified.PublicKey(),
		CertType:        ssh.HostCert,
		ValidPrincipals: []string{"127.0.0.1"},
		ValidBefore:     ssh.CertTimeInfinity,
	}
	if err := cert.SignCert(rand.Reader, ca); err != nil {
		t.Fatalf("signing host certificate: %v", err)
	}
	certSigner, err := ssh.NewCertSigner(cert, certified)
	if err != nil {
		t.Fatalf("building certificate signer: %v", err)
	}

	srv := startTestSSHServer(t, testSSHPassword, certSigner)
	host, cfg := newTestSSHHost(t, srv)
	line := "@cert-authority " + knownhosts.Line([]string{knownhosts.Normalize(srv.addr)}, ca.PublicKey())
	if err := os.WriteFile(cfg.KnownHostsPath, []byte(line+"\n"), 0o600); err != nil {
		t.Fatalf("writing known_hosts: %v", err)
	}

	conn := NewSSH(host, cfg)
	if err := conn.Connect(context.Background()); err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
	conn.Close(context.Background())
}

func testSigner(t *testing.T, key crypto.Signer) ssh.Signer {
	t.Helper()
	signer, err := ssh.NewSignerFromSigner(key)
	if err != nil {
		t.Fatalf("building signer: %v", err)
	}
	return signer
}

func TestSSHInsecureHostKeysBypassesMismatch(t *testing.T) {
	srv := startTestSSHServer(t, testSSHPassword)
	host, cfg := newTestSSHHost(t, srv)

	knownHostsPath := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(knownHostsPath, []byte(wrongHostKeyLine(t, srv.addr)+"\n"), 0o600); err != nil {
		t.Fatalf("writing known_hosts: %v", err)
	}
	cfg.KnownHostsPath = knownHostsPath
	cfg.InsecureHostKeys = true

	conn := NewSSH(host, cfg)
	if err := conn.Connect(context.Background()); err != nil {
		t.Fatalf("Connect() error = %v, want --insecure-host-keys to bypass the mismatch", err)
	}
	conn.Close(context.Background())
}

func TestSSHContextCancellationAbortsCommand(t *testing.T) {
	srv := startTestSSHServer(t, testSSHPassword)
	conn := connectedSSH(t, srv)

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
}

func TestSSHClosesAgentAfterHandshake(t *testing.T) {
	host, cfg := newTestSSHHost(t, startTestSSHServer(t, testSSHPassword))
	cfg.SSHAgentSocket = filepath.Join(t.TempDir(), "agent")
	listener, err := net.Listen("unix", cfg.SSHAgentSocket)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	conn := NewSSH(host, cfg)
	// The password-only test server rejects public key authentication.
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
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
}

// A peer that accepts the connection but never speaks SSH must not hold a
// cancelled run open.
func TestSSHContextCancellationInterruptsHandshake(t *testing.T) {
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
}
