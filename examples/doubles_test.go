package examples_test

import "github.com/smahm006/gear/internal/events"

// exampleRun records what one run of the shipped playbook reported.
type exampleRun struct {
	messages      []string
	notifications []string
	counts        events.HostCounts
	runtime       map[string]any
	err           error
}

func (r *exampleRun) Handle(env events.Envelope) {
	switch e := env.Event.(type) {
	case events.TaskEcho:
		r.messages = append(r.messages, e.Message)
	case events.NotificationPreview:
		r.notifications = append(r.notifications, e.Name)
	}
}
