// Package cmd is the one place in gear that assembles a shell string sent
// to a host. Every builder below quotes its interpolated values through
// quote, so a bad template parameter cannot reshape the command it lands
// in.
package cmd

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// envKeyPattern is a POSIX environment variable name: a leading letter or
// underscore, then letters, digits or underscores. Anything else cannot be
// written as a bare K=V assignment word without quoting the key itself,
// which env does not support.
var envKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Uname builds a command that prints the kernel name, kernel release and
// machine architecture as one space-separated line, in that order - a
// single read covers all three fields facts groups under one source (D21).
func Uname() (string, error) {
	return build("uname -srm")
}

// Hostname builds a command that prints the host's short hostname.
func Hostname() (string, error) {
	return build("hostname")
}

// FQDN builds a command that prints the host's fully qualified domain name.
func FQDN() (string, error) {
	return build("hostname -f")
}

// OSRelease builds a command that prints /etc/os-release, the standard
// machine-readable description of a Linux distribution - a single read
// that facts parses as data for every os_* field (D21).
func OSRelease() (string, error) {
	return build("cat /etc/os-release")
}

// WithEnv prepends an "env K=V ..." prefix to command, setting the given
// environment variables for its execution. Keys are sorted for a
// deterministic, golden-testable result.
func WithEnv(command string, env map[string]string) (string, error) {
	if len(env) == 0 {
		return build(command)
	}
	var b strings.Builder
	b.WriteString("env")
	for _, k := range slices.Sorted(maps.Keys(env)) {
		if !envKeyPattern.MatchString(k) {
			return "", &InvalidEnvKeyError{Key: k}
		}
		fmt.Fprintf(&b, " %s=%s", k, quote(env[k]))
	}
	fmt.Fprintf(&b, " %s", command)
	return build(b.String())
}

// WithShellEnv quotes the entire script so the environment applies to
// every command in a pipeline.
func WithShellEnv(command string, env map[string]string) (string, error) {
	return WithEnv("/usr/bin/env sh -c "+quote(command), env)
}

// WithSudo wraps command to run as user: sudo -u <user> /usr/bin/env sh -c
// '<command>'. The inner command runs through an explicit shell because it
// reaches sudo as a single already-quoted argument, not as argv.
func WithSudo(command, user string) (string, error) {
	return build(fmt.Sprintf("sudo -u %s /usr/bin/env sh -c %s", quote(user), quote(command)))
}

// build runs the defense-in-depth metacharacter check shared by every
// builder in this package before handing the command back to its caller.
func build(command string) (string, error) {
	if err := assertQuoted(command); err != nil {
		return "", err
	}
	return command, nil
}
