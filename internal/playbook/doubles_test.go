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
