// SSH authentication uses the host's inventory
// settings and the configuration resolved at startup. Explicit keys take
// priority over the agent, with password authentication as a fallback.

package connection

import (
	"context"
	"fmt"
	"net"
	"os"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/secrets"
)

const defaultSSHTimeout = 15 * time.Second

// RegisterCredentials records every password authentication could use, whether
// or not a host is ever dialed. A private key setting is a path, not a secret.
func RegisterCredentials(registry *secrets.Registry, inv *inventory.Inventory) {
	for _, host := range inv.Hosts {
		if password, ok := host.Variables["gear_ssh_password"].(string); ok {
			registry.Register(password)
		}
	}
}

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

// sshTimeout resolves the establishment budget for host: the host's own
// gear_ssh_timeout in seconds if set, else defaultSSHTimeout. Inventory
// loading has already validated the value.
func sshTimeout(host *inventory.Host) time.Duration {
	if seconds, ok := host.Variables["gear_ssh_timeout"].(int); ok {
		return time.Duration(seconds) * time.Second
	}
	return defaultSSHTimeout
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
