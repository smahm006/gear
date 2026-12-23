package events

import (
	"reflect"
	"testing"
)

func TestTallyArithmetic(t *testing.T) {
	tally := NewTally()
	tally.Record("h1", VerdictOK)
	tally.Record("h1", VerdictChanged)
	tally.Record("h1", VerdictChanged)
	tally.Record("h1", VerdictFailed)
	tally.Record("h2", VerdictSkipped)

	want := map[string]HostCounts{
		"h1": {OK: 1, Changed: 2, Failed: 1, Skipped: 0},
		"h2": {OK: 0, Changed: 0, Failed: 0, Skipped: 1},
	}
	if got := tally.Counts(); !reflect.DeepEqual(got, want) {
		t.Errorf("Counts() = %#v, want %#v", got, want)
	}
}

// TestTallyCountsIgnoredFailuresAsFailed proves and.errors: ignore (D13)
// still counts toward the failed total - ignoring keeps a host in the
// play, it does not make the failure disappear from the summary.
func TestTallyCountsIgnoredFailuresAsFailed(t *testing.T) {
	tally := NewTally()
	tally.Handle(Envelope{Event: TaskFailed{Host: "h1", Ignored: true}})
	tally.Handle(Envelope{Event: TaskFailed{Host: "h1", Ignored: false}})

	want := map[string]HostCounts{"h1": {Failed: 2}}
	if got := tally.Counts(); !reflect.DeepEqual(got, want) {
		t.Errorf("Counts() = %#v, want %#v", got, want)
	}
}

func TestTallySummaryEvent(t *testing.T) {
	tally := NewTally()
	tally.Record("h1", VerdictOK)

	s := tally.Summary()
	want := Summary{Counts: map[string]HostCounts{"h1": {OK: 1}}}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("Summary() = %#v, want %#v", s, want)
	}
}

// TestTallyCountsPotentialDistinctFromSkippedAndChanged proves D6: a
// check-mode shell preview whose change could not be ruled out tallies
// under its own bucket, never conflated with an ordinary skip (ok nothing
// to notify) or a predicted change backed by query evidence.
func TestTallyCountsPotentialDistinctFromSkippedAndChanged(t *testing.T) {
	tally := NewTally()
	tally.Record("h1", VerdictSkipped)
	tally.Record("h1", VerdictPotential)
	tally.Record("h1", VerdictChanged)

	want := map[string]HostCounts{"h1": {Changed: 1, Skipped: 1, Potential: 1}}
	if got := tally.Counts(); !reflect.DeepEqual(got, want) {
		t.Errorf("Counts() = %#v, want %#v", got, want)
	}
}

// TestTaskCheckStatusOutcomeDistinguishesPotentialFromSkipped proves
// TaskCheckStatus.Outcome resolves a CheckWouldExecute preview to
// VerdictPotential only when Potential is set - an ordinary shell preview
// with nothing to notify still resolves to VerdictSkipped, exactly as
// before D6.
func TestTaskCheckStatusOutcomeDistinguishesPotentialFromSkipped(t *testing.T) {
	ordinary := TaskCheckStatus{Verdict: CheckWouldExecute}
	if got := ordinary.Outcome(); got != VerdictSkipped {
		t.Errorf("Outcome() = %v, want VerdictSkipped for an ordinary shell preview", got)
	}
	potential := TaskCheckStatus{Verdict: CheckWouldExecute, Potential: true}
	if got := potential.Outcome(); got != VerdictPotential {
		t.Errorf("Outcome() = %v, want VerdictPotential when the preview cannot rule out a change", got)
	}
}
