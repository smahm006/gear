// Each play starts with fresh host variables and an empty failure list.
// Connections and event delivery belong to the enclosing run and survive
// the transition to the next play.

package state

import (
	"maps"
	"slices"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/inventory"
)

// RunStatus holds the hosts and variables of one play.
type RunStatus struct {
	Hosts       map[string]*inventory.Host
	FailedHosts map[string]*inventory.Host
	// HostVariables holds each host's own effective variable map, resolved
	// once per play: extra-vars > play vars > host vars > group vars.
	HostVariables map[string]map[string]interface{}
	// PlayVariables is extra-vars layered over play vars, with no
	// per-host component - used for play-scoped templating that is not
	// run against a particular host.
	PlayVariables map[string]interface{}
	// PlaySudo is the current play's sudo: value, the middle tier of the
	// CLI/play/task sudo precedence (D27).
	PlaySudo string
	// PlayExecutionOrder is the current play's task|host selection, already
	// resolved against the CLI override and defaulted (D32-D33).
	PlayExecutionOrder engine.Strategy
	// Warnings collects duplicate-tier notices found while layering play
	// vars and extra-vars onto each host's already-resolved variables.
	Warnings []inventory.DuplicateVarWarning
}

// NewRunStatus resolves hosts' effective variables once for the play, using
// inv's per-host group/host precedence as the base and layering playVars and
// extraVars - both optional - on top with higher precedence.
func NewRunStatus(hosts map[string]*inventory.Host, inv *inventory.Inventory, playVars, extraVars map[string]interface{}) *RunStatus {
	play_vars := make(map[string]interface{}, len(playVars)+len(extraVars))
	maps.Copy(play_vars, playVars)
	maps.Copy(play_vars, extraVars)

	host_vars := make(map[string]map[string]interface{}, len(hosts))
	var warnings []inventory.DuplicateVarWarning
	for _, name := range slices.Sorted(maps.Keys(hosts)) {
		resolved := inv.ResolveHostVariables(hosts[name], playVars, extraVars, nil)
		host_vars[name] = resolved.Values
		warnings = append(warnings, resolved.Warnings...)
	}

	return &RunStatus{
		Hosts:         hosts,
		FailedHosts:   make(map[string]*inventory.Host),
		HostVariables: host_vars,
		PlayVariables: play_vars,
		Warnings:      warnings,
	}
}
