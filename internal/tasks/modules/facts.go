package modules

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/smahm006/gear/internal/commands"
	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/secrets"
	"github.com/smahm006/gear/internal/templatex"
	"github.com/smahm006/gear/internal/variables"
	"github.com/smahm006/gear/internal/yamlx"
)

// factsGroup groups fields by command so each source is read once.
type factsGroup struct {
	fields []string
	read   func(ctx context.Context, conn connection.Connection) (map[string]interface{}, error)
}

var factsGroups = []factsGroup{
	{fields: []string{"os_type", "kernel", "arch"}, read: readUname},
	{fields: []string{"os_flavor", "os_family", "os_release", "os_release_major", "os_release_minor"}, read: readOSRelease},
	{fields: []string{"hostname"}, read: readHostname},
	{fields: []string{"fqdn"}, read: readFQDN},
}

// Facts refreshes the requested fields of gear_facts. Omitting Gather selects all
// fields.
type Facts struct {
	Gather []string
}

// UnknownFactError reports an unsupported field in gather.
type UnknownFactError struct {
	Name string
}

func (e *UnknownFactError) Error() string {
	return fmt.Sprintf("facts: unknown field %q", e.Name)
}

// InvalidGatherError reports gather given as something other than a bare
// name or a list of names.
type InvalidGatherError struct{}

func (e *InvalidGatherError) Error() string {
	return "facts: gather must be a single name or a list of names"
}

func (f *Facts) UnmarshalYAML(value *yamlx.Node) error {
	var fields struct {
		Gather yamlx.Node `yaml:"gather"`
	}
	if err := yamlx.Decode(value, &fields); err != nil {
		return err
	}

	var supported, names []string
	for _, group := range factsGroups {
		supported = append(supported, group.fields...)
	}
	switch fields.Gather.Kind {
	case 0:
	case yamlx.ScalarNode:
		if fields.Gather.Tag != "!!str" || fields.Gather.Value == "" {
			return &InvalidGatherError{}
		}
		names = []string{fields.Gather.Value}
	case yamlx.SequenceNode:
		if len(fields.Gather.Content) == 0 {
			return &InvalidGatherError{}
		}
		for _, item := range fields.Gather.Content {
			if item.Tag != "!!str" {
				return &InvalidGatherError{}
			}
			names = append(names, item.Value)
		}
	default:
		return &InvalidGatherError{}
	}

	for _, name := range names {
		if !slices.Contains(supported, name) {
			return &UnknownFactError{Name: name}
		}
	}
	if len(names) == 0 {
		names = supported
	}
	f.Gather = names
	return nil
}

// FactsReadError reports a nonzero discovery command exit.
type FactsReadError struct {
	Command string
	Output  string
}

func (e *FactsReadError) Error() string {
	return fmt.Sprintf("facts: %s failed: %s", e.Command, strings.TrimSpace(e.Output))
}

// FactsParseError reports discovery output from the target that did not parse
// as expected.
type FactsParseError struct {
	Command string
	Output  string
}

func (e *FactsParseError) Error() string {
	return fmt.Sprintf("facts: unparsable %s output %q", e.Command, e.Output)
}

// NeedsConnection reports that facts are read from the target.
func (f *Facts) NeedsConnection() bool { return true }

// Evaluate takes a private copy of the facts the host already has.
func (f *Facts) Evaluate(r *templatex.Resolver, _ *secrets.Registry) (engine.Action, error) {
	// "{{.}}" reads the whole scope, where a missing gear_facts is not an error.
	vars, _ := r.Value("gather", "{{.}}").(map[string]any)
	if err := r.Err(); err != nil {
		return nil, err
	}
	existing, _ := variables.Copy(vars["gear_facts"]).(map[string]any)
	return &factsAction{gather: f.Gather, existing: existing}, nil
}

type factsAction struct {
	engine.BaseAction
	gather   []string
	existing map[string]any
}

func (a *factsAction) Query(context.Context, connection.Connection) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsPassive}), nil
}

// Passive reads only the required sources. A source that cannot be read fails
// the task and publishes nothing, so earlier facts stay complete.
func (a *factsAction) Passive(ctx context.Context, conn connection.Connection) (*exchange.TaskResponse, error) {
	requested := make(map[string]bool, len(a.gather))
	for _, name := range a.gather {
		requested[name] = true
	}

	merged := make(map[string]any, len(a.existing)+len(a.gather))
	maps.Copy(merged, a.existing)
	for _, group := range factsGroups {
		if !anyRequested(group.fields, requested) {
			continue
		}
		values, err := group.read(ctx, conn)
		var unread *FactsReadError
		var unparsed *FactsParseError
		if errors.As(err, &unread) || errors.As(err, &unparsed) {
			return &exchange.TaskResponse{Type: exchange.Failed, Message: err.Error()}, nil
		}
		if err != nil {
			return nil, err
		}
		for name, value := range values {
			if requested[name] {
				merged[name] = value
			}
		}
	}

	return &exchange.TaskResponse{Type: exchange.Validated, Fields: merged}, nil
}

func anyRequested(fields []string, requested map[string]bool) bool {
	for _, name := range fields {
		if requested[name] {
			return true
		}
	}
	return false
}

// readUname runs the command library's uname and reports os_type (the
// kernel name, lowercased to match the table's "linux"), kernel (the
// kernel release) and arch (the machine architecture) from one read.
func readUname(ctx context.Context, conn connection.Connection) (map[string]interface{}, error) {
	command, err := commands.Uname()
	if err != nil {
		return nil, err
	}
	out, err := runDiscovery(ctx, conn, command)
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(out)
	if len(fields) != 3 {
		return nil, &FactsParseError{Command: command, Output: out}
	}
	return map[string]interface{}{
		"os_type": strings.ToLower(fields[0]),
		"kernel":  fields[1],
		"arch":    fields[2],
	}, nil
}

// readHostname runs the command library's hostname and reports the short
// hostname.
func readHostname(ctx context.Context, conn connection.Connection) (map[string]interface{}, error) {
	command, err := commands.Hostname()
	if err != nil {
		return nil, err
	}
	out, err := runDiscovery(ctx, conn, command)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"hostname": strings.TrimSpace(out)}, nil
}

// readFQDN runs the command library's fully qualified hostname lookup.
func readFQDN(ctx context.Context, conn connection.Connection) (map[string]interface{}, error) {
	command, err := commands.FQDN()
	if err != nil {
		return nil, err
	}
	out, err := runDiscovery(ctx, conn, command)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"fqdn": strings.TrimSpace(out)}, nil
}

// readOSRelease parses the release file without executing its contents.
func readOSRelease(ctx context.Context, conn connection.Connection) (map[string]interface{}, error) {
	command, err := commands.OSRelease()
	if err != nil {
		return nil, err
	}
	out, err := runDiscovery(ctx, conn, command)
	if err != nil {
		return nil, err
	}

	kv := parseOSRelease(out)
	flavor := kv["ID"]
	family := kv["ID_LIKE"]
	if family == "" {
		family = flavor
	}
	release := kv["VERSION_ID"]
	major, minor, _ := strings.Cut(release, ".")

	values := map[string]interface{}{
		"os_flavor":        flavor,
		"os_family":        family,
		"os_release":       release,
		"os_release_major": nil,
		"os_release_minor": nil,
	}
	if major != "" {
		values["os_release_major"] = major
	}
	if minor != "" {
		values["os_release_minor"] = minor
	}
	return values, nil
}

// parseOSRelease reads os-release text as plain KEY=VALUE data, one
// assignment per line, unquoting a value wrapped in matching single or
// double quotes. Blank lines and comments are ignored, the same as the
// shell itself would skip them when sourcing the file.
func parseOSRelease(content string) map[string]string {
	kv := make(map[string]string)
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		kv[strings.TrimSpace(key)] = unquoteOSReleaseValue(strings.TrimSpace(value))
	}
	return kv
}

func unquoteOSReleaseValue(value string) string {
	if len(value) >= 2 {
		first, last := value[0], value[len(value)-1]
		if (first == '"' && last == '"') || (first == '\'' && last == '\'') {
			return value[1 : len(value)-1]
		}
	}
	return value
}

// runDiscovery executes one read-only discovery command and returns its
// stdout, failing on a transport error or a nonzero exit.
func runDiscovery(ctx context.Context, conn connection.Connection, command string) (string, error) {
	resp := conn.Execute(ctx, command, connection.Capture{Mode: connection.CaptureComplete})
	if resp.Error != nil {
		return "", resp.Error
	}
	if resp.CommandResult == nil {
		return "", fmt.Errorf("facts: %s: missing command result", command)
	}
	if resp.CommandResult.RC != 0 {
		return "", &FactsReadError{Command: command, Output: resp.CommandResult.Err}
	}
	return resp.CommandResult.Out, nil
}
