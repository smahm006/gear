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

// TestRunTask_CheckModePreviewCarriesObservedFieldsUnchanged proves the engine's
// drift prediction (D38): whatever Query already observed about the real
// host is republished verbatim as the preview's Fields, with no extra call
// and no alteration - the same snapshot, not a re-derived one.
func TestRunTask_CheckModePreviewCarriesObservedFieldsUnchanged(t *testing.T) {
	observed := map[string]interface{}{"mode": "0600", "owner": "root"}
	m := &fakeModule{verdict: exchange.NeedsModification, changes: []string{"mode"}, observed: observed}
	conn := connection.NewAbsent()

	_, resp, err := RunTask(context.Background(), conn, m, nil, true)

	if err != nil {
		t.Fatalf("RunTask returned error: %v", err)
	}
	if len(resp.Fields) != len(observed) || resp.Fields["mode"] != "0600" || resp.Fields["owner"] != "root" {
		t.Fatalf("resp.Fields = %#v, want the same observed snapshot %#v", resp.Fields, observed)
	}
}

// TestRunTask_CheckModeExecutePreviewInventsNoCommandResult proves shell's
// half of D38: a module with nothing to observe before running (Execute
// verdict, no Observed data) gets no fabricated rc/out/err in its preview -
// "would run" is all check mode can honestly say.
func TestRunTask_CheckModeExecutePreviewInventsNoCommandResult(t *testing.T) {
	m := &fakeModule{verdict: exchange.Execute}
	conn := connection.NewAbsent()

	_, resp, err := RunTask(context.Background(), conn, m, nil, true)

	if err != nil {
		t.Fatalf("RunTask returned error: %v", err)
	}
	if resp.CommandResult != nil {
		t.Fatalf("resp.CommandResult = %#v, want nil - a skipped shell never invents a command result", resp.CommandResult)
	}
	if resp.Fields != nil {
		t.Fatalf("resp.Fields = %#v, want nil - Query observed nothing to preview", resp.Fields)
	}
	if resp.SkipReason != exchange.SkipCheckMode {
		t.Fatalf("resp.SkipReason = %v, want SkipCheckMode", resp.SkipReason)
	}
}

// TestRunTask_PassiveModuleDispatchesEvenUnderCheckMode proves the other
// half of D38/D2: a connection-free control module has no managed remote
// state for check mode to protect, so the engine calls its write method in
// full - the opposite of TestRunTask_CheckModeNeverCallsAWriteMethod,
// which covers the connection-requiring case.
func TestRunTask_PassiveModuleDispatchesEvenUnderCheckMode(t *testing.T) {
	cases := []struct {
		name      string
		verdict   exchange.Request
		wantCalls []string
	}{
		{name: "needs creation still dispatches Create", verdict: exchange.NeedsCreation, wantCalls: []string{"Query", "Create"}},
		{name: "needs modification still dispatches Modify", verdict: exchange.NeedsModification, wantCalls: []string{"Query", "Modify"}},
		{name: "needs removal still dispatches Remove", verdict: exchange.NeedsRemoval, wantCalls: []string{"Query", "Remove"}},
		{name: "execute still dispatches Execute", verdict: exchange.Execute, wantCalls: []string{"Query", "Execute"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &passiveFakeModule{fakeModule{verdict: tc.verdict, respType: exchange.Modified}}
			conn := connection.NewAbsent()

			_, resp, err := RunTask(context.Background(), conn, m, nil, true)

			if err != nil {
				t.Fatalf("RunTask returned error: %v", err)
			}
			if got := m.Calls(); len(got) != len(tc.wantCalls) || got[0] != tc.wantCalls[0] || got[1] != tc.wantCalls[1] {
				t.Fatalf("calls = %v, want %v - a passive module must run under --check", got, tc.wantCalls)
			}
			if resp.Type != exchange.Modified {
				t.Fatalf("resp.Type = %v, want the module's own real response, not a synthesised preview", resp.Type)
			}
			if resp.CheckMode {
				t.Fatal("resp.CheckMode = true, want false - this response is real, not a preview")
			}
		})
	}
}

// TestRunTask_PassiveModuleMatchedNeedsNoWriteEitherMode proves a passive
// module's IsMatched verdict still short-circuits to no write - passivity
// only changes whether check mode itself suppresses a differing verdict,
// never the ordinary matched case.
func TestRunTask_PassiveModuleMatchedNeedsNoWriteEitherMode(t *testing.T) {
	for _, checkMode := range []bool{false, true} {
		m := &passiveFakeModule{fakeModule{verdict: exchange.IsMatched}}
		conn := connection.NewAbsent()

		_, resp, err := RunTask(context.Background(), conn, m, nil, checkMode)

		if err != nil {
			t.Fatalf("checkMode=%v: RunTask returned error: %v", checkMode, err)
		}
		if got := m.Calls(); len(got) != 1 || got[0] != "Query" {
			t.Fatalf("checkMode=%v: calls = %v, want only Query", checkMode, got)
		}
		if resp.Type != exchange.Validated {
			t.Fatalf("checkMode=%v: resp.Type = %v, want Validated", checkMode, resp.Type)
		}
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
