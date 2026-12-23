// Host selection starts with the groups named by the play. A --limit
// expression can narrow that set, and NOT takes its complement within
// those groups. Without a limit, every host in those groups participates.

package playbook

import (
	"fmt"
	"maps"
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

// hostResolver restricts inventory matches to the play. A known name selects
// only those of its hosts that are in the play, possibly none.
type hostResolver struct {
	inv    *inventory.Inventory
	inPlay map[string]*inventory.Host
}

func (r *hostResolver) Resolve(name string) (expression.Set, error) {
	if members, ok := r.inv.GroupHostsMembership.GroupToHosts[name]; ok {
		var matches []string
		for _, member := range members {
			if _, selected := r.inPlay[member]; selected {
				matches = append(matches, member)
			}
		}
		return expression.NewSet(matches...), nil
	}
	if _, ok := r.inPlay[name]; ok {
		return expression.NewSet(name), nil
	}
	if _, ok := r.inv.LookupHost(name); ok {
		return expression.NewSet(), nil
	}
	// Empty groups have no membership entry.
	if _, ok := r.inv.LookupGroup(name); ok {
		return expression.NewSet(), nil
	}
	return nil, &expression.UnknownNameError{Name: name}
}

func (r *hostResolver) All() (expression.Set, error) {
	return slices.Sorted(maps.Keys(r.inPlay)), nil
}

// resolveLimit returns the hosts in play that limit selects.
func resolveLimit(limit string, inv *inventory.Inventory, play *Play) (map[string]*inventory.Host, error) {
	node, err := expression.Parse(limit)
	if err != nil {
		return nil, &LimitValidationError{Limit: limit, Err: err}
	}
	resolved, err := expression.Eval(node, &hostResolver{inv: inv, inPlay: play.groupHosts(inv)})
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
	return play.groupHosts(inv)
}

// groupHosts defines the same starting scope for unrestricted plays and every
// operand of a limit expression, including the complement taken by NOT.
func (play *Play) groupHosts(inv *inventory.Inventory) map[string]*inventory.Host {
	hosts := make(map[string]*inventory.Host)
	for _, group := range play.Groups {
		for _, name := range inv.GroupHostsMembership.GroupToHosts[group] {
			hosts[name] = inv.Hosts[name]
		}
	}
	return hosts
}
