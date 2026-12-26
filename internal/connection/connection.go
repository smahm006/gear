// Package connection runs commands over SSH or locally using caller-supplied
// settings.
package connection

import (
	"context"
	"errors"
	"os/exec"

	"github.com/smahm006/gear/internal/commands"
	"github.com/smahm006/gear/internal/exchange"
	"golang.org/x/crypto/ssh"
)

// noExitStatus is the RC of a command whose process status is unknown.
const noExitStatus = -1

// Apply the environment inside sudo so it reaches the target process.
func wrapCommand(command string, env map[string]string, sudo string) (string, error) {
	full, err := commands.WithShellEnv(command, env)
	if err != nil {
		return "", err
	}
	if sudo == "" {
		return full, nil
	}
	return commands.WithSudo(full, sudo)
}

// Connection is the command channel a module receives for one task.
type Connection interface {
	Execute(ctx context.Context, command string, capture Capture) *exchange.TaskResponse
}

// executor is the part of a Transport that runs commands.
type executor interface {
	Execute(ctx context.Context, command, sudo string, capture Capture) *exchange.TaskResponse
}

// TaskConnection binds the user once for all queries, actions and retries.
type TaskConnection struct {
	transport executor
	sudo      string
}

// NewTaskConnection leaves the cached transport available to other tasks.
func NewTaskConnection(transport executor, sudo string) *TaskConnection {
	return &TaskConnection{transport: transport, sudo: sudo}
}

func (c *TaskConnection) Execute(ctx context.Context, command string, capture Capture) *exchange.TaskResponse {
	return c.transport.Execute(ctx, command, c.sudo, capture)
}

// Transport owns the host connection across tasks and plays.
type Transport interface {
	Connect(ctx context.Context) error
	Close(ctx context.Context) error
	WhoAmI(ctx context.Context) (string, error)
	Execute(ctx context.Context, command, sudo string, capture Capture) *exchange.TaskResponse
}

// commandResult snapshots both streams. The status stays unknown until the
// caller learns it.
func commandResult(command string, capture Capture, stdout, stderr *captureBuffer) *exchange.CommandResult {
	result := &exchange.CommandResult{Cmd: command, RC: noExitStatus, OutOmitted: capture.Mode == CaptureDiscard}
	result.Out, result.OutDiscarded = stdout.snapshot()
	result.Err, result.ErrDiscarded = stderr.snapshot()
	return result
}

// failedResponse reports a command that could not be run or followed to its
// end. The cause stays in Error so that Err holds only what the command wrote.
func failedResponse(result *exchange.CommandResult, err error) *exchange.TaskResponse {
	return &exchange.TaskResponse{Type: exchange.Failed, Error: err, CommandResult: result}
}

// commandResponse records the exit status. Only transport failures lack one.
func commandResponse(result *exchange.CommandResult, err error) *exchange.TaskResponse {
	var local *exec.ExitError
	var remote *ssh.ExitError
	switch {
	case err == nil:
		result.RC = 0
	case errors.As(err, &local):
		result.RC = local.ExitCode()
	case errors.As(err, &remote):
		result.RC = remote.ExitStatus()
	default:
		return failedResponse(result, err)
	}
	resp := &exchange.TaskResponse{CommandResult: result}
	if result.RC != 0 {
		resp.Type = exchange.Failed
	}
	return resp
}

// notStarted reports a command that failed before it could produce anything.
func notStarted(command string, err error) *exchange.TaskResponse {
	return failedResponse(&exchange.CommandResult{Cmd: command, RC: noExitStatus}, err)
}
