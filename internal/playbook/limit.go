// Host selection starts with the groups named by the play. A --limit
// expression can narrow that set, and NOT takes its complement within
// those groups. Without a limit, every host in those groups participates.

package playbook

import (
	"fmt"
	"slices"

	"github.com/smahm006/gear/internal/expression"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/playbook/state"
)

// LimitValidationError wraps a --limit expression error with the expression
// that produced it.
type LimitValidationError struct {
	Limit string
	Err   error
}

func (e *LimitValidationError) Error() string {
	return fmt.Sprintf("invalid limit %q\n%v", e.Limit, e.Err)
}

func (e *LimitValidationError) Unwrap() error { return e.Err }

// hostResolver resolves --limit names to hosts in inv, restricted to groups
// that are actually part of play. A group or host that exists in inv but
// falls outside play's groups is a known name that simply matches nothing
// here - not an error. A name inv has never heard of is a typo.
type hostResolver struct {
	inv  *inventory.Inventory
	play *Play
}

func (r *hostResolver) Resolve(name string) (expression.Set, error) {
	if hosts, ok := r.inv.GroupHostsMembership.GroupToHosts[name]; ok {
		if !slices.Contains(r.play.Groups, name) {
			return expression.NewSet(), nil
		}
		return expression.NewSet(hosts...), nil
	}
	if groups, ok := r.inv.GroupHostsMembership.HostsToGroup[name]; ok {
		for _, group := range groups {
			if slices.Contains(r.play.Groups, group) {
				return expression.NewSet(name), nil
			}
		}
		return expression.NewSet(), nil
	}
	return nil, &expression.UnknownNameError{Name: name}
}

func (r *hostResolver) All() (expression.Set, error) {
	var hosts []string
	for _, group := range r.play.Groups {
		hosts = append(hosts, r.inv.GroupHostsMembership.GroupToHosts[group]...)
	}
	return expression.NewSet(hosts...), nil
}

// resolveLimit returns the names of play's hosts that limit selects.
func resolveLimit(limit string, inv *inventory.Inventory, play *Play) (expression.Set, error) {
	node, err := expression.Parse(limit)
	if err != nil {
		return nil, &LimitValidationError{Limit: limit, Err: err}
	}
	resolved, err := expression.Eval(node, &hostResolver{inv: inv, play: play})
	if err != nil {
		return nil, &LimitValidationError{Limit: limit, Err: err}
	}
	return resolved, nil
}

func getHostsGivenLimit(limit string, run_state *state.RunState, play *Play) (map[string]*inventory.Host, error) {
	resolved, err := resolveLimit(limit, run_state.Inventory, play)
	if err != nil {
		return nil, err
	}

	limited := make(map[string]*inventory.Host, len(resolved))
	for _, name := range resolved {
		limited[name], _ = run_state.Inventory.LookupHost(name)
	}
	return limited, nil
}

func collectHosts(state *state.RunState, play *Play) (map[string]*inventory.Host, error) {
	if limit := state.ParsedFlags.Limit; limit != "" {
		return getHostsGivenLimit(limit, state, play)
	}
	hosts := make(map[string]*inventory.Host)
	for _, group := range play.Groups {
		for _, name := range state.Inventory.GroupHostsMembership.GroupToHosts[group] {
			hosts[name] = state.Inventory.Hosts[name]
		}
	}
	return hosts, nil
}
