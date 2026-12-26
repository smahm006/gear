package exchange

import (
	"errors"
	"testing"
)

func TestQueryResult(t *testing.T) {
	boom := errors.New("boom")
	req := &TaskRequest{Type: NeedsPassive}
	failure := &TaskResponse{Type: Failed}
	for _, tc := range []struct {
		name        string
		result      QueryResult
		wantReq     *TaskRequest
		wantFailure *TaskResponse
		wantErr     error
		wantInvalid bool
		wantUnknown bool
	}{
		{name: "verdict", result: NewQueryVerdict(req), wantReq: req},
		{name: "failure", result: NewQueryFailure(failure), wantFailure: failure},
		{name: "zero value", wantInvalid: true},
		{name: "nil verdict", result: NewQueryVerdict(nil), wantInvalid: true},
		{name: "nil failure", result: NewQueryFailure(nil), wantInvalid: true},
		{name: "both alternatives", result: QueryResult{request: req, failure: failure}, wantInvalid: true},
		{name: "successful response", result: NewQueryFailure(&TaskResponse{Type: Executed}), wantInvalid: true},
		{name: "terminal response", result: NewQueryFailure(&TaskResponse{Type: Failed, Error: boom}), wantErr: boom},
		{name: "verdict below range", result: NewQueryVerdict(&TaskRequest{Type: -1}), wantUnknown: true},
		{name: "verdict above range", result: NewQueryVerdict(&TaskRequest{Type: NeedsPassive + 1}), wantUnknown: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gotReq, gotFailure, err := tc.result.Resolve()

			if gotReq != tc.wantReq || gotFailure != tc.wantFailure {
				t.Errorf("Resolve = %+v, %+v, want %+v, %+v", gotReq, gotFailure, tc.wantReq, tc.wantFailure)
			}
			var invalid *InvalidQueryResultError
			var unknown *UnknownVerdictError
			switch {
			case tc.wantInvalid:
				if !errors.As(err, &invalid) {
					t.Errorf("err = %v, want *InvalidQueryResultError", err)
				}
			case tc.wantUnknown:
				if !errors.As(err, &unknown) {
					t.Errorf("err = %v, want *UnknownVerdictError", err)
				}
			case err != tc.wantErr:
				t.Errorf("err = %v, want %v", err, tc.wantErr)
			}
		})
	}
}
