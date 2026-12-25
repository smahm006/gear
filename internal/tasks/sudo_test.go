package tasks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/yamlx"
)

func hostWithGearSudo(name string, value any) *inventory.Host {
	h := inventory.NewHost(name)
	if value != nil {
		h.Variables["gear_sudo"] = value
	}
	return h
}

func TestResolveSudo(t *testing.T) {
	tests := []struct {
		name     string
		cliSudo  string
		playSudo modules.SudoSetting
		with     *modules.With
		host     *inventory.Host
		want     string
	}{
		{name: "none set", host: hostWithGearSudo("h", nil), want: ""},
		{name: "cli only", cliSudo: "alice", host: hostWithGearSudo("h", nil), want: "alice"},
		{
			name: "inventory overrides cli", cliSudo: "alice",
			host: hostWithGearSudo("h", "dana"), want: "dana",
		},
		{
			name: "play overrides inventory and cli", cliSudo: "alice",
			playSudo: modules.SudoUser("bob"), host: hostWithGearSudo("h", "dana"), want: "bob",
		},
		{
			name: "task overrides play, inventory and cli", cliSudo: "alice",
			playSudo: modules.SudoUser("bob"), host: hostWithGearSudo("h", "dana"),
			with: &modules.With{Sudo: modules.SudoUser("carol")}, want: "carol",
		},
		{
			name: "task with omitted sudo falls through to play", cliSudo: "alice",
			playSudo: modules.SudoUser("bob"), with: &modules.With{}, host: hostWithGearSudo("h", nil), want: "bob",
		},
		{
			name: "with present but no play falls through to inventory", cliSudo: "alice",
			with: &modules.With{}, host: hostWithGearSudo("h", "dana"), want: "dana",
		},
		{
			name: "task disables inherited escalation", cliSudo: "alice",
			playSudo: modules.SudoUser("bob"), host: hostWithGearSudo("h", "dana"),
			with: &modules.With{Sudo: modules.SudoDisabled()}, want: "",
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

func TestSudoSettingRejectsTrueAndMalformedValues(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		want string
	}{
		{name: "boolean true", yaml: "sudo: true\n", want: (&modules.InvalidSudoValueError{Value: "true"}).Error()},
		{name: "number", yaml: "sudo: 5\n", want: (&modules.InvalidSudoValueError{Value: "5"}).Error()},
		{name: "list", yaml: "sudo: [a, b]\n", want: (&modules.InvalidSudoValueError{Value: ""}).Error()},
		{name: "mapping", yaml: "sudo: {a: b}\n", want: (&modules.InvalidSudoValueError{Value: ""}).Error()},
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

// The stand-in prints sudo's arguments without executing the requested script.
func TestShellSudoOnCachedTransport(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sudo"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	rs := newTestRunState(t, &eventSinkSpy{}, "localhost")
	m, err := modules.NewShell("printf plain")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		cli  string
		inv  string // "" leaves gear_sudo unset on the host
		play modules.SudoSetting
		task modules.SudoSetting
		want string
	}{
		{name: "cli", cli: "alice", want: "-u\nalice\n/usr/bin/env\nsh\n-c\n/usr/bin/env sh -c 'printf plain'\n"},
		{
			name: "inventory overrides cli", cli: "alice", inv: "dana",
			want: "-u\ndana\n/usr/bin/env\nsh\n-c\n/usr/bin/env sh -c 'printf plain'\n",
		},
		{
			name: "play overrides inventory and cli", cli: "alice", inv: "dana", play: modules.SudoUser("bob"),
			want: "-u\nbob\n/usr/bin/env\nsh\n-c\n/usr/bin/env sh -c 'printf plain'\n",
		},
		{
			name: "task overrides play, inventory and cli", cli: "alice", inv: "dana", play: modules.SudoUser("bob"),
			task: modules.SudoUser("carol"), want: "-u\ncarol\n/usr/bin/env\nsh\n-c\n/usr/bin/env sh -c 'printf plain'\n",
		},
		{
			name: "task disables inherited escalation", cli: "alice", inv: "dana", play: modules.SudoUser("bob"),
			task: modules.SudoDisabled(), want: "plain",
		},
		{name: "restoration after override", cli: "alice", want: "-u\nalice\n/usr/bin/env\nsh\n-c\n/usr/bin/env sh -c 'printf plain'\n"},
	}
	for _, tc := range tests {
		// Each row's task carries only its own with.sudo (or none at all)
		// so this proves a later task does not inherit a prior one's
		// override - restoration, not just precedence.
		t.Run(tc.name, func(t *testing.T) {
			rs.ParsedFlags.Sudo, rs.Status.PlaySudo = tc.cli, tc.play
			if tc.inv == "" {
				delete(rs.Status.Hosts["localhost"].Variables, "gear_sudo")
			} else {
				rs.Status.Hosts["localhost"].Variables["gear_sudo"] = tc.inv
			}
			var with *modules.With
			if tc.task != (modules.SudoSetting{}) {
				with = &modules.With{Sudo: tc.task}
			}
			task := &Task{Name: tc.name, Module: m, With: with, Save: "result"}
			if err := task.Run(t.Context(), rs); err != nil {
				t.Fatal(err)
			}
			result, _ := rs.Status.HostVariables["localhost"]["result"].(map[string]any)
			if got := result["out"]; got != tc.want {
				t.Errorf("shell output = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDelegatedSudoUsesTargetInventoryFallback(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sudo"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	rs := newTestRunState(t, &eventSinkSpy{}, "origin")
	rs.Status.Hosts["origin"].Variables["gear_sudo"] = "origin-user"
	addDelegateHost(rs, "worker")
	rs.Inventory.Hosts["worker"].Variables["gear_sudo"] = "worker-user"

	m, err := modules.NewShell("printf plain")
	if err != nil {
		t.Fatal(err)
	}
	task := &Task{Name: "deploy", Module: m, With: &modules.With{DelegateTo: "worker"}, Save: "result"}
	if err := task.Run(t.Context(), rs); err != nil {
		t.Fatal(err)
	}
	result, _ := rs.Status.HostVariables["origin"]["result"].(map[string]any)
	want := "-u\nworker-user\n/usr/bin/env\nsh\n-c\n/usr/bin/env sh -c 'printf plain'\n"
	if got := result["out"]; got != want {
		t.Errorf("shell output = %q, want %q - delegated sudo must fall back to the delegate's own inventory setting", got, want)
	}
}
