package tasks

import "github.com/smahm006/gear/internal/tasks/modules"

// resolveSudo resolves sudo's effective value for one task: task beats
// play beats CLI (D27). Templates also see this value as gear_sudo.
func resolveSudo(cliSudo, playSudo string, with *modules.With) string {
	if with != nil && with.Sudo != "" {
		return with.Sudo
	}
	if playSudo != "" {
		return playSudo
	}
	return cliSudo
}
