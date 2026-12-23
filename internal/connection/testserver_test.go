package connection

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"net"
	"os/exec"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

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

func testSigner(t *testing.T, key crypto.Signer) ssh.Signer {
	t.Helper()
	signer, err := ssh.NewSignerFromSigner(key)
	if err != nil {
		t.Fatalf("building signer: %v", err)
	}
	return signer
}
