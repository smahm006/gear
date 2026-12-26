// Package exchange defines the messages shared by modules and the engine.
// A query returns either a request describing the work needed or a failed
// response. A response records the outcome for one host.
package exchange

import "fmt"

// Request tells the engine which action the query requires.
type Request int32

const (
	// NeedsNothing reports that the query found the work already done.
	NeedsNothing Request = iota
	NeedsCreation
	NeedsModification
	NeedsRemoval
	NeedsExecution
	// NeedsPassive asks for work that cannot change managed state.
	NeedsPassive
)

func (r Request) String() string {
	switch r {
	case NeedsNothing:
		return "matched"
	case NeedsCreation:
		return "needs_creation"
	case NeedsModification:
		return "needs_modification"
	case NeedsRemoval:
		return "needs_removal"
	case NeedsExecution:
		return "execute"
	case NeedsPassive:
		return "passive"
	default:
		return "unknown"
	}
}

// TaskRequest is a successful query: the verdict the engine dispatches on and,
// for NeedsModification, which fields differ - so output can say
// "mode 0600 -> 0644" and Modify touches only what is wrong.
type TaskRequest struct {
	Type    Request
	Changes []string
	// Observed carries whatever module-specific data Query already gathered,
	// so a matched result or a check-mode preview can publish it without an
	// extra remote call. Nil when Query found nothing worth publishing.
	Observed map[string]interface{}
}

// UnknownVerdictError reports an unsupported query verdict.
type UnknownVerdictError struct {
	Verdict Request
}

func (e *UnknownVerdictError) Error() string {
	return fmt.Sprintf("exchange: unknown query verdict %d", e.Verdict)
}

// InvalidQueryResultError reports a query result that breaks the module
// contract.
type InvalidQueryResultError struct {
	Reason string
}

func (e *InvalidQueryResultError) Error() string {
	return "exchange: invalid query result: " + e.Reason
}

// QueryResult is what a query found: either a verdict to act on or an ordinary
// failure that ends the attempt. The zero value is invalid.
type QueryResult struct {
	request *TaskRequest
	failure *TaskResponse
}

// NewQueryVerdict reports a successful query.
func NewQueryVerdict(req *TaskRequest) QueryResult {
	return QueryResult{request: req}
}

// NewQueryFailure reports a query that failed in a way the task's failure
// policy can handle. Lost connections and defects are Go errors instead.
func NewQueryFailure(resp *TaskResponse) QueryResult {
	return QueryResult{failure: resp}
}

// Resolve validates the result and returns its one alternative. A failure that
// carries an error is terminal, and that error is returned as is.
func (r QueryResult) Resolve() (*TaskRequest, *TaskResponse, error) {
	switch {
	case r.request != nil && r.failure != nil:
		return nil, nil, &InvalidQueryResultError{Reason: "both a verdict and a failure"}
	case r.request != nil:
		if r.request.Type < NeedsNothing || r.request.Type > NeedsPassive {
			return nil, nil, &UnknownVerdictError{Verdict: r.request.Type}
		}
		return r.request, nil, nil
	case r.failure != nil:
		if r.failure.Error != nil {
			return nil, nil, r.failure.Error
		}
		if r.failure.Type != Failed {
			return nil, nil, &InvalidQueryResultError{Reason: "failure response is not failed"}
		}
		return nil, r.failure, nil
	default:
		return nil, nil, &InvalidQueryResultError{Reason: "neither a verdict nor a failure"}
	}
}
