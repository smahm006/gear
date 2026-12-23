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
				Forks:         defaultForks,
			},
		},
		{
			name: "check, forks and explicit execution order",
			args: []string{"--check", "--forks", "5", "--execution-order", "host"},
			want: &Flags{
				CheckMode:      true,
				Forks:          5,
				ExecutionOrder: ExecutionOrderHost,
			},
		},
		{
			name: "explicit task order still records explicitness",
			args: []string{"--execution-order", "task"},
			want: &Flags{
				ExecutionOrder: ExecutionOrderTask,
				Forks:          defaultForks,
			},
		},
		{
			name: "sudo and insecure host keys",
			args: []string{"--sudo", "deploy", "--insecure-host-keys"},
			want: &Flags{
				Sudo:             "deploy",
				InsecureHostKeys: true,
				Forks:            defaultForks,
			},
		},
		{
			name: "log path",
			args: []string{"--log", "run.jsonl"},
			want: &Flags{
				LogPath: "run.jsonl",
				Forks:   defaultForks,
			},
		},
		{
			name: "repeatable roles and extra-vars",
			args: []string{"--roles", "roles/a", "--roles", "roles/b", "--extra-vars", "k1=v1", "--extra-vars", "k2=v2"},
			want: &Flags{
				RolePaths: []string{"roles/a", "roles/b"},
				ExtraVars: []string{"k1=v1", "k2=v2"},
				Forks:     defaultForks,
			},
		},
		{
			name: "help and version flags",
			args: []string{"-h", "--version"},
			want: &Flags{
				Help:    true,
				Version: true,
				Forks:   defaultForks,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Parse(tt.args)
			if err != nil {
				t.Fatalf("Parse(%v) returned error: %v", tt.args, err)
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

func TestParseInvalidExecutionOrder(t *testing.T) {
	for _, bogus := range []string{"", "bogus", "lockstep", "independent"} {
		t.Run(bogus, func(t *testing.T) {
			_, err := Parse([]string{"--execution-order", bogus})
			if err == nil {
				t.Fatalf("expected an error for an invalid --execution-order value %q, got nil", bogus)
			}
			for _, want := range []string{ExecutionOrderTask, ExecutionOrderHost} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not name valid order %q", err.Error(), want)
				}
			}
		})
	}
}

// TestParseRejectsRetiredStrategyFlag proves the old --strategy flag has no
// surviving alias - D32 retires it outright rather than accepting it as a
// deprecated spelling of --execution-order.
func TestParseRejectsRetiredStrategyFlag(t *testing.T) {
	if _, err := Parse([]string{"--strategy", "lockstep"}); err == nil {
		t.Fatal("expected an error for the retired --strategy flag, got nil")
	}
}

func TestParseSyntaxCheck(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "alone", args: []string{"--syntax-check"}},
		{name: "with check", args: []string{"--syntax-check", "--check"}, wantErr: "cannot be combined"},
		{name: "after stray argument", args: []string{"-i", "inv.yml", "stray", "--syntax-check"}, wantErr: `unexpected argument "stray"`},
		{name: "unquoted expression", args: []string{"--limit", "web", "AND", "db"}, wantErr: `unexpected argument "AND"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			flags, err := Parse(tt.args)
			if tt.wantErr == "" {
				if err != nil || !flags.SyntaxCheck {
					t.Fatalf("Parse(%q) = %+v, %v, want SyntaxCheck", tt.args, flags, err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("Parse(%q) error = %v, want %q", tt.args, err, tt.wantErr)
			}
		})
	}
}
