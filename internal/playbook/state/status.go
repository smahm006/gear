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
	"github.com/smahm006/gear/internal/tasks/modules"
)

// RunStatus holds the hosts and variables of one play.
type RunStatus struct {
	Hosts       map[string]*inventory.Host
	FailedHosts map[string]*inventory.Host
	// HostVariables holds the effective values at play entry and after saves.
	HostVariables map[string]map[string]interface{}
	sources       inventory.PlayVars
	// PlayVariables is extra-vars layered over play vars layered over
	// vars_files, with no per-host component - used for play-scoped
	// templating that is not run against a particular host.
	PlayVariables map[string]interface{}
	// PlaySudo is the current play's sudo: value, one tier of the
	// CLI/inventory/play/task sudo precedence (D11).
	PlaySudo modules.SudoSetting
	// PlayExecutionOrder is the current play's task|host selection, already
	// resolved against the CLI override and defaulted (D32-D33).
	PlayExecutionOrder engine.Strategy
	// Warnings collects duplicate-tier notices found while layering play
	// vars and extra-vars onto each host's already-resolved variables.
	Warnings []inventory.DuplicateVarWarning
}

// NewRunStatus resolves the selected hosts and starts a fresh failure list.
func NewRunStatus(hosts map[string]*inventory.Host, sources inventory.PlayVars, runtime map[string]map[string]any) *RunStatus {
	host_vars := make(map[string]map[string]interface{}, len(hosts))
	var warnings []inventory.DuplicateVarWarning
	for _, name := range slices.Sorted(maps.Keys(hosts)) {
		resolved := sources.ResolveHostVariables(hosts[name], runtime[name])
		host_vars[name] = resolved.Values
		warnings = append(warnings, resolved.Warnings...)
	}

	return &RunStatus{
		Hosts:         hosts,
		sources:       sources,
		FailedHosts:   make(map[string]*inventory.Host),
		HostVariables: host_vars,
		PlayVariables: sources.Values(),
		Warnings:      warnings,
	}
}

// Save replaces whole runtime values. The effective view and persisted
// result own independent snapshots, even when a CLI value masks the save.
func (rs *RunState) Save(host string, values map[string]any) {
	for key, value := range values {
		rs.Runtime[host][key] = merge.Copy(value)
		if _, masked := rs.Status.sources.Extra[key]; !masked {
			rs.Status.HostVariables[host][key] = merge.Copy(value)
		}
	}
}

// TaskVariables gives a worker a private view. A saved dictionary must
// never inherit fields from a play or role default of the same name.
func (rs *RunState) TaskVariables(host string, defaults map[string]any) map[string]any {
	vars := rs.Status.sources.ScopedDefaults(rs.Status.Hosts[host], defaults)
	for key := range rs.Runtime[host] {
		delete(vars, key)
	}
	merge.Overlay(vars, rs.Status.HostVariables[host])
	return vars
}
