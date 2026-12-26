package events

import (
	"reflect"
	"testing"

	"github.com/smahm006/gear/internal/secrets"
)

func TestBus(t *testing.T) {
	t.Run("every sink receives the same order", func(t *testing.T) {
		bus := New(secrets.NewRegistry())
		a := &sinkSpy{}
		b := &sinkSpy{}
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
	})
}

func TestRunWithSummary(t *testing.T) {
	t.Run("drains and counts every outcome", func(t *testing.T) {
		bus := New(secrets.NewRegistry())
		sink := &sinkSpy{}
		bus.Subscribe(sink)
		outcomes := []Event{
			// Host a: ok 1, changed 2, failed 3, skipped 4, potential 5.
			TaskCheckStatus{Host: "a", Verdict: CheckMatched},
			TaskCheckStatus{Host: "a", Verdict: CheckNeedsCreation},
			TaskStatus{Host: "a", Verdict: VerdictChanged},
			TaskFailed{Host: "a", Ignored: true},
			TaskFailed{Host: "a"},
			TaskStatus{Host: "a", Verdict: VerdictFailed},
			TaskCheckStatus{Host: "a", Verdict: CheckWouldExecute},
			TaskStatus{Host: "a", Verdict: VerdictSkipped},
			TaskStatus{Host: "a", Verdict: VerdictSkipped},
			TaskStatus{Host: "a", Verdict: VerdictSkipped},
			TaskCheckStatus{Host: "a", Verdict: CheckWouldExecute, Potential: true},
			TaskStatus{Host: "a", Verdict: VerdictPotential},
			TaskStatus{Host: "a", Verdict: VerdictPotential},
			TaskStatus{Host: "a", Verdict: VerdictPotential},
			TaskStatus{Host: "a", Verdict: VerdictPotential},
			// Host b: ok 5, changed 4, failed 1, skipped 3, potential 2.
			HostConnectFailed{Host: "b"},
			TaskStatus{Host: "b", Verdict: VerdictOK},
			TaskStatus{Host: "b", Verdict: VerdictOK},
			TaskStatus{Host: "b", Verdict: VerdictOK},
			TaskStatus{Host: "b", Verdict: VerdictOK},
			TaskStatus{Host: "b", Verdict: VerdictOK},
			TaskStatus{Host: "b", Verdict: VerdictChanged},
			TaskStatus{Host: "b", Verdict: VerdictChanged},
			TaskStatus{Host: "b", Verdict: VerdictChanged},
			TaskStatus{Host: "b", Verdict: VerdictChanged},
			TaskStatus{Host: "b", Verdict: VerdictSkipped},
			TaskStatus{Host: "b", Verdict: VerdictSkipped},
			TaskStatus{Host: "b", Verdict: VerdictSkipped},
			TaskStatus{Host: "b", Verdict: VerdictPotential},
			TaskStatus{Host: "b", Verdict: VerdictPotential},
		}
		for _, e := range outcomes {
			bus.Publish(e)
		}
		bus.Close()

		bus.RunWithSummary()

		if len(sink.events) != len(outcomes)+1 {
			t.Fatalf("sink got %d events, want %d outcomes and a summary", len(sink.events), len(outcomes))
		}
		summary, ok := sink.events[len(outcomes)].(Summary)
		if !ok {
			t.Fatalf("last event = %#v, want a Summary", sink.events[len(outcomes)])
		}
		want := map[string]HostCounts{
			"a": {OK: 1, Changed: 2, Failed: 3, Skipped: 4, Potential: 5},
			"b": {OK: 5, Changed: 4, Failed: 1, Skipped: 3, Potential: 2},
		}
		if len(summary.Counts) != len(want) {
			t.Errorf("summary hosts = %v, want %v", summary.Counts, want)
		}
		for host, counts := range want {
			if got := summary.Counts[host]; got != counts {
				t.Errorf("host %s counts = %+v, want %+v", host, got, counts)
			}
		}
	})
}
