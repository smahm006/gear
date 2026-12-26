package events

import (
	"time"

	"github.com/smahm006/gear/internal/secrets"
)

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

// Bus delivers published events to all subscribed sinks.
type Bus struct {
	ch      chan delivery
	sinks   []Sink
	secrets *secrets.Registry
}

// delivery pairs a masked envelope with the unmasked host it counts against,
// which no sink receives.
type delivery struct {
	env  Envelope
	host string
}

// New returns a Bus that masks the values in registry, ready to accept
// subscribers and publishes.
func New(registry *secrets.Registry) *Bus {
	return &Bus{ch: make(chan delivery, 64), secrets: registry}
}

// Subscribe registers a sink to receive every event from the next Publish
// onward. Call before Run starts draining; subscribing after Run has
// started races with delivery.
func (b *Bus) Subscribe(s Sink) {
	b.sinks = append(b.sinks, s)
}

// Publish masks e, stamps it with the current time and sends it onto the bus.
// Publish panics if called after Close, the same as sending on a closed
// channel - callers stop publishing before closing.
func (b *Bus) Publish(e Event) {
	b.ch <- delivery{env: Envelope{Time: time.Now(), Event: b.sanitize(e)}, host: eventHost(e)}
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
	for d := range b.ch {
		b.dispatch(d.env)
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
	for d := range b.ch {
		b.dispatch(d.env)
		tally.count(d.env.Event, d.host)
	}
	b.dispatch(Envelope{Time: time.Now(), Event: b.sanitize(tally.Summary())})
}

// eventHost names the host of a task-scoped event that can affect totals.
func eventHost(e Event) string {
	switch v := e.(type) {
	case TaskCheckStatus:
		return v.Host
	case TaskStatus:
		return v.Host
	case TaskFailed:
		return v.Host
	case TaskEcho:
		return v.Host
	case TaskDebug:
		return v.Host
	case HostConnectFailed:
		return v.Host
	default:
		return ""
	}
}
