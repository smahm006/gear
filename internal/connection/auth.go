// SSH authentication and host key verification use the host's inventory
// settings and the configuration resolved at startup. Explicit keys take
// priority over the agent, with password authentication as a fallback.

package connection

import (
	"context"
	"fmt"
	"net"
	"os"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// sshUser resolves the username for host: the host's own gear_ssh_user if
// set, else cfg.SSHUser.
func sshUser(host *inventory.Host, cfg *cli.Config) string {
	if v, ok := host.Var("gear_ssh_user"); ok {
		return fmt.Sprint(v)
	}
	return cfg.SSHUser
}

// sshHostname resolves the address to dial: the host's own
// gear_ssh_hostname if set, else its inventory name.
func sshHostname(host *inventory.Host) string {
	if v, ok := host.Var("gear_ssh_hostname"); ok {
		return fmt.Sprint(v)
	}
	return host.Name
}

// sshPort resolves the port to dial: the host's own gear_ssh_port if set,
// else cfg.SSHPort.
func sshPort(host *inventory.Host, cfg *cli.Config) string {
	if v, ok := host.Var("gear_ssh_port"); ok {
		return fmt.Sprint(v)
	}
	return cfg.SSHPort
}

// sshAuth selects one authentication method. Agent-backed signers need
// their socket until the handshake finishes, even on authentication failure.
func sshAuth(ctx context.Context, host *inventory.Host, cfg *cli.Config) (ssh.AuthMethod, net.Conn, error) {
	keyPath := cfg.SSHKeyPath
	if v, ok := host.Var("gear_ssh_private_key"); ok {
		keyPath = fmt.Sprint(v)
	}
	if keyPath != "" {
		data, err := os.ReadFile(keyPath)
		if err != nil {
			return nil, nil, fmt.Errorf("reading ssh private key: %w", err)
		}
		signer, err := ssh.ParsePrivateKey(data)
		if err != nil {
			return nil, nil, fmt.Errorf("parsing ssh private key %q: %w", keyPath, err)
		}
		return ssh.PublicKeys(signer), nil, nil
	}

	if cfg.SSHAgentSocket != "" {
		var d net.Dialer
		conn, err := d.DialContext(ctx, "unix", cfg.SSHAgentSocket)
		if err == nil {
			client := agent.NewClient(conn)
			return ssh.PublicKeysCallback(client.Signers), conn, nil
		}
	}

	password := ""
	if v, ok := host.Var("gear_ssh_password"); ok {
		password = fmt.Sprint(v)
	}
	return ssh.Password(password), nil, nil
}

// hostKeyCheckingDisabled reports whether known_hosts verification should
// be skipped for host: the --insecure-host-keys flag, or the host's own
// gear_ssh_host_key_checking set to false (D14).
func hostKeyCheckingDisabled(host *inventory.Host, cfg *cli.Config) bool {
	if cfg.InsecureHostKeys {
		return true
	}
	if v, ok := host.Var("gear_ssh_host_key_checking"); ok {
		if enabled, ok := v.(bool); ok && !enabled {
			return true
		}
	}
	return false
}

// hostKeyCallback builds the callback that verifies a host's key against
// cfg.KnownHostsPath, or one that accepts any key when checking is
// disabled for host.
func hostKeyCallback(host *inventory.Host, cfg *cli.Config) (ssh.HostKeyCallback, error) {
	if hostKeyCheckingDisabled(host, cfg) {
		return ssh.InsecureIgnoreHostKey(), nil
	}
	callback, err := knownhosts.New(cfg.KnownHostsPath)
	if err != nil {
		return nil, fmt.Errorf("loading known_hosts %q: %w", cfg.KnownHostsPath, err)
	}
	return callback, nil
}
