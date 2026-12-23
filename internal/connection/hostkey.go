// Host key negotiation and verification use the same known_hosts callback.
// Negotiation only orders the offers. The handshake still verifies the key.

package connection

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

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
	var key_err *knownhosts.KeyError
	if !errors.As(callback(addr, remote, probeKey{}), &key_err) || len(key_err.Want) == 0 {
		return nil
	}
	recorded := make(map[string]bool)
	for _, known := range key_err.Want {
		recorded[known.Key.Type()] = true
	}

	// Keep legacy RSA signatures behind SHA-2 within each preference group.
	all := append(ssh.SupportedAlgorithms().HostKeys, ssh.InsecureAlgorithms().HostKeys...)
	rank := func(algorithm string) int {
		switch {
		// Certificates stay ahead for hosts trusted through @cert-authority.
		case strings.Contains(algorithm, "-cert-"):
			return 0
		case recorded[hostKeyType(algorithm)]:
			return 1
		default:
			return 2
		}
	}
	slices.SortStableFunc(all, func(a, b string) int { return rank(a) - rank(b) })
	return all
}

// hostKeyType returns the key type that signs with algorithm, as known_hosts
// names it. RSA keys alone sign with algorithms named differently.
func hostKeyType(algorithm string) string {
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
