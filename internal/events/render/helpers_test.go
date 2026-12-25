package render

import (
	"bufio"
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/events"
)

func parseLines(t *testing.T, buf *bytes.Buffer) []line {
	t.Helper()
	var lines []line
	scanner := bufio.NewScanner(buf)
	for scanner.Scan() {
		var l line
		if err := json.Unmarshal(scanner.Bytes(), &l); err != nil {
			t.Fatalf("Unmarshal(%q) error = %v", scanner.Text(), err)
		}
		lines = append(lines, l)
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("scanner error = %v", err)
	}
	return lines
}

func renderEvents(t *testing.T, verbosity int, evts ...events.Event) string {
	t.Helper()
	var buf bytes.Buffer
	p := NewPlain(&buf, &buf, verbosity)
	for _, e := range evts {
		p.Handle(events.Envelope{Time: time.Unix(0, 0), Event: e})
	}
	return buf.String()
}
