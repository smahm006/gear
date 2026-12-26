package modules

import (
	"context"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/templatex"
	"github.com/smahm006/gear/internal/yamlx"
)

// Echo displays a rendered message at every verbosity.
type Echo struct {
	Msg string
}

// MissingMsgError reports a missing echo message.
type MissingMsgError struct{}

func (e *MissingMsgError) Error() string { return "echo: msg is required" }

func (e *Echo) UnmarshalYAML(value *yamlx.Node) error {
	var fields struct {
		Msg string `yaml:"msg"`
	}
	if err := yamlx.Decode(value, &fields); err != nil {
		return err
	}
	if fields.Msg == "" {
		return &MissingMsgError{}
	}
	if err := validateTemplate("msg", fields.Msg); err != nil {
		return err
	}
	e.Msg = fields.Msg
	return nil
}

// Passive allows local messages during check mode.
func (e *Echo) Passive() bool { return true }

// Query requests presentation on every run.
func (e *Echo) Query(ctx context.Context, conn connection.Connection, vars map[string]interface{}) (exchange.QueryResult, error) {
	return exchange.NewQueryVerdict(&exchange.TaskRequest{Type: exchange.NeedsExecution}), nil
}

func (e *Echo) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "echo", Method: "Create"}
}

func (e *Echo) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "echo", Method: "Modify"}
}

func (e *Echo) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return nil, &UnsupportedVerdictError{Module: "echo", Method: "Remove"}
}

// Execute renders the message without changing host state.
func (e *Echo) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	message, err := templatex.Render(e.Msg, vars)
	if err != nil {
		return nil, err
	}
	resp := exchange.NewTaskResponse()
	resp.Type = exchange.Validated
	resp.Message = message
	return resp, nil
}
