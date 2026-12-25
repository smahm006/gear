package tasks

import (
	"fmt"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook/state"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/yamlx"
)

func TestResolveSudo(t *testing.T) {
	tests := []struct {
		name     string
		cliSudo  string
		playSudo modules.SudoSetting
		with     *modules.With
		host     *inventory.Host
		want     string
	}{
		{
			name: "inventory overrides cli", cliSudo: "alice",
			host: hostWithGearSudo("h", "dana"), want: "dana",
		},
		{
			name: "play overrides inventory and cli", cliSudo: "alice",
			playSudo: modules.SudoUser("bob"), host: hostWithGearSudo("h", "dana"), want: "bob",
		},
		{
			name: "task with omitted sudo falls through to play", cliSudo: "alice",
			playSudo: modules.SudoUser("bob"), with: &modules.With{}, host: hostWithGearSudo("h", nil), want: "bob",
		},
		{
			name: "play disables inherited escalation", cliSudo: "alice",
			playSudo: modules.SudoDisabled(), host: hostWithGearSudo("h", "dana"), want: "",
		},
		{
			name: "inventory disables cli", cliSudo: "alice",
			host: hostWithGearSudo("h", false), want: "",
		},
		{name: "nil host falls through to cli", cliSudo: "alice", host: nil, want: "alice"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveSudo(tc.cliSudo, tc.playSudo, tc.with, nil, tc.host); got != tc.want {
				t.Errorf("resolveSudo(%q, %+v, %+v, %+v) = %q, want %q", tc.cliSudo, tc.playSudo, tc.with, tc.host, got, tc.want)
			}
		})
	}
}

func TestSudoSettingRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		want string
	}{
		{name: "boolean true", yaml: "sudo: true\n", want: (&modules.InvalidSudoValueError{Value: "true"}).Error()},
		{name: "number", yaml: "sudo: 5\n", want: (&modules.InvalidSudoValueError{Value: "5"}).Error()},
		{name: "list", yaml: "sudo: [a, b]\n", want: (&modules.InvalidSudoValueError{Value: ""}).Error()},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var wrapper struct {
				Sudo modules.SudoSetting `yaml:"sudo"`
			}
			err := yamlx.Unmarshal("", []byte(tc.yaml), &wrapper)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("decode %q err = %v, want it to contain %q", tc.yaml, err, tc.want)
			}
		})
	}
}

func TestShellSudo(t *testing.T) {
	const escalated = "-u\n%s\n/usr/bin/env\nsh\n-c\n/usr/bin/env sh -c 'printf plain'\n"
	run := func(t *testing.T, rs *state.RunState, host string, with *modules.With) any {
		t.Helper()
		task := &Task{Name: "deploy", Module: shellModule(t, "printf plain"), With: with, Save: "result"}
		if err := task.Run(t.Context(), rs); err != nil {
			t.Fatal(err)
		}
		result, _ := rs.Status.HostVariables[host]["result"].(map[string]any)
		return result["out"]
	}
	layered := func(t *testing.T) *state.RunState {
		t.Helper()
		installSudoSpy(t)
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		rs.ParsedFlags.Sudo, rs.Status.PlaySudo = "alice", modules.SudoUser("bob")
		rs.Status.Hosts["localhost"].Variables["gear_sudo"] = "dana"
		return rs
	}

	t.Run("task overrides", func(t *testing.T) {
		rs := layered(t)

		got := run(t, rs, "localhost", &modules.With{Sudo: modules.SudoUser("carol")})

		if want := fmt.Sprintf(escalated, "carol"); got != want {
			t.Errorf("shell output = %q, want %q", got, want)
		}
	})

	t.Run("task disables", func(t *testing.T) {
		rs := layered(t)

		got := run(t, rs, "localhost", &modules.With{Sudo: modules.SudoDisabled()})

		if got != "plain" {
			t.Errorf("shell output = %q, want %q", got, "plain")
		}
	})

	t.Run("restored afterwards", func(t *testing.T) {
		installSudoSpy(t)
		rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
		rs.ParsedFlags.Sudo = "alice"
		run(t, rs, "localhost", &modules.With{Sudo: modules.SudoUser("carol")})

		got := run(t, rs, "localhost", nil)

		if want := fmt.Sprintf(escalated, "alice"); got != want {
			t.Errorf("shell output = %q, want %q", got, want)
		}
	})

	t.Run("delegated target", func(t *testing.T) {
		installSudoSpy(t)
		rs := newTestRunState(t, &eventSinkSpy{}, "origin")
		rs.Status.Hosts["origin"].Variables["gear_sudo"] = "origin-user"
		addDelegateHost(rs, "worker")
		rs.Inventory.Hosts["worker"].Variables["gear_sudo"] = "worker-user"

		got := run(t, rs, "origin", &modules.With{DelegateTo: "worker"})

		if want := fmt.Sprintf(escalated, "worker-user"); got != want {
			t.Errorf("shell output = %q, want %q - delegated sudo must fall back to the delegate's own inventory setting", got, want)
		}
	})
}
