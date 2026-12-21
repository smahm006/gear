package connection

import (
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"net"
	"os/exec"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// testSSHServer is an in-process sshd stand-in bound to 127.0.0.1:0. It
// really execs whatever command it is asked to run through /bin/sh -c, so
// tests exercise a real round trip - real exit codes, real stdout/stderr,
// a real process a context can abandon - rather than a mock that merely
// echoes back what the test expects.
type testSSHServer struct {
	addr      string
	signer    ssh.Signer
	listener  net.Listener
	password  string
	publicKey ed25519.PublicKey
}

// startTestSSHServer starts the server and registers its shutdown with
// t.Cleanup. password is the only credential accepted; every other
// password or public key is rejected.
func startTestSSHServer(t *testing.T, password string) *testSSHServer {
	t.Helper()

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generating host key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("building host signer: %v", err)
	}

	config := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if string(pass) == password {
				return nil, nil
			}
			return nil, fmt.Errorf("password rejected for %q", c.User())
		},
	}
	config.AddHostKey(signer)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listening: %v", err)
	}

	srv := &testSSHServer{
		addr:      listener.Addr().String(),
		signer:    signer,
		listener:  listener,
		password:  password,
		publicKey: pub,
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

// handleSession serves either one "exec" request (the shape Execute's
// one-session-per-command design produces, replied to with a real
// exit-status) per channel.
func handleSession(channel ssh.Channel, requests <-chan *ssh.Request) {
	defer channel.Close()
	for req := range requests {
		switch req.Type {
		case "exec":
			var payload struct{ Command string }
			ssh.Unmarshal(req.Payload, &payload)
			req.Reply(true, nil)

			cmd := exec.Command("/bin/sh", "-c", payload.Command)
			cmd.Stdout = channel
			cmd.Stderr = channel.Stderr()
			runErr := cmd.Run()

			status := 0
			if runErr != nil {
				if exitErr, ok := runErr.(*exec.ExitError); ok {
					status = exitErr.ExitCode()
				} else {
					status = 1
				}
			}
			channel.SendRequest("exit-status", false, ssh.Marshal(&struct{ Status uint32 }{uint32(status)}))
			return
		default:
			if req.WantReply {
				req.Reply(false, nil)
			}
		}
	}
}

// knownHostsLine returns a known_hosts entry for addr that verifies against
// s's host key.
func (s *testSSHServer) knownHostsLine(addr string) string {
	return knownhosts.Line([]string{knownhosts.Normalize(addr)}, s.signer.PublicKey())
}

// wrongHostKeyLine returns a syntactically valid known_hosts entry for addr
// that verifies against a key other than s's - used to pin the "known_hosts
// mismatch refuses to connect" behaviour.
func wrongHostKeyLine(t *testing.T, addr string) string {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generating decoy key: %v", err)
	}
	signer, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatalf("building decoy public key: %v", err)
	}
	return knownhosts.Line([]string{knownhosts.Normalize(addr)}, signer)
}
