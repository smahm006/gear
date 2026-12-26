// Package secrets remembers the sensitive values of one run and masks them in
// text meant for display.
package secrets

import (
	"cmp"
	"errors"
	"slices"
	"strings"
	"sync"
)

const mask = "********"

// Registry is safe for concurrent use.
type Registry struct {
	mu     sync.RWMutex
	values map[string]struct{}
}

// NewRegistry returns an empty Registry.
func NewRegistry() *Registry {
	return &Registry{values: make(map[string]struct{})}
}

// Register records an already resolved value, taken literally. Outer line
// endings are trimmed and empty values are ignored.
func (r *Registry) Register(value string) {
	value = strings.Trim(value, "\r\n")
	if value == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.values[value] = struct{}{}
}

// MaskError preserves the error chain unless the message contains a registered
// value. In that case only the masked message is safe to pass on.
func (r *Registry) MaskError(err error) error {
	if err == nil {
		return nil
	}
	message := err.Error()
	if masked := r.Mask(message); masked != message {
		return errors.New(masked)
	}
	return err
}

type span struct{ start, end int }

// Mask returns text with every occurrence of a registered value replaced.
// Overlapping and adjacent occurrences share one replacement.
func (r *Registry) Mask(text string) string {
	spans := r.matches(text)
	if len(spans) == 0 {
		return text
	}
	slices.SortFunc(spans, func(a, b span) int { return cmp.Compare(a.start, b.start) })
	var out strings.Builder
	var copied int
	for i := 0; i < len(spans); {
		merged := spans[i]
		for i++; i < len(spans) && spans[i].start <= merged.end; i++ {
			merged.end = max(merged.end, spans[i].end)
		}
		out.WriteString(text[copied:merged.start])
		out.WriteString(mask)
		copied = merged.end
	}
	out.WriteString(text[copied:])
	return out.String()
}

// matches finds occurrences on the original text, including ones that overlap.
func (r *Registry) matches(text string) []span {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var spans []span
	for value := range r.values {
		for from := 0; ; {
			i := strings.Index(text[from:], value)
			if i < 0 {
				break
			}
			start := from + i
			spans = append(spans, span{start: start, end: start + len(value)})
			from = start + 1
		}
	}
	return spans
}
