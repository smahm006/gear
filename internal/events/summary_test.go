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

func TestTallySummaryEvent(t *testing.T) {
	tally := NewTally()
	tally.Record("h1", VerdictOK)

	s := tally.Summary()
	want := Summary{Counts: map[string]HostCounts{"h1": {OK: 1}}}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("Summary() = %#v, want %#v", s, want)
	}
}
