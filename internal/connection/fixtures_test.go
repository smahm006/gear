package connection

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

const testSSHPassword = "hunter2"

// testSSHServer runs commands via /bin/sh on loopback to exercise exit codes,
// streams and cancellation.
type testSSHServer struct {
	addr     string
	signer   ssh.Signer
	listener net.Listener
}

// startTestSSHServer starts the server and registers its shutdown with
// t.Cleanup. password is the only credential accepted; every other
// password or public key is rejected. The server always holds an ed25519 host
// key and also offers any extra ones.
func startTestSSHServer(t *testing.T, password string, extra ...ssh.Signer) *testSSHServer {
	t.Helper()

	signer := newTestEd25519Signer(t)
	config := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if string(pass) == password {
				return nil, nil
			}
			return nil, fmt.Errorf("password rejected for %q", c.User())
		},
	}
	config.AddHostKey(signer)
	for _, key := range extra {
		config.AddHostKey(key)
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listening: %v", err)
	}

	srv := &testSSHServer{
		addr:     listener.Addr().String(),
		signer:   signer,
		listener: listener,
	}

	go srv.serve(config)
	t.Cleanup(func() { listener.Close() })
	return srv
}

func (s *testSSHServer) serve(config *ssh.ServerConfig) {
	for {
		nConn, err := s.listener.Accept()
		if err != nil {
			return
		}
		go s.handleConn(nConn, config)
	}
}

func (s *testSSHServer) handleConn(nConn net.Conn, config *ssh.ServerConfig) {
	conn, chans, reqs, err := ssh.NewServerConn(nConn, config)
	if err != nil {
		return
	}
	defer conn.Close()
	go ssh.DiscardRequests(reqs)
	for newChannel := range chans {
		if newChannel.ChannelType() != "session" {
			newChannel.Reject(ssh.UnknownChannelType, "unsupported channel type")
			continue
		}
		channel, requests, err := newChannel.Accept()
		if err != nil {
			continue
		}
		go handleSession(channel, requests)
	}
}

func (s *testSSHServer) hostKeyLine(key ssh.Signer) string {
	return knownhosts.Line([]string{knownhosts.Normalize(s.addr)}, key.PublicKey())
}

func newTestEd25519Signer(t *testing.T) ssh.Signer {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generating Ed25519 key: %v", err)
	}
	return testSigner(t, key)
}

// newTestSSHHost builds a host wired to dial srv over loopback, verifying
// against a known_hosts file written with srv's real key.
func newTestSSHHost(t *testing.T, srv *testSSHServer) (*inventory.Host, *cli.Config) {
	t.Helper()
	return newTestSSHHostWithKey(t, srv, srv.hostKeyLine(srv.signer))
}

func newTestSSHHostWithKey(t *testing.T, srv *testSSHServer, line string) (*inventory.Host, *cli.Config) {
	t.Helper()
	hostname, port, err := net.SplitHostPort(srv.addr)
	if err != nil {
		t.Fatalf("splitting server address %q: %v", srv.addr, err)
	}

	known_hosts := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(known_hosts, []byte(line+"\n"), 0o600); err != nil {
		t.Fatalf("writing known_hosts: %v", err)
	}

	host := inventory.NewHost(hostname)
	host.Variables["gear_ssh_port"] = port
	host.Variables["gear_ssh_password"] = testSSHPassword

	cfg := &cli.Config{
		SSHUser:        "testuser",
		KnownHostsPath: known_hosts,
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
