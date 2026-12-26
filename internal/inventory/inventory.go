// Package inventory loads the group tree and indexes membership by host
// and by group. It resolves inherited variables and environment settings
// before a play selects its hosts.
package inventory

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"

	"github.com/smahm006/gear/internal/variables"
	"github.com/smahm006/gear/internal/yamlx"
)

type GroupHostsMembership struct {
	GroupToHosts map[string][]string
	HostsToGroup map[string][]string
}

type Inventory struct {
	Groups               map[string]*Group
	Hosts                map[string]*Host
	GroupHostsMembership *GroupHostsMembership
	// Warnings collects duplicate-tier notices found while resolving each
	// host's group/host variables at load time.
	Warnings []variables.DuplicateWarning
}

func NewInventory() *Inventory {
	return &Inventory{
		Groups: make(map[string]*Group),
		Hosts:  make(map[string]*Host),
		GroupHostsMembership: &GroupHostsMembership{
			GroupToHosts: make(map[string][]string),
			HostsToGroup: make(map[string][]string),
		},
	}
}

// Load parses the group tree and resolves each host's inherited settings.
func (i *Inventory) Load(path string) error {
	if path == "" {
		path = "inventory.yml"
	}
	yaml_data, err := os.ReadFile(path)
	if err != nil {
		return &ValidationError{Path: path, Err: err}
	}
	var m map[string]interface{}
	if err := yamlx.Unmarshal(path, yaml_data, &m); err != nil {
		// Before the inventory loads, both excerpts and decoder messages
		// can quote passwords that Gear cannot yet identify.
		switch e := err.(type) {
		case *yamlx.Error:
			e.Source, e.Msg = "", "invalid inventory YAML"
		case yamlx.Errors:
			for _, problem := range e {
				problem.Source, problem.Msg = "", "invalid inventory YAML"
			}
		}
		return err
	}
	// Membership is recorded children first and resolved in reverse.
	// Lexical traversal breaks ties between sibling groups consistently.
	for _, gname := range slices.Sorted(maps.Keys(m)) {
		group, err := i.parseGroup(path, gname, m[gname], nil)
		if err != nil {
			return err
		}
		i.Groups[gname] = group
	}
	if err = validateInventoryData(path, i); err != nil {
		return err
	}
	i.inheritEnvironment()
	i.Warnings = i.resolveInventoryVariables()
	if err := validateTransport(path, i); err != nil {
		return err
	}
	if err := validateGearSudo(path, i); err != nil {
		return err
	}
	if err := validateSSHTimeout(path, i); err != nil {
		return err
	}
	return validateSSHPassword(path, i)
}

func (i *Inventory) parseGroup(path, name string, raw any, parent *Group) (*Group, error) {
	body, ok := raw.(map[string]any)
	if !ok {
		if parent == nil {
			return nil, &ValidationError{Path: path, Err: errors.New("every top-level key must be a group mapping")}
		}
		return nil, &ValidationError{Path: path, Err: fmt.Errorf("group %q: every key other than vars, env and hosts must be a group mapping", parent.Name)}
	}
	group := NewGroup(name)
	if parent != nil {
		group.ParentGroups[parent.Name] = parent
	}
	for _, key := range slices.Sorted(maps.Keys(body)) {
		value := body[key]
		switch key {
		case "vars", "env":
			values, err := mapping(path, key, value)
			if err != nil {
				return nil, err
			}
			if key == "vars" {
				group.Variables = values
			} else {
				copyEnvironment(group.Environment, values)
			}
		case "hosts":
			specs, err := parseHostsValue(path, value)
			if err != nil {
				return nil, err
			}
			for _, spec := range specs {
				host := i.declareHost(spec)
				group.Hosts[host.Name] = host
			}
		default:
			child, err := i.parseGroup(path, key, value, group)
			if err != nil {
				return nil, err
			}
			group.SubGroups[key] = child
			maps.Copy(group.Hosts, child.Hosts)
		}
	}
	// Record children first so the variable resolver can apply parents first.
	membership := i.GroupHostsMembership
	for _, host := range slices.Sorted(maps.Keys(group.Hosts)) {
		membership.GroupToHosts[name] = append(membership.GroupToHosts[name], host)
		membership.HostsToGroup[host] = append(membership.HostsToGroup[host], name)
	}
	return group, nil
}

// declareHost returns the one Host shared by every group that lists
// spec.name, so a bare mention in a second group keeps the settings given
// in the first. The earliest declaration of a key wins, the same
// tie-break sibling groups use.
func (i *Inventory) declareHost(spec hostSpec) *Host {
	host, ok := i.Hosts[spec.name]
	if !ok {
		host = NewHost(spec.name)
		i.Hosts[spec.name] = host
	}
	host.Variables = variables.Merge(spec.vars, host.Variables)
	env := make(map[string]string, len(spec.env))
	copyEnvironment(env, spec.env)
	fillEnvironment(host.Environment, env)
	return host
}

func copyEnvironment(dst map[string]string, src map[string]any) {
	for key, value := range src {
		dst[key] = fmt.Sprint(value)
	}
}

// fillEnvironment adds only the keys dst does not already set.
func fillEnvironment(dst, src map[string]string) {
	for key, value := range src {
		if _, set := dst[key]; !set {
			dst[key] = value
		}
	}
}

// inheritEnvironment follows variable precedence: a host's own setting
// wins, then its nearest group. HostsToGroup lists the nearest group first.
func (i *Inventory) inheritEnvironment() {
	for name, host := range i.Hosts {
		for _, group_name := range i.GroupHostsMembership.HostsToGroup[name] {
			if group, ok := i.LookupGroup(group_name); ok {
				fillEnvironment(host.Environment, group.Environment)
			}
		}
	}
}

func lookupGroupNested(m map[string]*Group, name string) (*Group, bool) {
	if group, exists := m[name]; exists {
		return group, exists
	}
	for _, key := range slices.Sorted(maps.Keys(m)) {
		group := m[key]
		if group.SubGroups != nil {
			if found, exists := lookupGroupNested(group.SubGroups, name); exists {
				return found, exists
			}
		}
	}
	return nil, false
}

func (i *Inventory) LookupGroup(name string) (*Group, bool) {
	return lookupGroupNested(i.Groups, name)
}

func (i *Inventory) LookupHost(name string) (*Host, bool) {
	host, ok := i.Hosts[name]
	return host, ok
}

// hostSpec is one host entry parsed out of a "hosts:" block, in whichever of
// the three accepted forms it was written.
type hostSpec struct {
	name string
	vars map[string]interface{}
	env  map[string]interface{}
}

// parseHostName coerces a host key/value to a string. YAML parses an
// unquoted, dotted-but-not-IP-shaped scalar such as 10.1 as a float, so a
// quoted "10.1" and a bare 10.1 must still produce the same host name.
func parseHostName(raw interface{}) (string, error) {
	switch raw.(type) {
	case string, int, int64, float64, bool:
		return fmt.Sprint(raw), nil
	default:
		return "", errors.New("invalid host name")
	}
}

// parseHostData reads one host's body - vars: and env: - under either the
// map or list hosts: form. A bare entry (hosts: { 10.0.0.1: }) decodes as a
// nil body and is accepted as a host with no vars or env.
func parseHostData(path, name string, data interface{}) (hostSpec, error) {
	spec := hostSpec{name: name}
	if data == nil {
		return spec, nil
	}
	body, ok := data.(map[string]interface{})
	if !ok {
		return spec, &ValidationError{Path: path, Err: fmt.Errorf("invalid yaml format for host %q", name)}
	}
	for _, key := range slices.Sorted(maps.Keys(body)) {
		value := body[key]
		switch key {
		case "vars", "env":
			values, err := mapping(path, key, value)
			if err != nil {
				return spec, err
			}
			if key == "vars" {
				spec.vars = values
			} else {
				spec.env = values
			}
		default:
			return spec, &ValidationError{Path: path, Err: fmt.Errorf("host %q: unknown key, want vars or env", name)}
		}
	}
	return spec, nil
}

// parseHostsValue accepts all three documented hosts: forms: a single
// scalar, a map of host to body, or a list mixing bare names and maps.
func parseHostsValue(path string, value interface{}) ([]hostSpec, error) {
	switch v := value.(type) {
	case map[string]interface{}:
		specs := make([]hostSpec, 0, len(v))
		for _, name := range slices.Sorted(maps.Keys(v)) {
			data := v[name]
			spec, err := parseHostData(path, name, data)
			if err != nil {
				return nil, err
			}
			specs = append(specs, spec)
		}
		return specs, nil
	case []interface{}:
		var specs []hostSpec
		for _, item := range v {
			if body, ok := item.(map[string]interface{}); ok {
				for _, name := range slices.Sorted(maps.Keys(body)) {
					data := body[name]
					spec, err := parseHostData(path, name, data)
					if err != nil {
						return nil, err
					}
					specs = append(specs, spec)
				}
				continue
			}
			name, err := parseHostName(item)
			if err != nil {
				return nil, &ValidationError{Path: path, Err: fmt.Errorf("invalid yaml format for key %q", "hosts")}
			}
			specs = append(specs, hostSpec{name: name})
		}
		return specs, nil
	default:
		name, err := parseHostName(v)
		if err != nil {
			return nil, &ValidationError{Path: path, Err: fmt.Errorf("invalid yaml format for key %q", "hosts")}
		}
		return []hostSpec{{name: name}}, nil
	}
}
