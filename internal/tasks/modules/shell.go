// Shell commands have no state to compare. Query renders the command for
// preview, and Execute evaluates failure and change conditions against
// the actual exit code and output.

package modules

import (
	"cmp"
	"context"
	"fmt"
	"maps"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/templar"
	"github.com/smahm006/gear/internal/yamlx"
)

// defaultFailedWhen and defaultChangedWhen are the conditions shell runs
// against rc/out when failed_when/changed_when are not set: a command
// that exits non-zero failed, and any command that ran at all counts as
// changed.
const (
	defaultFailedWhen  = "ne .rc 0"
	defaultChangedWhen = "true"
)

// Shell runs a command unconditionally - it has no state to query,
// so Query always answers Execute. failed_when and changed_when are
// whitelisted conditions (M0-06) evaluated against rc and out; save
// writes the result into that host's own variable map under save's name.
type Shell struct {
	Cmd         string `yaml:"cmd"`
	Save        string `yaml:"save"`
	FailedWhen  string `yaml:"failed_when"`
	ChangedWhen string `yaml:"changed_when"`

	failedWhen  *templar.Condition
	changedWhen *templar.Condition
}

// NewShell builds a Shell module with failedWhen/changedWhen parsed
// and whitelist-validated up front (D12), so a malformed condition fails
// at load time rather than on whichever host happens to run it first. An
// empty failedWhen or changedWhen falls back to the shell defaults.
func NewShell(cmd, save, failedWhen, changedWhen string) (*Shell, error) {
	if cmd == "" {
		return nil, &MissingCmdError{}
	}

	failedCond, err := templar.ParseCondition(cmp.Or(failedWhen, defaultFailedWhen))
	if err != nil {
		return nil, err
	}

	changedCond, err := templar.ParseCondition(cmp.Or(changedWhen, defaultChangedWhen))
	if err != nil {
		return nil, err
	}

	return &Shell{
		Cmd:         cmd,
		Save:        save,
		FailedWhen:  failedWhen,
		ChangedWhen: changedWhen,
		failedWhen:  failedCond,
		changedWhen: changedCond,
	}, nil
}

func (s *Shell) UnmarshalYAML(value *yamlx.Node) error {
	type rawShell Shell
	var fields rawShell
	if err := yamlx.Decode(value, &fields); err != nil {
		return err
	}
	shell, err := NewShell(fields.Cmd, fields.Save, fields.FailedWhen, fields.ChangedWhen)
	if err != nil {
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

func (s *Shell) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	cmd, err := templar.Render(s.Cmd, vars)
	if err != nil {
		resp := exchange.NewTaskResponse()
		resp.Type = exchange.Failed
		resp.Error = err
		return resp, err
	}

	resp := conn.Execute(ctx, cmd)
	condVars := shellConditionVars(vars, resp.CommandResult)

	failed, err := s.failedWhen.Eval(condVars)
	if err != nil {
		resp.Error = err
		resp.Type = exchange.Failed
		return resp, err
	}
	if failed {
		resp.Type = exchange.Failed
		resp.Message = fmt.Sprintf("failed_when matched (rc=%d)", resp.CommandResult.RC)
	} else {
		changed, err := s.changedWhen.Eval(condVars)
		if err != nil {
			resp.Error = err
			resp.Type = exchange.Failed
			return resp, err
		}
		resp.Type = exchange.Validated
		if changed {
			resp.Type = exchange.Executed
		}
	}

	if s.Save != "" {
		resp.Save = map[string]interface{}{
			s.Save: map[string]interface{}{"rc": resp.CommandResult.RC, "out": resp.CommandResult.Out},
		}
	}
	return resp, nil
}

// shellConditionVars layers rc and out, straight from result, over a copy
// of vars - a copy so evaluating failed_when/changed_when never mutates
// the map callers share with the rest of this host's task.
func shellConditionVars(vars map[string]interface{}, result *exchange.CommandResult) map[string]interface{} {
	merged := make(map[string]interface{}, len(vars)+2)
	maps.Copy(merged, vars)
	merged["rc"] = result.RC
	merged["out"] = result.Out
	return merged
}
