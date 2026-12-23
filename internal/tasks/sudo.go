package tasks

import (
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/tasks/modules"
)

// resolveSudo checks task, enclosing blocks, play, target inventory and CLI
// settings in order.
func resolveSudo(cliSudo string, playSudo modules.SudoSetting, with *modules.With, sc *scope, host *inventory.Host) string {
	if with != nil {
		if user, set := with.Sudo.Resolved(); set {
			return user
		}
	}
	if user, set := sc.effectiveSudo(); set {
		return user
	}
	if user, set := playSudo.Resolved(); set {
		return user
	}
	if user, set := resolveInventorySudo(host); set {
		return user
	}
	return cliSudo
}

// resolveInventorySudo distinguishes an omitted host setting from explicit false.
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
