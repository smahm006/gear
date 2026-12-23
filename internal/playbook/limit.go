// Host selection starts with the groups named by the play. A --limit
// expression can narrow that set, and NOT takes its complement within
// those groups. Without a limit, every host in those groups participates.

package playbook

import (
	"fmt"
	"slices"

	"github.com/smahm006/gear/internal/expression"
	"github.com/smahm006/gear/internal/inventory"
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

// resolveLimit returns the hosts in play that limit selects.
func resolveLimit(limit string, inv *inventory.Inventory, play *Play) (map[string]*inventory.Host, error) {
	node, err := expression.Parse(limit)
	if err != nil {
		return nil, &LimitValidationError{Limit: limit, Err: err}
	}
	resolved, err := expression.Eval(node, &hostResolver{inv: inv, play: play})
	if err != nil {
		return nil, &LimitValidationError{Limit: limit, Err: err}
	}
	hosts := make(map[string]*inventory.Host, len(resolved))
	for _, name := range resolved {
		hosts[name] = inv.Hosts[name]
	}
	return hosts, nil
}

func (play *Play) collectHosts(inv *inventory.Inventory) map[string]*inventory.Host {
	if play.limitedHosts != nil {
		return play.limitedHosts
	}
	hosts := make(map[string]*inventory.Host)
	for _, group := range play.Groups {
		for _, name := range inv.GroupHostsMembership.GroupToHosts[group] {
			hosts[name] = inv.Hosts[name]
		}
	}
	return hosts
}
