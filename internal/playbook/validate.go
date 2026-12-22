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
	for _, group_name := range play.Groups {
		if group_name == "all" {
			play.Groups = slices.Sorted(maps.Keys(inventory.Groups))
			break
		} else {
			_, ok := inventory.LookupGroup(group_name)
			if !ok {
				return &PlayValidationError{Name: play.Name, Err: fmt.Errorf("at least one referenced group (%s) is not found in inventory", group_name)}
			}
		}
	}
	return nil
}

// resolveExecutionOrder applies the CLI/play/default precedence of D33: an
// explicit --execution-order outranks the play's own execution_order, which
// outranks the task default. It also rejects any value other than task or
// host, from either source, at load time.
func resolveExecutionOrder(flags *cli.Flags, play *Play) (engine.Strategy, error) {
	order := play.ExecutionOrder
	if flags.ExecutionOrderExplicit {
		order = flags.ExecutionOrder
	}
	switch order {
	case "", cli.ExecutionOrderTask:
		return engine.Lockstep, nil
	case cli.ExecutionOrderHost:
		return engine.Independent, nil
	default:
		return 0, &PlayValidationError{
			Name: play.Name,
			Err:  fmt.Errorf("invalid execution_order %q: must be %q or %q", order, cli.ExecutionOrderTask, cli.ExecutionOrderHost),
		}
	}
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
