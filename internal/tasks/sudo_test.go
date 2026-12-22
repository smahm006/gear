package tasks

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/smahm006/gear/internal/tasks/modules"
)

func TestResolveSudo(t *testing.T) {
	tests := []struct {
		name     string
		cliSudo  string
		playSudo string
		with     *modules.With
		want     string
	}{
		{name: "none set", cliSudo: "", playSudo: "", with: nil, want: ""},
		{name: "cli only", cliSudo: "alice", playSudo: "", with: nil, want: "alice"},
		{name: "play overrides cli", cliSudo: "alice", playSudo: "bob", with: nil, want: "bob"},
		{name: "task overrides play and cli", cliSudo: "alice", playSudo: "bob", with: &modules.With{Sudo: "carol"}, want: "carol"},
		{name: "task with empty sudo falls through to play", cliSudo: "alice", playSudo: "bob", with: &modules.With{}, want: "bob"},
		{name: "with present but no play falls through to cli", cliSudo: "alice", playSudo: "", with: &modules.With{}, want: "alice"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveSudo(tc.cliSudo, tc.playSudo, tc.with); got != tc.want {
				t.Errorf("resolveSudo(%q, %q, %+v) = %q, want %q", tc.cliSudo, tc.playSudo, tc.with, got, tc.want)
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
	rs := newTestRunState(t, &collectSink{}, "localhost")
	m, err := modules.NewShell("printf plain", "", "")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, cli, play, task, want string
	}{
		{name: "cli", cli: "alice", want: "-u\nalice\n/usr/bin/env\nsh\n-c\n/usr/bin/env sh -c 'printf plain'\n"},
		{name: "play", cli: "alice", play: "bob", want: "-u\nbob\n/usr/bin/env\nsh\n-c\n/usr/bin/env sh -c 'printf plain'\n"},
		{name: "task", cli: "alice", play: "bob", task: "carol", want: "-u\ncarol\n/usr/bin/env\nsh\n-c\n/usr/bin/env sh -c 'printf plain'\n"},
		{name: "back to unprivileged", want: "plain"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rs.ParsedFlags.Sudo, rs.Status.PlaySudo = tc.cli, tc.play
			task := &Task{Name: tc.name, Module: m, With: &modules.With{Sudo: tc.task}, Save: "result"}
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
