package connection

import "sync"

// DefaultCaptureLimit is the number of bytes a bounded stream retains unless
// the caller asks for another limit. Stderr is always bounded to it.
const DefaultCaptureLimit = 64 * 1024

// CaptureMode says how much of a command's stdout the caller needs.
type CaptureMode int

const (
	// CaptureBounded retains a prefix of stdout.
	CaptureBounded CaptureMode = iota
	// CaptureComplete retains all of stdout, for output that will be parsed.
	CaptureComplete
	// CaptureDiscard reads stdout and retains none of it.
	CaptureDiscard
)

// Capture is the stdout policy for one command. Both streams are always read to
// the end. The zero value is bounded at DefaultCaptureLimit.
type Capture struct {
	Mode CaptureMode
	// Limit applies to CaptureBounded. Zero selects DefaultCaptureLimit.
	Limit int
}

// buffers returns the stdout and stderr writers for one command.
func (c Capture) buffers() (stdout, stderr *captureBuffer) {
	limit := c.Limit
	switch {
	case c.Mode == CaptureComplete:
		limit = -1
	case c.Mode == CaptureDiscard:
		limit = 0
	case limit == 0:
		limit = DefaultCaptureLimit
	}
	return newCaptureBuffer(limit), newCaptureBuffer(DefaultCaptureLimit)
}

// captureBuffer is an io.Writer that keeps at most limit bytes and counts the
// rest. A negative limit keeps everything. It is safe to read while an
// abandoned command still writes.
type captureBuffer struct {
	mu        sync.Mutex
	limit     int
	data      []byte
	discarded int
}

func newCaptureBuffer(limit int) *captureBuffer {
	return &captureBuffer{limit: limit}
}

// Write accepts every byte so the command is never blocked or failed by the
// limit.
func (b *captureBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	kept := len(p)
	if b.limit >= 0 {
		kept = min(kept, b.limit-len(b.data))
	}
	b.data = append(b.data, p[:kept]...)
	b.discarded += len(p) - kept
	return len(p), nil
}

// snapshot returns a copy of the retained bytes and the matching count of
// discarded bytes.
func (b *captureBuffer) snapshot() (string, int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.data), b.discarded
}
