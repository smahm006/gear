// Variable resolution tracks the source of each value while merging tiers.
// This lets a warning name both definitions and identify which one won.

package inventory

import (
	"fmt"
	"maps"
	"slices"

	"github.com/smahm006/gear/internal/merge"
)

// VarTier names one tier of gear's variable precedence ladder:
// extra-vars > runtime (!set/save) > play vars > play vars_files > host
// vars > group vars > defaults, nearest group winning over its parents
// within the group-vars tier. inventory only knows about group vars and
// host vars; play vars, vars_files, runtime, extra-vars and a role's
// defaults are supplied by callers that do know about plays and roles.
type VarTier int

const (
	TierDefaults VarTier = iota
	TierGroupVars
	TierHostVars
	TierVarsFiles
	TierPlayVars
	TierRuntime
	TierExtraVars
)

func (t VarTier) String() string {
	switch t {
	case TierDefaults:
		return "defaults"
	case TierGroupVars:
		return "group vars"
	case TierHostVars:
		return "host vars"
	case TierVarsFiles:
		return "vars_files"
	case TierPlayVars:
		return "play vars"
	case TierRuntime:
		return "runtime"
	case TierExtraVars:
		return "extra-vars"
	default:
		return "unknown tier"
	}
}

// DuplicateVarWarning names a variable set in more than one precedence tier,
// and which location won.
type DuplicateVarWarning struct {
	Key     string
	Losing  string
	Winning string
}

func (w DuplicateVarWarning) String() string {
	return fmt.Sprintf("variable %q is set at %s and at %s; %s wins", w.Key, w.Losing, w.Winning, w.Winning)
}

type varOrigin struct {
	tier     VarTier
	location string
}

// varLayers tracks origins only while merging tiers. Both inventory and
// play resolution report conflicts in key order within each tier.
type varLayers struct {
	ResolvedVariables
	origins map[string]varOrigin
}

func newVarLayers() *varLayers {
	return &varLayers{
		ResolvedVariables: ResolvedVariables{Values: make(map[string]any)},
		origins:           make(map[string]varOrigin),
	}
}

func (l *varLayers) apply(vars map[string]any, tier VarTier, location string) {
	for _, key := range slices.Sorted(maps.Keys(vars)) {
		if prev, exists := l.origins[key]; exists && prev.tier != tier {
			l.Warnings = append(l.Warnings, DuplicateVarWarning{Key: key, Losing: prev.location, Winning: location})
		}
		l.origins[key] = varOrigin{tier: tier, location: location}
	}
	l.Values = merge.Layer(l.Values, vars)
}

// resolveInventoryVariables resolves each host's group-vars and host-vars
// tiers in place, nearest group winning over its parents and the host's own
// vars winning over every group. It returns a duplicate-tier warning for
// every variable set in both a group and the host itself. Called once, right
// after load, so a host's Variables are already fully resolved by the time
// anything reaches for them.
func (i *Inventory) resolveInventoryVariables() []DuplicateVarWarning {
	var warnings []DuplicateVarWarning
	for _, name := range slices.Sorted(maps.Keys(i.Hosts)) {
		host := i.Hosts[name]
		layers := newVarLayers()
		groupNames := i.GroupHostsMembership.HostsToGroup[name]
		// HostsToGroup is recorded innermost group first, so walking it in
		// reverse applies outermost ancestors first and lets nearer groups
		// override them.
		for idx := len(groupNames) - 1; idx >= 0; idx-- {
			groupName := groupNames[idx]
			group, ok := i.LookupGroup(groupName)
			if !ok {
				continue
			}
			layers.apply(group.Variables, TierGroupVars, fmt.Sprintf("group %q", groupName))
		}
		layers.apply(host.Variables, TierHostVars, fmt.Sprintf("host %q", name))
		host.Variables = layers.Values
		warnings = append(warnings, layers.Warnings...)
	}
	return warnings
}

// ResolvedVariables is a host's effective variables for one play, plus any
// duplicate-tier warnings found while layering varsFiles, playVars and
// extraVars on top of its already-resolved group/host variables.
type ResolvedVariables struct {
	Values   map[string]interface{}
	Warnings []DuplicateVarWarning
}

// ResolveHostVariables layers defaults, host (already resolved against
// groups), play vars_files, play vars, this host's runtime values and
// extra-vars onto host, in that order of increasing precedence (D17). Any
// of defaults, varsFiles, playVars, runtime or extraVars may be nil.
func (i *Inventory) ResolveHostVariables(host *Host, varsFiles, playVars, runtime, extraVars, defaults map[string]interface{}) *ResolvedVariables {
	layers := newVarLayers()
	layers.apply(defaults, TierDefaults, "defaults")
	layers.apply(host.Variables, TierHostVars, fmt.Sprintf("host %q", host.Name))
	layers.apply(varsFiles, TierVarsFiles, "vars_files")
	layers.apply(playVars, TierPlayVars, "play vars")
	layers.apply(runtime, TierRuntime, "runtime")
	layers.apply(extraVars, TierExtraVars, "extra-vars")

	return &layers.ResolvedVariables
}
