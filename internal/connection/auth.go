// SSH authentication and host key verification use the host's inventory
// settings and the configuration resolved at startup. Explicit keys take
// priority over the agent, with password authentication as a fallback.

package connection

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"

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

// hostKeyCheckingDisabled checks the global flag and the host's verification
// setting.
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

// hostKeyAlgorithms orders the host key algorithms to offer addr so that the
// server presents a key the callback can verify. A server holds several keys
// and known_hosts often records only one of them. It returns nil, keeping the
// library's defaults, when no key is recorded.
func hostKeyAlgorithms(callback ssh.HostKeyCallback, addr string, remote net.Addr) []string {
	// The callback lists a host's recorded keys only in the error it returns
	// for a key that matches none of them.
	var keyErr *knownhosts.KeyError
	if !errors.As(callback(addr, remote, probeKey{}), &keyErr) || len(keyErr.Want) == 0 {
		return nil
	}
	recorded := make(map[string]bool)
	for _, known := range keyErr.Want {
		recorded[known.Key.Type()] = true
	}

	// Every algorithm stays on offer, so this changes only which one wins.
	// ssh-rsa comes last, as servers too old for SHA-2 signatures need it.
	all := append(ssh.SupportedAlgorithms().HostKeys, ssh.InsecureAlgorithms().HostKeys...)
	rank := func(algorithm string) int {
		switch {
		// Certificates stay ahead for hosts trusted through @cert-authority.
		case strings.Contains(algorithm, "-cert-"):
			return 0
		case recorded[keyType(algorithm)]:
			return 1
		default:
			return 2
		}
	}
	slices.SortStableFunc(all, func(a, b string) int { return rank(a) - rank(b) })
	return all
}

// keyType returns the key type that signs with algorithm, as known_hosts
// names it. RSA keys alone sign with algorithms named differently.
func keyType(algorithm string) string {
	switch algorithm {
	case ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512:
		return ssh.KeyAlgoRSA
	}
	return algorithm
}

// probeKey is a public key that no known_hosts entry can match.
type probeKey struct{}

func (probeKey) Type() string                        { return "gear-probe" }
func (probeKey) Marshal() []byte                     { return []byte("gear-probe") }
func (probeKey) Verify([]byte, *ssh.Signature) error { return errors.New("probe key cannot verify") }
