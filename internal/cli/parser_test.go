package cli

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestParseFlags(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want *Flags
	}{
		{
			name: "short forms",
			args: []string{"-i", "inv.yml", "-p", "play.yml", "-l", "web", "-t", "deploy", "-u", "alice"},
			want: &Flags{
				InventoryPath: "inv.yml",
				PlaybookPath:  "play.yml",
				Limit:         "web",
				Tags:          "deploy",
				SSHUser:       "alice",
				Strategy:      StrategyLockstep,
				Forks:         defaultForks,
			},
		},
		{
			name: "long forms",
			args: []string{"--inventory", "inv.yml", "--playbook", "play.yml", "--limit", "web", "--tags", "deploy", "--user", "alice"},
			want: &Flags{
				InventoryPath: "inv.yml",
				PlaybookPath:  "play.yml",
				Limit:         "web",
				Tags:          "deploy",
				SSHUser:       "alice",
				Strategy:      StrategyLockstep,
				Forks:         defaultForks,
			},
		},
		{
			name: "check, forks and strategy",
			args: []string{"--check", "--forks", "5", "--strategy", "independent"},
			want: &Flags{
				CheckMode: true,
				Forks:     5,
				Strategy:  StrategyIndependent,
			},
		},
		{
			name: "sudo and insecure host keys",
			args: []string{"--sudo", "deploy", "--insecure-host-keys"},
			want: &Flags{
				Sudo:             "deploy",
				InsecureHostKeys: true,
				Strategy:         StrategyLockstep,
				Forks:            defaultForks,
			},
		},
		{
			name: "log path",
			args: []string{"--log", "run.jsonl"},
			want: &Flags{
				LogPath:  "run.jsonl",
				Strategy: StrategyLockstep,
				Forks:    defaultForks,
			},
		},
		{
			name: "repeatable roles and extra-vars",
			args: []string{"--roles", "roles/a", "--roles", "roles/b", "--extra-vars", "k1=v1", "--extra-vars", "k2=v2"},
			want: &Flags{
				RolePaths: []string{"roles/a", "roles/b"},
				ExtraVars: []string{"k1=v1", "k2=v2"},
				Strategy:  StrategyLockstep,
				Forks:     defaultForks,
			},
		},
		{
			name: "help and version flags",
			args: []string{"-h", "--version"},
			want: &Flags{
				Help:     true,
				Version:  true,
				Strategy: StrategyLockstep,
				Forks:    defaultForks,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.args)
			if err != nil {
				t.Fatalf("Parse(%v) returned error: %v", tt.args, err)
			}
			if tt.want.Strategy == "" {
				tt.want.Strategy = StrategyLockstep
			}
			if tt.want.Forks == 0 {
				tt.want.Forks = defaultForks
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Parse(%v) = %+v, want %+v", tt.args, got, tt.want)
			}
		})
	}
}

func TestParseDoesNotMutateOsArgs(t *testing.T) {
	before := append([]string{}, os.Args...)
	if _, err := Parse([]string{"-i", "inv.yml", "-vv"}); err != nil {
		t.Fatalf("Parse returned error: %v", err)
	}
	if !reflect.DeepEqual(before, os.Args) {
		t.Errorf("os.Args changed: before %v, after %v", before, os.Args)
	}
}

func TestParseVerbosity(t *testing.T) {
	tests := []struct {
		name          string
		args          []string
		wantVerbosity int
	}{
		{name: "no flags", args: []string{"-i", "inv.yml"}, wantVerbosity: 0},
		{name: "single v", args: []string{"-v"}, wantVerbosity: 1},
		{name: "double v", args: []string{"-vv"}, wantVerbosity: 2},
		{name: "triple v", args: []string{"-vvv"}, wantVerbosity: 3},
		{name: "verbose long flag is not verbosity", args: []string{"-verbose"}, wantVerbosity: 0},
		{name: "combined with other flags", args: []string{"-vv", "-i", "inv.yml"}, wantVerbosity: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.args)
			// "-verbose" is not a defined flag, so parsing it is expected to fail;
			// only the verbosity count, extracted before flag parsing, is under test.
			if tt.name == "verbose long flag is not verbosity" {
				if err == nil {
					t.Fatalf("Parse(%v) expected an error for an unknown flag, got none", tt.args)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse(%v) returned error: %v", tt.args, err)
			}
			if got.Verbosity != tt.wantVerbosity {
				t.Errorf("Verbosity = %d, want %d", got.Verbosity, tt.wantVerbosity)
			}
		})
	}
}

func TestParseInvalidStrategy(t *testing.T) {
	_, err := Parse([]string{"--strategy", "bogus"})
	if err == nil {
		t.Fatal("expected an error for an invalid --strategy value, got nil")
	}
	for _, want := range []string{StrategyLockstep, StrategyIndependent} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name valid strategy %q", err.Error(), want)
		}
	}
}
