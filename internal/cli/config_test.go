package cli

import (
	"os"
	"reflect"
	"testing"
)

func TestNewConfigPrecedence(t *testing.T) {
	t.Run("flag wins over environment and default", func(t *testing.T) {
		t.Setenv("GEAR_SSH_USER", "env-user")
		p := &Flags{SSHUser: "flag-user"}
		cfg := NewConfig(p)
		if cfg.SSHUser != "flag-user" {
			t.Errorf("SSHUser = %q, want %q", cfg.SSHUser, "flag-user")
		}
	})

	t.Run("environment wins over default", func(t *testing.T) {
		t.Setenv("GEAR_SSH_USER", "env-user")
		p := &Flags{}
		cfg := NewConfig(p)
		if cfg.SSHUser != "env-user" {
			t.Errorf("SSHUser = %q, want %q", cfg.SSHUser, "env-user")
		}
	})

	t.Run("default port when nothing set", func(t *testing.T) {
		t.Setenv("GEAR_SSH_PORT", "")
		p := &Flags{}
		cfg := NewConfig(p)
		if cfg.SSHPort != defaultSSHPort {
			t.Errorf("SSHPort = %q, want %q", cfg.SSHPort, defaultSSHPort)
		}
	})

	t.Run("flag port wins over environment", func(t *testing.T) {
		t.Setenv("GEAR_SSH_PORT", "2222")
		p := &Flags{SSHPort: "2022"}
		cfg := NewConfig(p)
		if cfg.SSHPort != "2022" {
			t.Errorf("SSHPort = %q, want %q", cfg.SSHPort, "2022")
		}
	})

	t.Run("ssh key path from environment", func(t *testing.T) {
		t.Setenv("GEAR_SSH_PRIVATE_KEY", "/tmp/id_rsa")
		p := &Flags{}
		cfg := NewConfig(p)
		if cfg.SSHKeyPath != "/tmp/id_rsa" {
			t.Errorf("SSHKeyPath = %q, want %q", cfg.SSHKeyPath, "/tmp/id_rsa")
		}
	})

	t.Run("ssh agent socket from standard environment variable", func(t *testing.T) {
		t.Setenv("SSH_AUTH_SOCK", "/tmp/agent.sock")
		p := &Flags{}
		cfg := NewConfig(p)
		if cfg.SSHAgentSocket != "/tmp/agent.sock" {
			t.Errorf("SSHAgentSocket = %q, want %q", cfg.SSHAgentSocket, "/tmp/agent.sock")
		}
	})

	t.Run("roles path from flag", func(t *testing.T) {
		p := &Flags{RolePaths: []string{"roles/a", "roles/b"}}
		cfg := NewConfig(p)
		want := []string{"roles/a", "roles/b"}
		if !reflect.DeepEqual(cfg.RolesPath, want) {
			t.Errorf("RolesPath = %v, want %v", cfg.RolesPath, want)
		}
	})

	t.Run("roles path from environment when no flag", func(t *testing.T) {
		t.Setenv("GEAR_ROLES_PATH", "roles/a"+string(os.PathListSeparator)+"roles/b")
		p := &Flags{}
		cfg := NewConfig(p)
		want := []string{"roles/a", "roles/b"}
		if !reflect.DeepEqual(cfg.RolesPath, want) {
			t.Errorf("RolesPath = %v, want %v", cfg.RolesPath, want)
		}
	})

	t.Run("roles path empty when nothing set", func(t *testing.T) {
		t.Setenv("GEAR_ROLES_PATH", "")
		p := &Flags{}
		cfg := NewConfig(p)
		if len(cfg.RolesPath) != 0 {
			t.Errorf("RolesPath = %v, want empty", cfg.RolesPath)
		}
	})
}
