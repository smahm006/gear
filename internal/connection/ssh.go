// SSH reuses the authenticated client for a host. Each command gets its
// own session because an SSH session can run only one command.

package connection

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"golang.org/x/crypto/ssh"
)

// SSH drives a host over ssh, keeping one *ssh.Client warm across
// however many commands it is asked to run (D17): a session is single-use,
// so each Execute opens and closes its own.
type SSH struct {
	Host   *inventory.Host
	Config *cli.Config
	Client *ssh.Client
}

func NewSSH(host *inventory.Host, cfg *cli.Config) *SSH {
	return &SSH{Host: host, Config: cfg}
}

func (s *SSH) Connect(ctx context.Context) error {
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
		return fmt.Errorf("failed to connect to host %s: %w", s.Host.Name, err)
	}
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
		return fmt.Errorf("failed to connect to host %s: %w", s.Host.Name, err)
	}
	s.Client = ssh.NewClient(sshConn, chans, reqs)
	return nil
}

func (s *SSH) Close(ctx context.Context) error {
	if s.Client == nil {
		return nil
	}
	return s.Client.Close()
}

func (s *SSH) WhoAmI(ctx context.Context) (string, error) {
	user := sshUser(s.Host, s.Config)
	if user == "" {
		return "", fmt.Errorf("could not resolve a username for host %s", s.Host.Name)
	}
	return user, nil
}

func (s *SSH) Execute(ctx context.Context, command, sudo string) *exchange.TaskResponse {
	full, err := wrapCommand(command, s.Host.Environment, sudo)
	if err != nil {
		return failedResponse(command, "", "", err)
	}

	session, err := s.Client.NewSession()
	if err != nil {
		return failedResponse(command, "", "", err)
	}
	defer session.Close()

	stdout := newBoundedBuffer(captureLimit)
	stderr := newBoundedBuffer(captureLimit)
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
		return failedResponse(command, stdout.String(), stderr.String(), ctx.Err())
	case runErr := <-done:
		return commandResponse(command, stdout.String(), stderr.String(), runErr)
	}
}
