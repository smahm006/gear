package connection

import (
	"fmt"
	"os/exec"
	"testing"
)

func TestWrapCommandComposesEnvThenSudo(t *testing.T) {
	env := map[string]string{"FOO": "bar"}
	tests := []struct {
		name       string
		env        map[string]string
		sudo, want string
	}{
		{name: "environment only", env: env, want: `env FOO='bar' /usr/bin/env sh -c 'true'`},
		{name: "environment inside sudo", env: env, sudo: "deploy", want: `sudo -u 'deploy' /usr/bin/env sh -c 'env FOO='\''bar'\'' /usr/bin/env sh -c '\''true'\'''`},
		{name: "quoted username", sudo: "deploy; rm -rf /", want: `sudo -u 'deploy; rm -rf /' /usr/bin/env sh -c '/usr/bin/env sh -c '\''true'\'''`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := wrapCommand("true", tc.env, tc.sudo)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("wrapCommand(true, %v, %q) = %q, want %q", tc.env, tc.sudo, got, tc.want)
			}
		})
	}
}

func TestWrappedExitCodes(t *testing.T) {
	conn := connectedSSH(t, startTestSSHServer(t, testSSHPassword))
	session, err := conn.Client.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	for name, exit := range map[string]error{
		"local": exec.CommandContext(t.Context(), "sh", "-c", "exit 42").Run(),
		"ssh":   session.Run("exit 42"),
	} {
		resp := commandResponse("exit 42", "", "stderr", fmt.Errorf("run: %w", exit))
		if got := resp.CommandResult; got.RC != 42 || got.Err != "stderr" {
			t.Errorf("%s response = %+v, want rc 42 and original stderr", name, got)
		}
	}
}
