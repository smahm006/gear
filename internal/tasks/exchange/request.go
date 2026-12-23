// Package exchange defines the messages shared by modules and the engine.
// A query returns a request describing the work needed. A response records
// the outcome for one host.
package exchange

// Request tells the engine which action the query requires.
type Request int32

const (
	IsMatched Request = iota
	NeedsCreation
	NeedsModification
	NeedsRemoval
	Execute
)

func (r Request) String() string {
	switch r {
	case IsMatched:
		return "matched"
	case NeedsCreation:
		return "needs_creation"
	case NeedsModification:
		return "needs_modification"
	case NeedsRemoval:
		return "needs_removal"
	case Execute:
		return "execute"
	default:
		return "unknown"
	}
}

// TaskRequest is Query's result: the verdict the engine dispatches on and,
// for NeedsModification, which fields differ - so output can say
// "mode 0600 -> 0644" and Modify touches only what is wrong.
type TaskRequest struct {
	Type    Request
	Changes []string
	// Observed carries whatever module-specific data Query already
	// gathered so a matched
	// result or a check-mode preview can publish it without an extra
	// remote call. Nil when Query found nothing worth publishing.
	Observed map[string]interface{}
}
