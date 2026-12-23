// Fail rejects the originating host immediately with a diagnostic (D23).
// A bare !fail needs nothing but the tag itself; with.condition - already
// universal across every module - is the only guard it uses, so a
// maintenance-mode style check reads the same as any other task's skip.

package modules

import (
	"context"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/templar"
	"github.com/smahm006/gear/internal/yamlx"
)

const defaultFailMessage = "fail: explicit failure"

// Fail carries an optional templated Msg rendered in place of the
// default message (D23).
type Fail struct {
	Msg string
}

func (f *Fail) UnmarshalYAML(value *yamlx.Node) error {
	var fields struct {
		Msg string `yaml:"msg"`
	}
	if err := yamlx.Decode(value, &fields); err != nil {
		return err
	}
	if err := validateTemplate("msg", fields.Msg); err != nil {
		return err
	}
	f.Msg = fields.Msg
	return nil
}

// Passive reports that fail never touches a managed remote host (D2): it
// only ever reports a failure against the variables it is already
// handed.
func (f *Fail) Passive() bool { return true }

// Query always answers Execute: fail has no state to compare, the same
// reason shell's Query does (D20).
func (f *Fail) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (*exchange.TaskRequest, error) {
	return &exchange.TaskRequest{Type: exchange.Execute}, nil
}

func (f *Fail) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "fail", Method: "Create"}
}

func (f *Fail) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "fail", Method: "Modify"}
}

func (f *Fail) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "fail", Method: "Remove"}
}

// Execute always reports Failed with Disposition left at its zero value
// (Drop) - the engine stamps and.errors' actual policy over it (D13), so
// a bare !fail withdraws the host by default while and.errors: ignore or
// abort still apply exactly as they would to any other failed task.
func (f *Fail) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	message := defaultFailMessage
	if f.Msg != "" {
		rendered, err := templar.Render(f.Msg, vars)
		if err != nil {
			return nil, err
		}
		message = rendered
	}
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Failed
	resp.Message = message
	return resp, nil
}
