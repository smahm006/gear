// Local execution starts a fresh process for each command. It uses the
// same environment and sudo quoting as SSH so tasks can switch transports
// without changing their command strings.

package connection

import (
	"context"
	"os/exec"
	"os/user"
	"time"

	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/inventory"
)

// killGracePeriod limits how long inherited output pipes can delay cancellation
// after the shell exits.
const killGracePeriod = 2 * time.Second

// Local runs commands on the machine gear itself runs on,
// without touching any network.
type Local struct {
	Host *inventory.Host
}

func NewLocal(host *inventory.Host) *Local {
	return &Local{Host: host}
}

func (l *Local) Connect(ctx context.Context) error {
	return nil
}

func (l *Local) Close(ctx context.Context) error {
	return nil
}

func (l *Local) WhoAmI(ctx context.Context) (string, error) {
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	return u.Username, nil
}

func (l *Local) Execute(ctx context.Context, command, sudo string, capture Capture) *exchange.TaskResponse {
	full, err := wrapCommand(command, l.Host.Environment, sudo)
	if err != nil {
		return notStarted(command, err)
	}

	process := exec.CommandContext(ctx, "/usr/bin/env", "sh", "-c", full)
	process.WaitDelay = killGracePeriod
	stdout, stderr := capture.buffers()
	process.Stdout = stdout
	process.Stderr = stderr

	runErr := process.Run()
	if runErr != nil && ctx.Err() != nil {
		runErr = ctx.Err()
	}
	resp := commandResponse(commandResult(command, capture, stdout, stderr), runErr)
	// Cancellation or a child holding the pipes can fail a command whose shell
	// had already exited.
	if state := process.ProcessState; state != nil && state.Exited() {
		resp.CommandResult.RC = state.ExitCode()
	}
	return resp
}
