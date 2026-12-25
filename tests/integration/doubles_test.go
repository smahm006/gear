//go:build integration

package integration_test

import (
	"github.com/smahm006/gear/internal/events"
)

type transcript struct {
	all     []events.Envelope
	results []events.TaskStatus
	summary events.Summary
}

func (r *transcript) Handle(env events.Envelope) {
	r.all = append(r.all, env)
	switch e := env.Event.(type) {
	case events.TaskStatus:
		r.results = append(r.results, e)
	case events.Summary:
		r.summary = e
	}
}
