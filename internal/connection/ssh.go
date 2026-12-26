// SSH reuses the authenticated client for a host. Each command gets its
// own session because an SSH session can run only one command.

package connection

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync/atomic"
	"time"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/inventory"
	"golang.org/x/crypto/ssh"
)

// LostError reports that the established connection to a host stopped working.
// A command already submitted may or may not have run.
type LostError struct {
	Host  string
	Cause error
}

func (e *LostError) Error() string {
	return fmt.Sprintf("connection to host %s lost: %v", e.Host, e.Cause)
}

func (e *LostError) Unwrap() error { return e.Cause }

// SSH reuses one client across commands. Each command needs a fresh session.
type SSH struct {
	Host   *inventory.Host
	Config *cli.Config
	Client *ssh.Client

	keepaliveInterval time.Duration
	// onLost is told when a keepalive finds the connection dead, which may
	// happen while no command is running.
	onLost func(*LostError)
	lost   atomic.Pointer[LostError]
	// stopWatch ends the keepalive worker and watched closes once it has.
	stopWatch context.CancelFunc
	watched   chan struct{}
}

func NewSSH(host *inventory.Host, cfg *cli.Config) *SSH {
	return &SSH{Host: host, Config: cfg, keepaliveInterval: keepaliveInterval}
}

// Connect establishes the client within one time budget for the host, covering
// every step from name resolution to authentication. The budget ends with
// setup and never limits the established session.
func (s *SSH) Connect(ctx context.Context) error {
	timeout := sshTimeout(s.Host)
	setup, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	err := s.establish(setup)
	if err == nil {
		return nil
	}
	// The dialer can report a deadline moments before the context does.
	if deadline, _ := setup.Deadline(); !time.Now().Before(deadline) {
		<-setup.Done()
	}
	switch {
	case ctx.Err() != nil:
		err = ctx.Err()
	case setup.Err() != nil:
		err = fmt.Errorf("gear_ssh_timeout of %s expired: %w", timeout, context.DeadlineExceeded)
	}
	return fmt.Errorf("failed to connect to host %s: %w", s.Host.Name, err)
}

// establish sets s.Client, abandoning the attempt when ctx ends.
func (s *SSH) establish(ctx context.Context) error {
	auth, socket, err := sshAuth(ctx, s.Host, s.Config)
	if err != nil {
		return err
	}
	if socket != nil {
		defer socket.Close()
	}
	callback, err := hostKeyCallback(s.Host, s.Config)
	if err != nil {
		return err
	}
	clientConfig := &ssh.ClientConfig{
		User:            sshUser(s.Host, s.Config),
		Auth:            []ssh.AuthMethod{auth},
		HostKeyCallback: callback,
	}

	addr := net.JoinHostPort(sshHostname(s.Host), sshPort(s.Host, s.Config))
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	clientConfig.HostKeyAlgorithms = hostKeyAlgorithms(callback, addr, conn.RemoteAddr())
	// The handshake takes no context. Closing the socket is the only way to
	// interrupt one with a peer that accepts the connection and goes silent.
	// The agent may be waiting on the user to approve a signature.
	stop := context.AfterFunc(ctx, func() {
		conn.Close()
		if socket != nil {
			socket.Close()
		}
	})
	sshConn, chans, reqs, err := ssh.NewClientConn(conn, addr, clientConfig)
	if !stop() {
		err = ctx.Err()
	}
	if err != nil {
		conn.Close()
		return err
	}
	s.Client = ssh.NewClient(sshConn, chans, reqs)
	s.startWatch()
	return nil
}

// startWatch runs the keepalive worker, which outlives setup and ends only on
// Close or a failure.
func (s *SSH) startWatch() {
	ctx, cancel := context.WithCancel(context.Background())
	s.stopWatch, s.watched = cancel, make(chan struct{})
	go func() {
		defer close(s.watched)
		s.watch(ctx, s.Client, s.keepaliveInterval)
	}()
}

func (s *SSH) Close(ctx context.Context) error {
	if s.Client == nil {
		return nil
	}
	s.stopWatch()
	// Closing first releases a probe the worker is still waiting on.
	err := s.Client.Close()
	<-s.watched
	return err
}

func (s *SSH) WhoAmI(ctx context.Context) (string, error) {
	user := sshUser(s.Host, s.Config)
	if user == "" {
		return "", fmt.Errorf("could not resolve a username for host %s", s.Host.Name)
	}
	return user, nil
}

func (s *SSH) Execute(ctx context.Context, command, sudo string, capture Capture) *exchange.TaskResponse {
	full, err := wrapCommand(command, s.Host.Environment, sudo)
	if err != nil {
		return notStarted(command, err)
	}

	session, err := s.Client.NewSession()
	if err != nil {
		// A server that refuses a channel is still answering.
		var refused *ssh.OpenChannelError
		if !errors.As(err, &refused) {
			err = s.classify(ctx, err)
		}
		return notStarted(command, err)
	}
	defer session.Close()

	stdout, stderr := capture.buffers()
	session.Stdout = stdout
	session.Stderr = stderr

	done := make(chan error, 1)
	go func() { done <- session.Run(full) }()

	select {
	case <-ctx.Done():
		// OpenSSH holds its side of the channel open until the command
		// exits, so kill it and bound the wait. A command this user cannot
		// signal, such as one under sudo, keeps running on the host.
		_ = session.Signal(ssh.SIGKILL)
		session.Close()
		select {
		case <-done:
		case <-time.After(killGracePeriod):
		}
		return failedResponse(commandResult(command, capture, stdout, stderr), ctx.Err())
	case runErr := <-done:
		// An exit status proves the connection carried the command through.
		var exit *ssh.ExitError
		if runErr != nil && !errors.As(runErr, &exit) {
			runErr = s.classify(ctx, runErr)
		}
		return commandResponse(commandResult(command, capture, stdout, stderr), runErr)
	}
}

// classify tells a dead connection from a failure confined to one session,
// which the SSH library can report identically. It asks the server for any
// reply and never repeats the command. It returns a *LostError when none can
// arrive, and otherwise the original error.
func (s *SSH) classify(ctx context.Context, cause error) error {
	probe := make(chan error, 1)
	go func() {
		// A server declining the request still counts as a reply.
		_, _, err := s.Client.SendRequest(keepaliveRequest, true, nil)
		probe <- err
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-probe:
		if err != nil {
			return s.lose(cause)
		}
		return cause
	}
}
