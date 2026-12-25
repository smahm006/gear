package cli

import (
	"os"
	"slices"
	"testing"
)

func TestNewConfigPrecedence(t *testing.T) {
	t.Run("flags", func(t *testing.T) {
		t.Setenv("GEAR_SSH_USER", "env-user")
		t.Setenv("GEAR_SSH_PORT", "2222")
		p := &Flags{SSHUser: "flag-user", SSHPort: "2022", RolePaths: []string{"roles/a", "roles/b"}}

		cfg := NewConfig(p)

		if cfg.SSHUser != "flag-user" {
			t.Errorf("SSHUser = %q, want %q", cfg.SSHUser, "flag-user")
		}
		if cfg.SSHPort != "2022" {
			t.Errorf("SSHPort = %q, want %q", cfg.SSHPort, "2022")
		}
		if want := []string{"roles/a", "roles/b"}; !slices.Equal(cfg.RolesPath, want) {
			t.Errorf("RolesPath = %v, want %v", cfg.RolesPath, want)
		}
	})

	t.Run("environment", func(t *testing.T) {
		t.Setenv("GEAR_SSH_USER", "env-user")
		t.Setenv("GEAR_SSH_PORT", "")
		t.Setenv("GEAR_SSH_PRIVATE_KEY", "/tmp/id_rsa")
		t.Setenv("SSH_AUTH_SOCK", "/tmp/agent.sock")
		t.Setenv("GEAR_ROLES_PATH", "roles/a"+string(os.PathListSeparator)+"roles/b")
		p := &Flags{}

		cfg := NewConfig(p)

		if cfg.SSHUser != "env-user" {
			t.Errorf("SSHUser = %q, want %q", cfg.SSHUser, "env-user")
		}
		if cfg.SSHPort != defaultSSHPort {
			t.Errorf("SSHPort = %q, want %q", cfg.SSHPort, defaultSSHPort)
		}
		if cfg.SSHKeyPath != "/tmp/id_rsa" {
			t.Errorf("SSHKeyPath = %q, want %q", cfg.SSHKeyPath, "/tmp/id_rsa")
		}
		if cfg.SSHAgentSocket != "/tmp/agent.sock" {
			t.Errorf("SSHAgentSocket = %q, want %q", cfg.SSHAgentSocket, "/tmp/agent.sock")
		}
		if want := []string{"roles/a", "roles/b"}; !slices.Equal(cfg.RolesPath, want) {
			t.Errorf("RolesPath = %v, want %v", cfg.RolesPath, want)
		}
	})

	t.Run("defaults", func(t *testing.T) {
		t.Setenv("GEAR_ROLES_PATH", "")
		p := &Flags{}

		cfg := NewConfig(p)

		if len(cfg.RolesPath) != 0 {
			t.Errorf("RolesPath = %v, want empty", cfg.RolesPath)
		}
	})
}
