package cli

import (
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

const defaultSSHPort = "22"

// Config is resolved once at startup. Every field is settled flag, then
// environment, then default - nothing downstream of NewConfig reads the
// environment directly.
type Config struct {
	SSHUser          string
	SSHKeyPath       string
	SSHAgentSocket   string
	KnownHostsPath   string
	SSHPort          string
	InsecureHostKeys bool
	RolesPath        []string
	LogPath          string
}

func NewConfig(p *Flags) *Config {
	return &Config{
		SSHUser:          resolveString(p.SSHUser, "GEAR_SSH_USER", defaultSSHUser()),
		SSHKeyPath:       resolveString(p.SSHKeyPath, "GEAR_SSH_PRIVATE_KEY", ""),
		SSHAgentSocket:   resolveString(p.SSHAgentSocket, "SSH_AUTH_SOCK", ""),
		KnownHostsPath:   resolveString(p.KnownHostsPath, "GEAR_SSH_KNOWN_HOSTS", defaultKnownHostsPath()),
		SSHPort:          resolveString(p.SSHPort, "GEAR_SSH_PORT", defaultSSHPort),
		InsecureHostKeys: p.InsecureHostKeys,
		RolesPath:        resolveRolesPath(p.RolePaths),
		LogPath:          resolveString(p.LogPath, "GEAR_LOG", ""),
	}
}

func resolveString(flagValue, envKey, defaultValue string) string {
	if flagValue != "" {
		return flagValue
	}
	if envValue := os.Getenv(envKey); envValue != "" {
		return envValue
	}
	return defaultValue
}

func resolveRolesPath(flagValue []string) []string {
	if len(flagValue) > 0 {
		return flagValue
	}
	if envValue := os.Getenv("GEAR_ROLES_PATH"); envValue != "" {
		return strings.Split(envValue, string(os.PathListSeparator))
	}
	return nil
}

func defaultSSHUser() string {
	if u, err := user.Current(); err == nil {
		return u.Username
	}
	return ""
}

func defaultKnownHostsPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".ssh", "known_hosts")
}
