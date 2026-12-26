package modules

import (
	"context"
	"errors"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/secrets"
	"github.com/smahm006/gear/internal/templatex"
	"github.com/smahm006/gear/internal/yamlx"
)

// Shell renders a command for preview and runs it only on dispatch.
type Shell struct {
	Cmd string `yaml:"cmd"`
	// capture is the task's stdout policy. The zero value is bounded.
	capture connection.Capture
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

// WithCapture returns a copy that retains stdout as capture says. The receiver
// is shared between hosts and notifiers, so it is left unchanged.
func (s *Shell) WithCapture(capture connection.Capture) *Shell {
	configured := *s
	configured.capture = capture
	return &configured
}

// NeedsConnection reports that commands run on the target.
func (s *Shell) NeedsConnection() bool { return true }

// Evaluate renders the command once, for both the preview and the execution.
func (s *Shell) Evaluate(r *templatex.Resolver, _ *secrets.Registry) (engine.Action, error) {
	action := &shellAction{cmd: r.String("cmd", s.Cmd), capture: s.capture}
	if err := r.Err(); err != nil {
		return nil, err
	}
	return action, nil
}

type shellAction struct {
	engine.BaseAction
	cmd     string
	capture connection.Capture
}

func (a *shellAction) Query(context.Context, connection.Connection) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution, Changes: []string{a.cmd}}), nil
}

// Execute reports nonzero exits as failures and successful commands as changes.
func (a *shellAction) Execute(ctx context.Context, conn connection.Connection) (*exchange.TaskResponse, error) {
	resp := conn.Execute(ctx, a.cmd, a.capture)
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
