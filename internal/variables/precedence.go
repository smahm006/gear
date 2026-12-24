package variables

import (
	"fmt"
	"maps"
	"slices"
)

// Tier identifies a variable source for precedence and conflict reporting.
type Tier int

const (
	TierGroupVars Tier = iota
	TierHostVars
	TierVarsFiles
	TierPlayVars
	TierRuntime
	TierExtraVars
)

func (t Tier) String() string {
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

// DuplicateWarning names a variable set in more than one precedence tier,
// and which location won.
type DuplicateWarning struct {
	Key     string
	Losing  string
	Winning string
}

func (w DuplicateWarning) String() string {
	return fmt.Sprintf("variable %q is set at %s and at %s; %s wins", w.Key, w.Losing, w.Winning, w.Winning)
}

type origin struct {
	tier     Tier
	location string
}

// Layers tracks origins only while merging tiers. Both inventory and
// play resolution report conflicts in key order within each tier.
type Layers struct {
	Resolved
	origins map[string]origin
}

// NewLayers starts an empty variable set with source tracking.
func NewLayers() *Layers {
	return &Layers{
		Resolved: Resolved{Values: make(map[string]any)},
		origins:  make(map[string]origin),
	}
}

// Apply adds a source in increasing precedence order. Runtime assignments replace whole values.
func (l *Layers) Apply(vars map[string]any, tier Tier, location string) {
	for _, key := range slices.Sorted(maps.Keys(vars)) {
		if prev, exists := l.origins[key]; exists && prev.tier != tier {
			l.Warnings = append(l.Warnings, DuplicateWarning{Key: key, Losing: prev.location, Winning: location})
		}
		l.origins[key] = origin{tier: tier, location: location}
	}
	if tier == TierRuntime {
		for key, value := range vars {
			l.Values[key] = Copy(value)
		}
		return
	}
	Overlay(l.Values, vars)
}
