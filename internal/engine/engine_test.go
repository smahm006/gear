package engine

import (
	"context"
	"errors"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/tasks/exchange"
)

func TestRunTask_DispatchesOnVerdict(t *testing.T) {
	cases := []struct {
		name      string
		verdict   exchange.Request
		wantCalls []string
	}{
		{name: "matched needs no write", verdict: exchange.IsMatched, wantCalls: []string{"Query"}},
		{name: "needs creation dispatches Create", verdict: exchange.NeedsCreation, wantCalls: []string{"Query", "Create"}},
		{name: "needs modification dispatches Modify", verdict: exchange.NeedsModification, wantCalls: []string{"Query", "Modify"}},
		{name: "needs removal dispatches Remove", verdict: exchange.NeedsRemoval, wantCalls: []string{"Query", "Remove"}},
		{name: "execute dispatches Execute", verdict: exchange.Execute, wantCalls: []string{"Query", "Execute"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &fakeModule{verdict: tc.verdict, respType: exchange.Executed}
			conn := connection.NewAbsent()
			_, resp, err := RunTask(context.Background(), conn, m, nil, false)
			if err != nil {
				t.Fatalf("RunTask returned error: %v", err)
			}
			if resp == nil {
				t.Fatalf("RunTask returned a nil response")
			}
			got := m.Calls()
			if len(got) != len(tc.wantCalls) {
				t.Fatalf("calls = %v, want %v", got, tc.wantCalls)
			}
			for i := range got {
				if got[i] != tc.wantCalls[i] {
					t.Fatalf("calls = %v, want %v", got, tc.wantCalls)
				}
			}
		})
	}
}

func TestRunTask_UnknownVerdictErrorsNotPanics(t *testing.T) {
	m := &fakeModule{verdict: exchange.Request(99)}
	conn := connection.NewAbsent()

	_, _, err := RunTask(context.Background(), conn, m, nil, false)

	if err == nil {
		t.Fatal("expected an error for an unknown verdict, got nil")
	}
	var unknown *UnknownVerdictError
	if !errors.As(err, &unknown) {
		t.Fatalf("err = %v (%T), want *UnknownVerdictError", err, err)
	}
	if got := m.Calls(); len(got) != 1 || got[0] != "Query" {
		t.Fatalf("calls = %v, want only Query - the engine must not guess at a write method", got)
	}
}

func TestRunTask_CheckModeNeverCallsAWriteMethod(t *testing.T) {
	for _, verdict := range []exchange.Request{
		exchange.NeedsCreation,
		exchange.NeedsModification,
		exchange.NeedsRemoval,
		exchange.Execute,
	} {
		m := &fakeModule{verdict: verdict, changes: []string{"mode"}}
		conn := connection.NewAbsent()

		req, resp, err := RunTask(context.Background(), conn, m, nil, true)

		if err != nil {
			t.Fatalf("verdict %v: RunTask returned error: %v", verdict, err)
		}
		if got := m.Calls(); len(got) != 1 || got[0] != "Query" {
			t.Fatalf("verdict %v: calls = %v, want only Query - check mode must never write", verdict, got)
		}
		if resp.Type != exchange.Skipped {
			t.Fatalf("verdict %v: response type = %v, want Skipped", verdict, resp.Type)
		}
		if len(resp.Changes) != 1 || resp.Changes[0] != "mode" {
			t.Fatalf("verdict %v: changes = %v, want [mode] carried through from Query", verdict, resp.Changes)
		}
		if req.Type != verdict {
			t.Fatalf("verdict %v: request type = %v, want unchanged", verdict, req.Type)
		}
	}
}

func TestRunTask_CheckModeIsMatchedReportsValidated(t *testing.T) {
	m := &fakeModule{verdict: exchange.IsMatched}
	conn := connection.NewAbsent()

	_, resp, err := RunTask(context.Background(), conn, m, nil, true)

	if err != nil {
		t.Fatalf("RunTask returned error: %v", err)
	}
	if resp.Type != exchange.Validated {
		t.Fatalf("response type = %v, want Validated", resp.Type)
	}
}

func TestRunTask_QueryErrorStopsBeforeAnyWrite(t *testing.T) {
	boom := errors.New("boom")
	m := &fakeModule{
		verdict: exchange.NeedsCreation,
		onQuery: func(ctx context.Context) error { return boom },
	}
	conn := connection.NewAbsent()

	_, resp, err := RunTask(context.Background(), conn, m, nil, false)

	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
	if resp != nil {
		t.Fatalf("resp = %v, want nil on a Query error", resp)
	}
	if got := m.Calls(); len(got) != 1 || got[0] != "Query" {
		t.Fatalf("calls = %v, want only Query", got)
	}
}
