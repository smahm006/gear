package modules

import (
	"context"
	"errors"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/templatex"
	"github.com/smahm006/gear/internal/yamlx"
)

// Shell renders a command for preview and runs it only on dispatch.
type Shell struct {
	Cmd string `yaml:"cmd"`
}

// NewShell rejects empty commands.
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

func (s *Shell) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	cmd, err := templatex.Render(s.Cmd, vars)
	if err != nil {
		return exchange.QueryResult{}, err
	}
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution, Changes: []string{cmd}}), nil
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

// Execute reports nonzero exits as failures and successful commands as changes.
func (s *Shell) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	cmd, err := templatex.Render(s.Cmd, vars)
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
