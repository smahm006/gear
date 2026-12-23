// Facts gathers explicitly requested system information and publishes it
// under the host's gear_facts dictionary. Query does the only work this
// module ever does - a read, never a write - so the FSM verdict is always
// IsMatched: there is no create, modify or remove verdict for discovery to
// report (D21).

package modules

import (
	"context"
	"fmt"
	"strings"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/tasks/cmd"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/yamlx"
)

// factsFieldNames names every field !facts can gather (D21), in table
// order. gather omitted or empty selects all of them.
var factsFieldNames = []string{
	"os_type", "os_flavor", "os_family", "os_release",
	"os_release_major", "os_release_minor", "arch", "kernel",
	"hostname", "fqdn",
}

var factsFieldSet = buildFactsFieldSet()

func buildFactsFieldSet() map[string]bool {
	set := make(map[string]bool, len(factsFieldNames))
	for _, name := range factsFieldNames {
		set[name] = true
	}
	return set
}

// factsGroup is one discovery command and the fields it answers - reads
// are shared by source, so a group runs at most once per Query regardless
// of how many of its fields are requested (D21).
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

// Facts gathers the host facts named by Gather, refreshing exactly those
// fields each time and leaving every other previously gathered field in
// gear_facts untouched (D21). Gather is never empty after decoding: a bare
// task or an omitted gather both resolve to every supported field.
type Facts struct {
	Gather []string
}

// UnknownFactError reports gather naming a field !facts does not support
// (D21) - rejected at load time, never discovered at runtime.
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

	var names []string
	switch fields.Gather.Kind {
	case 0:
		// gather omitted entirely (D20) - gather everything.
	case yamlx.ScalarNode:
		if fields.Gather.Tag != "!!null" && fields.Gather.Value != "" {
			names = []string{fields.Gather.Value}
		}
	case yamlx.SequenceNode:
		for _, item := range fields.Gather.Content {
			names = append(names, item.Value)
		}
	default:
		return &InvalidGatherError{}
	}

	for _, name := range names {
		if !factsFieldSet[name] {
			return &UnknownFactError{Name: name}
		}
	}
	if len(names) == 0 {
		names = factsFieldNames
	}
	f.Gather = names
	return nil
}

// FactsReadError reports a discovery command that ran but exited nonzero -
// a failed read (D21), not a Go error from the transport itself.
type FactsReadError struct {
	Command string
	Output  string
}

func (e *FactsReadError) Error() string {
	return fmt.Sprintf("facts: %s failed: %s", e.Command, strings.TrimSpace(e.Output))
}

// FactsParseError reports a discovery command whose output did not parse
// as expected - a bug in the command built, or an unsupported remote
// environment, never a user-correctable error.
type FactsParseError struct {
	Command string
	Output  string
}

func (e *FactsParseError) Error() string {
	return fmt.Sprintf("facts: unparsable %s output %q", e.Command, e.Output)
}

// Query is the only work Facts ever does: it runs exactly the discovery
// commands whose fields were requested, keeps only the requested fields
// from each one, and merges them over gear_facts' existing value so a
// partial refresh never drops a field gathered by an earlier task (D21).
func (f *Facts) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	requested := make(map[string]bool, len(f.Gather))
	for _, name := range f.Gather {
		requested[name] = true
	}

	gathered := make(map[string]interface{}, len(f.Gather))
	for _, group := range factsGroups {
		if !anyRequested(group.fields, requested) {
			continue
		}
		values, err := group.read(ctx, conn)
		if err != nil {
			return nil, err
		}
		for name, value := range values {
			if requested[name] {
				gathered[name] = value
			}
		}
	}

	merged := mergeFacts(existingFacts(vars), gathered)
	return &exchange.TaskRequest{Type: exchange.IsMatched, Observed: merged}, nil
}

func anyRequested(fields []string, requested map[string]bool) bool {
	for _, name := range fields {
		if requested[name] {
			return true
		}
	}
	return false
}

// existingFacts reads the host's current gear_facts value, or nil the
// first time facts ever runs for this host.
func existingFacts(vars map[string]interface{}) map[string]interface{} {
	if vars == nil {
		return nil
	}
	existing, _ := vars["gear_facts"].(map[string]interface{})
	return existing
}

// mergeFacts overlays gathered on top of existing, so a field this Query
// did not request keeps its last known value.
func mergeFacts(existing, gathered map[string]interface{}) map[string]interface{} {
	merged := make(map[string]interface{}, len(existing)+len(gathered))
	for name, value := range existing {
		merged[name] = value
	}
	for name, value := range gathered {
		merged[name] = value
	}
	return merged
}

// readUname runs the command library's uname and reports os_type (the
// kernel name, lowercased to match the table's "linux"), kernel (the
// kernel release) and arch (the machine architecture) from one read.
func readUname(ctx context.Context, conn connection.Connection) (map[string]interface{}, error) {
	command, err := cmd.Uname()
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
	command, err := cmd.Hostname()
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
	command, err := cmd.FQDN()
	if err != nil {
		return nil, err
	}
	out, err := runDiscovery(ctx, conn, command)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{"fqdn": strings.TrimSpace(out)}, nil
}

// readOSRelease runs the command library's os-release read and parses its
// KEY=VALUE text as data (D21), never as a config file to execute. ID
// names the distribution (os_flavor); ID_LIKE, when present, names its
// family, otherwise the flavor is its own family. VERSION_ID splits on its
// first "." into os_release_major and os_release_minor - nil, not an
// empty string, when a component is genuinely absent, so a Debian release
// with no minor component is never mistaken for one parsed as "".
func readOSRelease(ctx context.Context, conn connection.Connection) (map[string]interface{}, error) {
	command, err := cmd.OSRelease()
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
	major, minor := splitReleaseVersion(release)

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

// splitReleaseVersion splits release on its first "." into major and
// minor components. Never infers a minor version from anything but
// release's own text (D21): a release with no "." reports an empty minor,
// not a guess.
func splitReleaseVersion(release string) (major, minor string) {
	if release == "" {
		return "", ""
	}
	major, minor, _ = strings.Cut(release, ".")
	return major, minor
}

// runDiscovery executes one read-only discovery command and returns its
// stdout, failing on a transport error or a nonzero exit.
func runDiscovery(ctx context.Context, conn connection.Connection, command string) (string, error) {
	resp := conn.Execute(ctx, command)
	if resp.Error != nil {
		return "", resp.Error
	}
	if resp.CommandResult == nil {
		return "", &FactsParseError{Command: command, Output: ""}
	}
	if resp.CommandResult.RC != 0 {
		return "", &FactsReadError{Command: command, Output: resp.CommandResult.Err}
	}
	return resp.CommandResult.Out, nil
}

// GathersFacts reports that this response's Fields merge into gear_facts
// (D21), rather than naming top-level runtime variables (D25) or a single
// task's save: name.
func (f *Facts) GathersFacts() bool { return true }

func (f *Facts) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "facts", Method: "Create"}
}

func (f *Facts) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "facts", Method: "Modify"}
}

func (f *Facts) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "facts", Method: "Remove"}
}

func (f *Facts) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "facts", Method: "Execute"}
}
