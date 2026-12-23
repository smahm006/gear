package connection

import (
	"fmt"
	"sync"
)

// captureLimit is the number of bytes of a command's stdout or stderr gear
// keeps in memory. A command producing an unbounded amount of output must
// not be able to exhaust memory; bytes past the limit are counted, not
// kept, and the count is reported in the captured text.
const captureLimit = 64 * 1024

// boundedBuffer is an io.Writer that keeps at most limit bytes and counts
// the rest. It is safe to read while an abandoned command still writes.
type boundedBuffer struct {
	mu        sync.Mutex
	limit     int
	data      []byte
	truncated int
}

func newBoundedBuffer(limit int) *boundedBuffer {
	return &boundedBuffer{limit: limit}
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	kept := min(len(p), max(0, b.limit-len(b.data)))
	b.data = append(b.data, p[:kept]...)
	b.truncated += len(p) - kept
	return len(p), nil
}

// String returns the captured text, with a trailing note naming how many
// bytes were dropped if the buffer filled.
func (b *boundedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.truncated == 0 {
		return string(b.data)
	}
	return string(b.data) + fmt.Sprintf("\n... [truncated %d bytes]", b.truncated)
}
