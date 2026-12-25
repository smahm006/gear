package cli

import (
	"os"
	"reflect"
	"slices"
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
			args: []string{"-i", "inv.yml", "-p", "play.yml", "-l", "web", "-t", "deploy", "-u", "alice", "-h", "--version"},
			want: &Flags{
				InventoryPath: "inv.yml",
				PlaybookPath:  "play.yml",
				Limit:         "web",
				Tags:          "deploy",
				SSHUser:       "alice",
				Help:          true,
				Version:       true,
				Forks:         defaultForks,
			},
		},
		{
			name: "long forms",
			args: []string{
				"--inventory", "inv.yml", "--playbook", "play.yml", "--limit", "web", "--tags", "deploy", "--user", "alice",
				"--check", "--forks", "5", "--execution-order", "host", "--log", "run.jsonl",
				"--roles", "roles/a", "--roles", "roles/b", "--extra-vars", "k1=v1", "--extra-vars", "k2=v2",
			},
			want: &Flags{
				InventoryPath:  "inv.yml",
				PlaybookPath:   "play.yml",
				Limit:          "web",
				Tags:           "deploy",
				SSHUser:        "alice",
				CheckMode:      true,
				Forks:          5,
				ExecutionOrder: ExecutionOrderHost,
				LogPath:        "run.jsonl",
				RolePaths:      []string{"roles/a", "roles/b"},
				ExtraVars:      []string{"k1=v1", "k2=v2"},
			},
		},
		{
			name: "explicit task order still records explicitness",
			args: []string{"--execution-order", "task", "--sudo", "deploy", "--insecure-host-keys"},
			want: &Flags{
				ExecutionOrder:   ExecutionOrderTask,
				Sudo:             "deploy",
				InsecureHostKeys: true,
				Forks:            defaultForks,
			},
		},
		{
			name: "alone",
			args: []string{"--syntax-check"},
			want: &Flags{
				SyntaxCheck: true,
				Forks:       defaultForks,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.args)

			if err != nil {
				t.Fatalf("Parse(%v) returned error: %v", tt.args, err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Parse(%v) = %+v, want %+v", tt.args, got, tt.want)
			}
		})
	}
}

func TestParseVerbosity(t *testing.T) {
	tests := []struct {
		name          string
		args          []string
		wantVerbosity int
		wantErr       bool
	}{
		{name: "single v", args: []string{"-v"}, wantVerbosity: 1},
		{name: "triple v", args: []string{"-vvv"}, wantVerbosity: 3},
		// Not a defined flag, so it must be rejected rather than counted.
		{name: "verbose long flag is not verbosity", args: []string{"-verbose"}, wantErr: true},
		{name: "combined with other flags", args: []string{"-vv", "-i", "inv.yml"}, wantVerbosity: 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			before := slices.Clone(os.Args)

			got, err := Parse(tt.args)

			if !slices.Equal(before, os.Args) {
				t.Errorf("os.Args changed: before %v, after %v", before, os.Args)
			}
			if tt.wantErr {
				if err == nil {
					t.Fatalf("Parse(%v) = %+v, want an error", tt.args, got)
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

func TestParseRejectsInvalidInput(t *testing.T) {
	orders := []string{ExecutionOrderTask, ExecutionOrderHost}
	tests := []struct {
		name string
		args []string
		// want lists the substrings the error must contain.
		want []string
	}{
		{name: "empty execution order", args: []string{"--execution-order", ""}, want: orders},
		{name: "lockstep", args: []string{"--execution-order", "lockstep"}, want: orders},
		{name: "independent", args: []string{"--execution-order", "independent"}, want: orders},
		{name: "retired strategy flag", args: []string{"--strategy", "lockstep"}},
		{name: "with check", args: []string{"--syntax-check", "--check"}, want: []string{"cannot be combined"}},
		{name: "after stray argument", args: []string{"-i", "inv.yml", "stray", "--syntax-check"}, want: []string{`unexpected argument "stray"`}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.args)

			if err == nil || got != nil {
				t.Fatalf("Parse(%q) = %+v, %v, want only an error", tt.args, got, err)
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("Parse(%q) error = %q, want %q", tt.args, err, want)
				}
			}
		})
	}
}
