package events

type sinkSpy struct {
	events []Event
}

func (s *sinkSpy) Handle(env Envelope) {
	s.events = append(s.events, env.Event)
}
