// Shell commands have no state to compare. Query renders the command for
// preview, and Execute runs it and reports its exit code as the default
// verdict - a universal report override (D12) can reclassify that verdict,
// but shell itself no longer decides whether a result counts as a failure.

package modules

import (
	"context"
	"errors"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/templar"
	"github.com/smahm006/gear/internal/yamlx"
)

// Shell runs a command unconditionally - it has no state to query, so
// Query always answers Execute. save is a task-level keyword (D1), not
// shell's own.
type Shell struct {
	Cmd string `yaml:"cmd"`
}

// NewShell builds a Shell module, rejecting an empty command up front
// (D20) rather than letting it reach Execute.
func NewShell(cmd string) (*Shell, error) {
	if cmd == "" {
		return nil, &MissingCmdError{}
	}
	return &Shell{Cmd: cmd}, nil
}

func (s *Shell) UnmarshalYAML(value *yamlx.Node) error {
	type rawShell Shell
	var fields rawShell
	if err := yamlx.Decode(value, &fields); err != nil {
		return err
	}
	shell, err := NewShell(fields.Cmd)
	if err != nil {
		return err
	}
	if err := validateTemplate("cmd", shell.Cmd); err != nil {
		return err
	}
	*s = *shell
	return nil
}

func (s *Shell) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	cmd, err := templar.Render(s.Cmd, vars)
	if err != nil {
		return nil, err
	}
	return &exchange.TaskRequest{Type: exchange.Execute, Changes: []string{cmd}}, nil
}

func (s *Shell) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "shell", Method: "Create"}
}

func (s *Shell) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "shell", Method: "Modify"}
}

func (s *Shell) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "shell", Method: "Remove"}
}

// Execute runs cmd and reports the shell default (D12): a nonzero exit
// fails, and any command that ran at all otherwise counts as changed. rc,
// out and err are always published so a report expression or a saved
// result can inspect them regardless of which verdict wins.
func (s *Shell) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	cmd, err := templar.Render(s.Cmd, vars)
	if err != nil {
		resp := exchange.NewTaskResponse()
		resp.Type = exchange.Failed
		resp.Error = err
		return resp, err
	}

	resp := conn.Execute(ctx, cmd)
	if resp.Error != nil {
		return resp, resp.Error
	}
	if resp.CommandResult == nil {
		return resp, errors.New("shell: missing command result")
	}
	if resp.Type != exchange.Failed {
		resp.Type = exchange.Executed
	}
	resp.Fields = map[string]interface{}{
		"rc":  resp.CommandResult.RC,
		"out": resp.CommandResult.Out,
		"err": resp.CommandResult.Err,
	}
	return resp, nil
}
