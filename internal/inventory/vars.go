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
	TierGroupVars VarTier = iota
	TierHostVars
	TierVarsFiles
	TierPlayVars
	TierRuntime
	TierExtraVars
)

func (t VarTier) String() string {
	switch t {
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
	if tier == TierRuntime {
		for key, value := range vars {
			l.Values[key] = merge.Copy(value)
		}
		return
	}
	merge.Overlay(l.Values, vars)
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
			host.variableLayers = append(host.variableLayers, group.Variables)
			layers.apply(group.Variables, TierGroupVars, fmt.Sprintf("group %q", groupName))
		}
		host.variableLayers = append(host.variableLayers, host.Variables)
		layers.apply(host.Variables, TierHostVars, fmt.Sprintf("host %q", name))
		host.Variables = layers.Values
		warnings = append(warnings, layers.Warnings...)
	}
	return warnings
}

// VarsFile preserves load order and source context for conflict warnings.
type VarsFile struct {
	Path   string
	Values map[string]any
}

// PlayVars groups the per-play inputs in increasing precedence.
type PlayVars struct {
	Files         []VarsFile
	Inline, Extra map[string]any
}

// Values resolves the play-wide view used by item expansion.
func (p PlayVars) Values() map[string]any {
	out := make(map[string]any)
	for _, file := range p.Files {
		merge.Overlay(out, file.Values)
	}
	merge.Overlay(out, p.Inline)
	merge.Overlay(out, p.Extra)
	return out
}

// ResolvedVariables holds a host's effective variables and conflict warnings.
type ResolvedVariables struct {
	Values   map[string]any
	Warnings []DuplicateVarWarning
}

// ResolveHostVariables applies each file separately. Pre-merging files can
// resurrect a weaker mapping when an intervening value cleared it.
func (p PlayVars) ResolveHostVariables(host *Host, runtime map[string]any) *ResolvedVariables {
	layers := newVarLayers()
	layers.apply(host.Variables, TierHostVars, fmt.Sprintf("host %q", host.Name))
	for _, file := range p.Files {
		layers.apply(file.Values, TierVarsFiles, fmt.Sprintf("vars_files %q", file.Path))
	}
	layers.apply(p.Inline, TierPlayVars, "play vars")
	layers.apply(runtime, TierRuntime, "runtime")
	layers.apply(p.Extra, TierExtraVars, "extra-vars")
	return &layers.ResolvedVariables
}

// ScopedDefaults drops defaults masked by a scalar, list or null in any
// intermediate layer. The final host view alone cannot reveal these resets.
func (p PlayVars) ScopedDefaults(host *Host, defaults map[string]any) map[string]any {
	out := merge.Layer(defaults)
	if len(out) == 0 {
		return out
	}
	for _, layer := range host.variableLayers {
		pruneDefaults(out, layer)
	}
	pruneDefaults(out, host.Variables)
	for _, file := range p.Files {
		pruneDefaults(out, file.Values)
	}
	return out
}

func pruneDefaults(defaults, layer map[string]any) {
	for key, value := range defaults {
		override, found := layer[key]
		if !found {
			continue
		}
		base, base_ok := value.(map[string]any)
		overlay, overlay_ok := override.(map[string]any)
		if base_ok && overlay_ok {
			pruneDefaults(base, overlay)
		} else {
			delete(defaults, key)
		}
	}
}
