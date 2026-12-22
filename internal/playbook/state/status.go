// Each play starts with fresh host variables and an empty failure list.
// Connections and event delivery belong to the enclosing run and survive
// the transition to the next play.

package state

import (
	"maps"
	"slices"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/merge"
)

// RunStatus holds the hosts and variables of one play.
type RunStatus struct {
	Hosts       map[string]*inventory.Host
	FailedHosts map[string]*inventory.Host
	// HostVariables holds each host's own effective variable map, resolved
	// once per play: extra-vars > play vars > vars_files > host vars >
	// group vars (D17).
	HostVariables map[string]map[string]interface{}
	// PlayVariables is extra-vars layered over play vars layered over
	// vars_files, with no per-host component - used for play-scoped
	// templating that is not run against a particular host.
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
// inv's per-host group/host precedence as the base and layering varsFiles,
// playVars, each host's persisted runtime values and extraVars - all
// optional - on top with increasing precedence (D17, D19). runtime is
// RunState.Runtime; a host missing from it (never seen before in this run)
// resolves as if it had none.
func NewRunStatus(hosts map[string]*inventory.Host, inv *inventory.Inventory, varsFiles, playVars, extraVars map[string]interface{}, runtime map[string]map[string]interface{}) *RunStatus {
	play_vars := merge.Layer(merge.Layer(varsFiles, playVars), extraVars)

	host_vars := make(map[string]map[string]interface{}, len(hosts))
	var warnings []inventory.DuplicateVarWarning
	for _, name := range slices.Sorted(maps.Keys(hosts)) {
		resolved := inv.ResolveHostVariables(hosts[name], varsFiles, playVars, runtime[name], extraVars, nil)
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
