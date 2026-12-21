package events

import (
	"reflect"
	"testing"
)

type fakeSink struct {
	events []Event
}

func (f *fakeSink) Handle(env Envelope) {
	f.events = append(f.events, env.Event)
}

func TestBusDeliversIdenticalEventsToEverySink(t *testing.T) {
	bus := New()
	a := &fakeSink{}
	b := &fakeSink{}
	bus.Subscribe(a)
	bus.Subscribe(b)

	sequence := []Event{
		PlaybookStart{Playbook: "site.yml"},
		PlayStart{Play: "web"},
		TaskBanner{Task: "install nginx"},
		TaskStatus{Host: "h1", Task: "install nginx", Verdict: VerdictChanged},
		Summary{Counts: map[string]HostCounts{"h1": {Changed: 1}}},
	}
	for _, e := range sequence {
		bus.Publish(e)
	}
	bus.Close()
	bus.Run()

	if !reflect.DeepEqual(a.events, sequence) {
		t.Errorf("sink a got %#v, want %#v", a.events, sequence)
	}
	if !reflect.DeepEqual(b.events, sequence) {
		t.Errorf("sink b got %#v, want %#v", b.events, sequence)
	}
}

func TestBusPreservesPublishOrder(t *testing.T) {
	bus := New()
	s := &fakeSink{}
	bus.Subscribe(s)

	for i := 0; i < 20; i++ {
		bus.Publish(TaskStatus{Host: "h", Verdict: Verdict(i % 4)})
	}
	bus.Close()
	bus.Run()

	if len(s.events) != 20 {
		t.Fatalf("got %d events, want 20", len(s.events))
	}
	for i, e := range s.events {
		ts := e.(TaskStatus)
		if ts.Verdict != Verdict(i%4) {
			t.Errorf("event %d: verdict = %v, want %v", i, ts.Verdict, Verdict(i%4))
		}
	}
}

func TestRunWithSummaryDrainsAllOutcomes(t *testing.T) {
	b := New()
	sink := &fakeSink{}
	b.Subscribe(sink)
	b.Publish(TaskCheckStatus{Host: "a", Verdict: CheckMatched})
	b.Publish(TaskCheckStatus{Host: "a", Verdict: CheckNeedsCreation})
	b.Publish(TaskStatus{Host: "a", Verdict: VerdictSkipped})
	b.Publish(TaskFailed{Host: "a"})
	b.Publish(HostConnectFailed{Host: "b"})
	b.Close()
	b.RunWithSummary()
	want := Summary{Counts: map[string]HostCounts{"a": {OK: 1, Changed: 1, Skipped: 1, Failed: 1}, "b": {Failed: 1}}}
	if len(sink.events) != 6 || !reflect.DeepEqual(sink.events[5], want) {
		t.Errorf("events = %v, want five outcomes followed by %v", sink.events, want)
	}
}
