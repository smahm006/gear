// Local execution starts a fresh process for each command. It uses the
// same environment and sudo quoting as SSH so tasks can switch transports
// without changing their command strings.

package connection

import (
	"context"
	"os/exec"
	"os/user"
	"time"

	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/tasks/exchange"
)

// killGracePeriod bounds how long either transport waits for a killed
// command's output to close once its context is cancelled. Locally, without it,
// Wait blocks until a grandchild process that inherited the pipe (the
// shell's own children, not the command gear started directly) closes it
// itself - which a cancelled command has no reason to do promptly.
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

func (l *Local) Execute(ctx context.Context, command, sudo string) *exchange.TaskResponse {
	full, err := wrapCommand(command, l.Host.Environment, sudo)
	if err != nil {
		return failedResponse(command, "", "", err)
	}

	process := exec.CommandContext(ctx, "/usr/bin/env", "sh", "-c", full)
	process.WaitDelay = killGracePeriod
	stdout := newBoundedBuffer(captureLimit)
	stderr := newBoundedBuffer(captureLimit)
	process.Stdout = stdout
	process.Stderr = stderr

	runErr := process.Run()
	if runErr != nil && ctx.Err() != nil {
		runErr = ctx.Err()
	}
	return commandResponse(command, stdout.String(), stderr.String(), runErr)
}
