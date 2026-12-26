package modules

import (
	"context"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/templatex"
	"github.com/smahm006/gear/internal/yamlx"
)

const defaultFailMessage = "fail: explicit failure"

// Fail reports a task failure with an optional templated message.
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

// Passive allows local failure checks during check mode.
func (f *Fail) Passive() bool { return true }

// Query requests evaluation on every run.
func (f *Fail) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution}), nil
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

// Execute reports failure and leaves the error policy to the engine.
func (f *Fail) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	message := defaultFailMessage
	if f.Msg != "" {
		rendered, err := templatex.Render(f.Msg, vars)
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
