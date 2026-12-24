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

const defaultExitCode = 1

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
	Execute(ctx context.Context, command string) *exchange.TaskResponse
}

// TaskConnection binds the user once for all queries, actions and retries.
type TaskConnection struct {
	transport Transport
	sudo      string
}

// NewTaskConnection leaves the cached transport available to other tasks.
func NewTaskConnection(transport Transport, sudo string) *TaskConnection {
	return &TaskConnection{transport: transport, sudo: sudo}
}

func (c *TaskConnection) Execute(ctx context.Context, command string) *exchange.TaskResponse {
	return c.transport.Execute(ctx, command, c.sudo)
}

// Transport owns the host connection across tasks and plays.
type Transport interface {
	Connect(ctx context.Context) error
	Close(ctx context.Context) error
	WhoAmI(ctx context.Context) (string, error)
	Execute(ctx context.Context, command, sudo string) *exchange.TaskResponse
}

// failedResponse builds a Failed TaskResponse that keeps whatever output was
// captured before the failure - the opposite of discarding stdout exactly
// when it is most needed.
func failedResponse(command, stdout, stderr string, err error) *exchange.TaskResponse {
	if stderr != "" {
		stderr += "\n"
	}
	stderr += err.Error()
	return &exchange.TaskResponse{
		Type:  exchange.Failed,
		Error: err,
		CommandResult: &exchange.CommandResult{
			Cmd: command,
			Out: stdout,
			Err: stderr,
			RC:  defaultExitCode,
		},
	}
}

// commandResponse preserves both streams on nonzero exits. Only transport
// failures lack a process exit code.
func commandResponse(command, stdout, stderr string, err error) *exchange.TaskResponse {
	result := &exchange.CommandResult{Cmd: command, Out: stdout, Err: stderr}
	var local *exec.ExitError
	var remote *ssh.ExitError
	switch {
	case err == nil:
	case errors.As(err, &local):
		result.RC = local.ExitCode()
	case errors.As(err, &remote):
		result.RC = remote.ExitStatus()
	default:
		return failedResponse(command, stdout, stderr, err)
	}
	resp := &exchange.TaskResponse{CommandResult: result}
	if result.RC != 0 {
		resp.Type = exchange.Failed
	}
	return resp
}
