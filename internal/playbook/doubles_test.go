package playbook

import "github.com/smahm006/gear/internal/events"

// collectSink is a spy that keeps delivered events. Read it after Stop.
type collectSink struct{ events []events.Event }

func (s *collectSink) Handle(env events.Envelope) { s.events = append(s.events, env.Event) }

func (s *collectSink) echoMessages() []string {
	var out []string
	for _, e := range s.events {
		if echo, ok := e.(events.TaskEcho); ok {
			out = append(out, echo.Message)
		}
	}
	return out
}

// transcript is a spy that sorts delivered events by kind. Read it after Stop.
type transcript struct {
	results  []events.TaskStatus
	checks   []events.TaskCheckStatus
	echoes   []events.TaskEcho
	summary  events.Summary
	failures []events.Event
}

func (r *transcript) Handle(env events.Envelope) {
	switch e := env.Event.(type) {
	case events.TaskStatus:
		r.results = append(r.results, e)
	case events.TaskCheckStatus:
		r.checks = append(r.checks, e)
	case events.TaskEcho:
		r.echoes = append(r.echoes, e)
	case events.Summary:
		r.summary = e
	case events.TaskFailed, events.HostConnectFailed:
		r.failures = append(r.failures, e)
	}
}
