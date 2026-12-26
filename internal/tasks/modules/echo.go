package modules

import (
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/secrets"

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

// NeedsConnection reports that messages are local.
func (e *Echo) NeedsConnection() bool { return false }

// Evaluate renders the message.
func (e *Echo) Evaluate(r *templatex.Resolver, _ *secrets.Registry) (engine.Action, error) {
	message := r.String("msg", e.Msg)
	if err := r.Err(); err != nil {
		return nil, err
	}
	return &passiveAction{resp: &exchange.TaskResponse{Type: exchange.Validated, Message: message}}, nil
}
