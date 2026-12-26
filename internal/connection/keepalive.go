// A peer can stop answering while its TCP connection stays open, which leaves
// a command waiting forever. Each live SSH client is therefore probed at the
// protocol level, whether or not it is running anything. Only replies count:
// a quiet command on a responsive server runs for as long as it needs.

package connection

import (
	"context"
	"fmt"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	keepaliveInterval = 15 * time.Second
	// keepaliveMisses is how many intervals in a row a probe may go
	// unanswered before the peer counts as dead.
	keepaliveMisses = 3
	// keepaliveRequest asks for nothing. Servers that do not know it decline,
	// which is a reply all the same.
	keepaliveRequest = "keepalive@openssh.com"
)

// UnresponsiveError reports a peer that stopped answering keepalives.
type UnresponsiveError struct {
	Silence time.Duration
}

func (e *UnresponsiveError) Error() string {
	return fmt.Sprintf("no reply to SSH keepalives for %s", e.Silence)
}

// watch probes client until ctx ends or the connection fails. A failed
// connection is closed, which releases everything waiting on it.
func (s *SSH) watch(ctx context.Context, client *ssh.Client, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	// The library sends one request awaiting a reply at a time, so a single
	// probe is outstanding and the ticker counts how long it has waited.
	reply := make(chan error, 1)
	waiting := false
	missed := 0
	var cause error
	for cause == nil {
		select {
		case <-ctx.Done():
			if waiting {
				// Close closes the client, which ends the probe.
				<-reply
			}
			return
		case err := <-reply:
			waiting, missed, cause = false, 0, err
		case <-ticker.C:
			if !waiting {
				waiting = true
				go func() {
					_, _, err := client.SendRequest(keepaliveRequest, true, nil)
					reply <- err
				}()
				continue
			}
			if missed++; missed == keepaliveMisses {
				cause = &UnresponsiveError{Silence: keepaliveMisses * interval}
			}
		}
	}
	// Close ends the context before it closes the client, so an error it
	// provoked is not a failure of the peer.
	if ctx.Err() == nil {
		// Record the cause first: closing releases commands that report it.
		lost := s.lose(cause)
		client.Close()
		if s.onLost != nil {
			s.onLost(lost)
		}
	}
	if waiting {
		<-reply
	}
}

// lose records the first failure of the established connection and returns it,
// so that everyone who notices the loss reports the same one.
func (s *SSH) lose(cause error) *LostError {
	s.lost.CompareAndSwap(nil, &LostError{Host: s.Host.Name, Cause: cause})
	return s.lost.Load()
}
