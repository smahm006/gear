package inventory

import (
	"fmt"
	"maps"
	"slices"

	"github.com/smahm006/gear/internal/variables"
)

// resolveInventoryVariables applies parent groups before nearer groups and host
// values last. It warns when a host overrides a group variable.
func (i *Inventory) resolveInventoryVariables() []variables.DuplicateWarning {
	var warnings []variables.DuplicateWarning
	for _, name := range slices.Sorted(maps.Keys(i.Hosts)) {
		host := i.Hosts[name]
		layers := variables.NewLayers()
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
			layers.Apply(group.Variables, variables.TierGroupVars, fmt.Sprintf("group %q", groupName))
		}
		host.variableLayers = append(host.variableLayers, host.Variables)
		layers.Apply(host.Variables, variables.TierHostVars, fmt.Sprintf("host %q", name))
		host.Variables = layers.Values
		warnings = append(warnings, layers.Warnings...)
	}
	return warnings
}

// VariableInput includes intermediate layers so a reset can mask weaker defaults.
func (h *Host) VariableInput() variables.HostInput {
	return variables.HostInput{Name: h.Name, Values: h.Variables, Layers: h.variableLayers}
}
