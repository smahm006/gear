// Package cli parses Gear's command line and resolves configuration defaults.
// Parse reads only its arguments. NewConfig fills in missing settings from
// the environment and the current user's account.
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
)

const (
	ExecutionOrderTask = "task"
	ExecutionOrderHost = "host"

	defaultForks = 20
)

// Flags holds the parsed command-line options.
type Flags struct {
	Help          bool
	Version       bool
	PlaybookPath  string
	InventoryPath string
	RolePaths     []string
	Verbosity     int
	ExtraVars     []string
	Tags          string
	Limit         string

	SSHUser        string
	SSHKeyPath     string
	SSHAgentSocket string
	KnownHostsPath string
	SSHPort        string
	CheckMode      bool
	SyntaxCheck    bool
	Forks          int
	// ExecutionOrder is empty unless the operator supplied an override.
	ExecutionOrder   string
	Sudo             string
	InsecureHostKeys bool
	LogPath          string
}

func ShowUsage() error {
	const usage = `Usage:
    gear [options] --inventory PATH --playbook PATH
Options:
    -i, --inventory PATH        Path to the inventory file.
    -p, --playbook PATH         Path to the playbook file.
    -l, --limit EXPR            Limit the run to a subset of hosts.
    -t, --tags EXPR             Limit the run to tasks matching tags.
    -u, --user USER             Username used for ssh connections.
        --ssh-key PATH          Path to an ssh private key.
        --ssh-agent-socket PATH Path to the ssh-agent socket.
        --known-hosts PATH      Path to the known_hosts file.
        --ssh-port PORT         Default ssh port for hosts that don't set one.
        --sudo USER             Run tasks as USER via sudo.
        --check                 Report what would change, without changing it.
        --syntax-check          Validate inventory and playbook offline, then exit.
        --forks N               Maximum number of hosts to act on concurrently (default 20).
        --execution-order NAME  Host advancement: task or host (default task).
        --insecure-host-keys    Skip known_hosts verification.
        --log PATH              Write JSON-lines events to PATH.
        --roles PATH            Role search path. Repeatable.
        --extra-vars KEY=VALUE  Extra variable. Repeatable.
    -v, -vv, -vvv               Increase output verbosity.
    -h, --help                  Show this help.
        --version               Show version.
`
	_, err := fmt.Print(usage)
	return err
}

// ShowVersion prints the build metadata supplied by the linker.
func ShowVersion(version, build, date string) error {
	_, err := fmt.Printf("Gear version %s, build %s, date %s\n", version, build, date)
	return err
}

// isVerbosityFlag reports whether arg is a short verbosity flag such as -v,
// -vv or -vvv, and how many levels it represents. It rejects long flags like
// -verbose, which must not be mistaken for six levels of -v.
func isVerbosityFlag(arg string) (int, bool) {
	if len(arg) < 2 || arg[0] != '-' || arg[1] == '-' {
		return 0, false
	}
	for _, c := range arg[1:] {
		if c != 'v' {
			return 0, false
		}
	}
	return len(arg) - 1, true
}

func parseVerbosity(args []string) (int, []string) {
	verbosity_count := 0
	remaining_args := make([]string, 0, len(args))
	for _, arg := range args {
		if levels, ok := isVerbosityFlag(arg); ok {
			verbosity_count += levels
		} else {
			remaining_args = append(remaining_args, arg)
		}
	}
	return verbosity_count, remaining_args
}

func appendFlag(values *[]string) func(string) error {
	return func(value string) error {
		*values = append(*values, value)
		return nil
	}
}

// Parse parses args (typically os.Args[1:]) into a new Flags. It never
// reads or mutates os.Args, so it is deterministic and testable.
func Parse(args []string) (*Flags, error) {
	p := &Flags{}

	verbosity, remaining_args := parseVerbosity(args)
	p.Verbosity = verbosity

	fs := flag.NewFlagSet("gear", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}

	fs.BoolVar(&p.Help, "h", false, "show help")
	fs.BoolVar(&p.Help, "help", false, "show help")
	fs.BoolVar(&p.Version, "version", false, "show version")
	fs.StringVar(&p.InventoryPath, "i", "", "path to inventory")
	fs.StringVar(&p.InventoryPath, "inventory", "", "path to inventory")
	fs.StringVar(&p.PlaybookPath, "p", "", "path to playbook")
	fs.StringVar(&p.PlaybookPath, "playbook", "", "path to playbook")
	fs.StringVar(&p.Limit, "l", "", "group/host limit")
	fs.StringVar(&p.Limit, "limit", "", "group/host limit")
	fs.StringVar(&p.Tags, "t", "", "task tag filter")
	fs.StringVar(&p.Tags, "tags", "", "task tag filter")
	fs.StringVar(&p.SSHUser, "u", "", "username for ssh connections")
	fs.StringVar(&p.SSHUser, "user", "", "username for ssh connections")
	fs.StringVar(&p.SSHKeyPath, "ssh-key", "", "path to ssh private key")
	fs.StringVar(&p.SSHAgentSocket, "ssh-agent-socket", "", "ssh-agent socket path")
	fs.StringVar(&p.KnownHostsPath, "known-hosts", "", "path to known_hosts file")
	fs.StringVar(&p.SSHPort, "ssh-port", "", "default ssh port")
	fs.BoolVar(&p.CheckMode, "check", false, "report what would change, without changing it")
	fs.BoolVar(&p.SyntaxCheck, "syntax-check", false, "validate inventory and playbook offline")
	fs.IntVar(&p.Forks, "forks", defaultForks, "maximum number of hosts to act on concurrently")
	fs.Func("execution-order", "host advancement: task or host (default task)", func(value string) error {
		if value != ExecutionOrderTask && value != ExecutionOrderHost {
			return fmt.Errorf("invalid --execution-order %q: must be one of %q, %q", value, ExecutionOrderTask, ExecutionOrderHost)
		}
		p.ExecutionOrder = value
		return nil
	})
	fs.StringVar(&p.Sudo, "sudo", "", "run tasks as this user via sudo")
	fs.BoolVar(&p.InsecureHostKeys, "insecure-host-keys", false, "skip known_hosts verification")
	fs.StringVar(&p.LogPath, "log", "", "write JSON-lines events to this path")
	fs.Func("roles", "role search path (repeatable)", appendFlag(&p.RolePaths))
	fs.Func("extra-vars", "key=value extra variable (repeatable)", appendFlag(&p.ExtraVars))

	if err := fs.Parse(remaining_args); err != nil {
		return nil, err
	}
	// Parsing stops at the first positional argument. Ignoring the rest would
	// drop flags such as --check and run the playbook for real.
	if rest := fs.Args(); len(rest) > 0 && args[0] != "help" && args[0] != "version" {
		return nil, fmt.Errorf("unexpected argument %q", rest[0])
	}
	if p.SyntaxCheck && p.CheckMode {
		return nil, errors.New("--syntax-check cannot be combined with --check")
	}

	return p, nil
}
