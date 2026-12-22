package tasks

import (
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/tasks/modules"
)

// resolveSudo resolves one attempt's effective sudo user (D11): the first
// explicit task or play value, else host's inventory gear_sudo, else
// cliSudo. host is the attempt's actual execution target - the delegate
// named by with.delegate_to, when one applies, rather than the
// originating host - so a delegated task falls back to the delegate's own
// inventory setting instead of its origin's. Block inheritance sits
// between task and play in D11's order; nothing here walks block scope
// yet (TICKET-026).
func resolveSudo(cliSudo string, playSudo modules.SudoSetting, with *modules.With, host *inventory.Host) string {
	if with != nil {
		if user, set := with.Sudo.Resolved(); set {
			return user
		}
	}
	if user, set := playSudo.Resolved(); set {
		return user
	}
	if user, set := resolveInventorySudo(host); set {
		return user
	}
	return cliSudo
}

// resolveInventorySudo reads host's gear_sudo var (D11): unset reports
// set=false, boolean false (validated at inventory load time) disables
// with an empty user, and anything else is the string username that load
// validation already confirmed it to be.
func resolveInventorySudo(host *inventory.Host) (user string, set bool) {
	if host == nil {
		return "", false
	}
	value, ok := host.Var("gear_sudo")
	if !ok {
		return "", false
	}
	if s, ok := value.(string); ok {
		return s, true
	}
	return "", true
}
