package connection

import (
	"strings"
	"sync"
	"testing"

	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/inventory"
)

func TestCaptureBuffer(t *testing.T) {
	for _, tc := range []struct {
		name      string
		limit     int
		want      string
		discarded int
	}{
		{name: "exact limit", limit: 10, want: "helloworld"},
		{name: "crosses the limit", limit: 5, want: "hello", discarded: 5},
		{name: "retains nothing", limit: 0, discarded: 10},
		{name: "unlimited", limit: -1, want: "helloworld"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newCaptureBuffer(tc.limit)

			for _, chunk := range []string{"he", "llowor", "ld"} {
				n, err := b.Write([]byte(chunk))
				if err != nil || n != len(chunk) {
					t.Fatalf("Write(%q) = (%d, %v), want (%d, nil) - a Writer must report it accepted every byte", chunk, n, err, len(chunk))
				}
			}

			if got, discarded := b.snapshot(); got != tc.want || discarded != tc.discarded {
				t.Errorf("snapshot() = %q, %d, want %q, %d", got, discarded, tc.want, tc.discarded)
			}
		})
	}

	t.Run("snapshot during writes", func(t *testing.T) {
		b := newCaptureBuffer(500)
		var wg sync.WaitGroup
		wg.Go(func() {
			for range 1000 {
				b.Write([]byte("a"))
			}
		})

		for range 100 {
			got, discarded := b.snapshot()
			if got != strings.Repeat("a", len(got)) || (discarded > 0 && len(got) != 500) {
				t.Errorf("snapshot() = %d bytes, %d discarded, want one consistent pair", len(got), discarded)
			}
		}
		wg.Wait()
	})
}

func TestCapturePolicy(t *testing.T) {
	const size = 3 << 20
	const command = "head -c 3145728 /dev/zero | tr '\\0' o; head -c 70000 /dev/zero | tr '\\0' e >&2"
	for _, tc := range []struct {
		name    string
		capture Capture
		kept    int
	}{
		{name: "complete", capture: Capture{Mode: CaptureComplete}, kept: size},
		{name: "default bound", capture: Capture{}, kept: DefaultCaptureLimit},
		{name: "explicit bound", capture: Capture{Limit: 100000}, kept: 100000},
		{name: "discard", capture: Capture{Mode: CaptureDiscard}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := NewLocal(inventory.NewHost("localhost"))

			resp := conn.Execute(t.Context(), command, "", tc.capture)

			got := resp.CommandResult
			if resp.Type == exchange.Failed || resp.Error != nil || got.RC != 0 {
				t.Fatalf("response = %v, rc %d, error %v, want success despite discarded bytes", resp.Type, got.RC, resp.Error)
			}
			if got.Out != strings.Repeat("o", tc.kept) || got.OutDiscarded != size-tc.kept {
				t.Errorf("stdout = %d bytes, %d discarded, want %d and %d", len(got.Out), got.OutDiscarded, tc.kept, size-tc.kept)
			}
			if got.Err != strings.Repeat("e", DefaultCaptureLimit) || got.ErrDiscarded != 4464 {
				t.Errorf("stderr = %d bytes, %d discarded, want %d and 4464", len(got.Err), got.ErrDiscarded, DefaultCaptureLimit)
			}
			if want := tc.capture.Mode == CaptureDiscard; got.OutOmitted != want {
				t.Errorf("OutOmitted = %t, want %t", got.OutOmitted, want)
			}
		})
	}
}
