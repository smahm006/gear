package events

import "time"

// Envelope stamps an Event with the time it crossed the bus - the one piece
// of information no Event carries itself, needed for the JSON-lines sink's
// elapsed-time field.
type Envelope struct {
	Time  time.Time
	Event Event
}

// Sink receives every event broadcast on the bus, in publish order.
type Sink interface {
	Handle(Envelope)
}

// Bus is the one-directional channel described in D19. Producers publish;
// Run fans each event out to every subscribed Sink. A Bus has no method
// that lets a Sink push anything back.
type Bus struct {
	ch    chan Envelope
	sinks []Sink
}

// New returns a Bus ready to accept subscribers and publishes.
func New() *Bus {
	return &Bus{ch: make(chan Envelope, 64)}
}

// Subscribe registers a sink to receive every event from the next Publish
// onward. Call before Run starts draining; subscribing after Run has
// started races with delivery.
func (b *Bus) Subscribe(s Sink) {
	b.sinks = append(b.sinks, s)
}

// Publish stamps e with the current time and sends it onto the bus.
// Publish panics if called after Close, the same as sending on a closed
// channel - callers stop publishing before closing.
func (b *Bus) Publish(e Event) {
	b.ch <- Envelope{Time: time.Now(), Event: e}
}

// Close signals that no further events will be published. Run returns once
// every already-published event has drained.
func (b *Bus) Close() {
	close(b.ch)
}

// Run dispatches every event to every subscribed sink, in registration
// order, until Close. Run blocks until the bus is closed and drained, so
// callers typically start it in its own goroutine before the first
// Publish.
func (b *Bus) Run() {
	for env := range b.ch {
		b.dispatch(env)
	}
}

func (b *Bus) dispatch(env Envelope) {
	for _, s := range b.sinks {
		s.Handle(env)
	}
}

// RunWithSummary counts outcomes on the single consumer goroutine. The
// summary follows all buffered events, even when a play ends early.
func (b *Bus) RunWithSummary() {
	tally := NewTally()
	b.Subscribe(tally)
	b.Run()
	b.dispatch(Envelope{Time: time.Now(), Event: tally.Summary()})
}
