package modules

import (
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/secrets"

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

// NeedsConnection reports that explicit failures are local.
func (f *Fail) NeedsConnection() bool { return false }

// Evaluate renders the failure message. The engine applies the error policy.
func (f *Fail) Evaluate(r *templatex.Resolver, _ *secrets.Registry) (engine.Action, error) {
	message := defaultFailMessage
	if f.Msg != "" {
		message = r.String("msg", f.Msg)
	}
	if err := r.Err(); err != nil {
		return nil, err
	}
	return &passiveAction{resp: &exchange.TaskResponse{Type: exchange.Failed, Message: message}}, nil
}
