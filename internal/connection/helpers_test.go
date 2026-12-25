package connection

import (
	"crypto"
	"os/exec"
	"testing"

	"golang.org/x/crypto/ssh"
)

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

func testSigner(t *testing.T, key crypto.Signer) ssh.Signer {
	t.Helper()
	signer, err := ssh.NewSignerFromSigner(key)
	if err != nil {
		t.Fatalf("building signer: %v", err)
	}
	return signer
}
