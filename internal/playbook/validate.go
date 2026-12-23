// Play validation runs in two stages. Loading checks group names and
// expands the special group "all". Execution checks that host selection
// still leaves at least one target after applying --limit.

package playbook

import (
	"fmt"
	"maps"
	"slices"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/inventory"
)

type PlayValidationError struct {
	Name string
	Err  error
}

func (e *PlayValidationError) Unwrap() error { return e.Err }

func (e *PlayValidationError) Error() string {
	return fmt.Sprintf("validating play %q:\n%v", e.Name, e.Err)
}

func validateGroups(inventory *inventory.Inventory, play *Play) error {
	if len(play.Groups) == 0 {
		return &PlayValidationError{Name: play.Name, Err: fmt.Errorf("groups must contain at least one group")}
	}
	all := false
	for _, group_name := range play.Groups {
		if group_name == "all" {
			all = true
		} else if _, ok := inventory.LookupGroup(group_name); !ok {
			return &PlayValidationError{Name: play.Name, Err: fmt.Errorf("at least one referenced group (%s) is not found in inventory", group_name)}
		}
	}
	if all {
		play.Groups = slices.Sorted(maps.Keys(inventory.Groups))
	}
	return nil
}

// Validate the play even when a CLI override will take precedence.
func resolveExecutionOrder(flags *cli.Flags, play *Play) (engine.Strategy, error) {
	order := play.ExecutionOrder.Value
	if !play.ExecutionOrder.IsZero() && (play.ExecutionOrder.ShortTag() != "!!str" || (order != cli.ExecutionOrderTask && order != cli.ExecutionOrderHost)) {
		return 0, &PlayValidationError{
			Name: play.Name,
			Err:  fmt.Errorf("invalid execution_order %q: must be %q or %q", order, cli.ExecutionOrderTask, cli.ExecutionOrderHost),
		}
	}
	if flags.ExecutionOrder != "" {
		order = flags.ExecutionOrder
	}
	if order == cli.ExecutionOrderHost {
		return engine.HostOrder, nil
	}
	return engine.TaskOrder, nil
}

func validateHosts(hosts map[string]*inventory.Host, play *Play) error {
	if len(hosts) == 0 {
		return &PlayValidationError{
			Name: play.Name,
			Err:  fmt.Errorf("no hosts selected by groups in play"),
		}
	}
	return nil
}
