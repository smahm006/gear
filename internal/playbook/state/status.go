// Each play starts with fresh host variables and an empty failure list.
// Connections and event delivery belong to the enclosing run and survive
// the transition to the next play.

package state

import (
	"maps"
	"slices"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/variables"
)

// RunStatus holds the hosts and variables of one play.
type RunStatus struct {
	Hosts       map[string]*inventory.Host
	FailedHosts map[string]*inventory.Host
	// HostVariables holds the effective values at play entry and after saves.
	HostVariables map[string]map[string]interface{}
	sources       variables.Sources
	// PlaySudo holds the play's escalation setting.
	PlaySudo modules.SudoSetting
	// PlayExecutionOrder includes any explicit CLI override.
	PlayExecutionOrder engine.Strategy
	// Warnings collects duplicate-tier notices found while layering play
	// vars and extra-vars onto each host's already-resolved variables.
	Warnings []variables.DuplicateWarning
}

// NewRunStatus resolves the selected hosts and starts a fresh failure list.
func NewRunStatus(hosts map[string]*inventory.Host, sources variables.Sources, runtime map[string]variables.Runtime) *RunStatus {
	host_vars := make(map[string]map[string]interface{}, len(hosts))
	var warnings []variables.DuplicateWarning
	for _, name := range slices.Sorted(maps.Keys(hosts)) {
		resolved := sources.Resolve(hosts[name].VariableInput(), runtime[name])
		host_vars[name] = resolved.Values
		warnings = append(warnings, resolved.Warnings...)
	}

	return &RunStatus{
		Hosts:         hosts,
		sources:       sources,
		FailedHosts:   make(map[string]*inventory.Host),
		HostVariables: host_vars,
		Warnings:      warnings,
	}
}

// Save replaces whole runtime values. The effective view and persisted
// result own independent snapshots, even when a CLI value masks the save.
func (rs *RunState) Save(host string, values map[string]any) {
	rs.Runtime[host].Save(values, rs.Status.HostVariables[host], rs.Status.sources.Extra)
}

// TaskVariables gives a worker a private view for one task attempt.
func (rs *RunState) TaskVariables(host string, defaults map[string]any) map[string]any {
	status := rs.Status
	vars := status.sources.ScopedDefaults(status.Hosts[host].VariableInput(), defaults)
	return rs.Runtime[host].View(vars, status.HostVariables[host])
}
