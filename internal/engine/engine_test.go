package engine

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
)

func TestRunTaskDispatch(t *testing.T) {
	cases := []struct {
		name      string
		verdict   exchange.Request
		wantCalls []string
		wantType  exchange.Response
	}{
		{name: "matched needs no write", verdict: exchange.NeedsNothing, wantCalls: []string{"Query"}, wantType: exchange.Validated},
		{name: "needs creation dispatches create", verdict: exchange.NeedsCreation, wantCalls: []string{"Query", "Create"}, wantType: exchange.Executed},
		{name: "needs modification dispatches modify", verdict: exchange.NeedsModification, wantCalls: []string{"Query", "Modify"}, wantType: exchange.Executed},
		{name: "needs removal dispatches remove", verdict: exchange.NeedsRemoval, wantCalls: []string{"Query", "Remove"}, wantType: exchange.Executed},
		{name: "execute dispatches execute", verdict: exchange.NeedsExecution, wantCalls: []string{"Query", "Execute"}, wantType: exchange.Executed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &verdictModuleSpy{verdict: tc.verdict, respType: exchange.Executed}

			_, resp, err := RunTask(t.Context(), connection.NewAbsent(), m, nil, false)

			if err != nil {
				t.Fatalf("RunTask: %v", err)
			}
			if got := m.Calls(); !slices.Equal(got, tc.wantCalls) {
				t.Errorf("calls = %v, want %v", got, tc.wantCalls)
			}
			if resp == nil || resp.Type != tc.wantType {
				t.Errorf("response = %+v, want type %v", resp, tc.wantType)
			}
		})
	}

	t.Run("unknown verdict writes nothing", func(t *testing.T) {
		m := &verdictModuleSpy{verdict: exchange.Request(99)}

		_, _, err := RunTask(t.Context(), connection.NewAbsent(), m, nil, false)

		var unknown *exchange.UnknownVerdictError
		if !errors.As(err, &unknown) {
			t.Errorf("RunTask = %v, want *exchange.UnknownVerdictError", err)
		}
		if got := m.Calls(); !slices.Equal(got, []string{"Query"}) {
			t.Errorf("calls = %v, want only Query", got)
		}
	})

	t.Run("missing response is terminal", func(t *testing.T) {
		m := &perHostModuleSpy{verdict: exchange.NeedsCreation}

		_, resp, err := RunTask(t.Context(), connection.NewAbsent(), m, nil, false)

		if err == nil || resp != nil {
			t.Errorf("RunTask = %+v, %v, want no response and an error", resp, err)
		}
	})

	t.Run("passive verdict has no operation", func(t *testing.T) {
		for _, check := range []bool{false, true} {
			m := &verdictModuleSpy{verdict: exchange.NeedsPassive}

			_, resp, err := RunTask(t.Context(), connection.NewAbsent(), m, nil, check)

			var unavailable *UnavailableVerdictError
			if !errors.As(err, &unavailable) || resp != nil {
				t.Errorf("check=%t: RunTask = %+v, %v, want *UnavailableVerdictError", check, resp, err)
			}
			if got := m.Calls(); !slices.Equal(got, []string{"Query"}) {
				t.Errorf("check=%t: calls = %v, want only Query", check, got)
			}
		}
	})

	t.Run("query error writes nothing", func(t *testing.T) {
		boom := errors.New("boom")
		m := &verdictModuleSpy{
			verdict: exchange.NeedsCreation,
			onQuery: func(context.Context) error { return boom },
		}

		_, resp, err := RunTask(t.Context(), connection.NewAbsent(), m, nil, false)

		if !errors.Is(err, boom) || resp != nil {
			t.Errorf("RunTask = %+v, %v, want no response and %v", resp, err, boom)
		}
		if got := m.Calls(); !slices.Equal(got, []string{"Query"}) {
			t.Errorf("calls = %v, want only Query", got)
		}
	})
}

func TestRunTaskCheckMode(t *testing.T) {
	cases := []struct {
		name     string
		verdict  exchange.Request
		observed map[string]interface{}
		wantType exchange.Response
		wantSkip exchange.SkipReason
	}{
		{name: "needs creation", verdict: exchange.NeedsCreation, wantType: exchange.Skipped, wantSkip: exchange.SkipCheckMode},
		{name: "needs modification", verdict: exchange.NeedsModification, observed: map[string]interface{}{"mode": "0600", "owner": "root"}, wantType: exchange.Skipped, wantSkip: exchange.SkipCheckMode},
		{name: "needs removal", verdict: exchange.NeedsRemoval, wantType: exchange.Skipped, wantSkip: exchange.SkipCheckMode},
		{name: "execute", verdict: exchange.NeedsExecution, wantType: exchange.Skipped, wantSkip: exchange.SkipCheckMode},
		{name: "matched", verdict: exchange.NeedsNothing, wantType: exchange.Validated},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &verdictModuleSpy{verdict: tc.verdict, changes: []string{"mode"}, observed: tc.observed}

			req, resp, err := RunTask(t.Context(), connection.NewAbsent(), m, nil, true)

			if err != nil {
				t.Fatalf("RunTask: %v", err)
			}
			if got := m.Calls(); !slices.Equal(got, []string{"Query"}) {
				t.Errorf("calls = %v, want only Query", got)
			}
			if req.Type != tc.verdict {
				t.Errorf("request type = %v, want %v", req.Type, tc.verdict)
			}
			if resp.Type != tc.wantType || resp.SkipReason != tc.wantSkip {
				t.Errorf("response type = %v, skip reason = %v, want %v, %v", resp.Type, resp.SkipReason, tc.wantType, tc.wantSkip)
			}
			if !slices.Equal(resp.Changes, []string{"mode"}) || !reflect.DeepEqual(resp.Fields, tc.observed) {
				t.Errorf("changes = %v, fields = %#v, want [mode], %#v", resp.Changes, resp.Fields, tc.observed)
			}
			if resp.CommandResult != nil {
				t.Errorf("command result = %#v, want none in a preview", resp.CommandResult)
			}
		})
	}
}

func TestRunTaskPassive(t *testing.T) {
	t.Run("executes under check", func(t *testing.T) {
		m := &passiveModuleSpy{verdictModuleSpy{verdict: exchange.NeedsExecution, respType: exchange.Modified}}

		_, resp, err := RunTask(t.Context(), connection.NewAbsent(), m, nil, true)

		if err != nil {
			t.Fatalf("RunTask: %v", err)
		}
		if got := m.Calls(); !slices.Equal(got, []string{"Query", "Execute"}) {
			t.Errorf("calls = %v, want [Query Execute]", got)
		}
		if resp.Type != exchange.Modified || resp.CheckMode {
			t.Errorf("response type = %v, check mode = %v, want the module's own Modified response", resp.Type, resp.CheckMode)
		}
	})
}

func TestQueryFailure(t *testing.T) {
	for _, tc := range []struct {
		name  string
		check bool
	}{
		{name: "normal mode"},
		{name: "check mode", check: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			failure := &exchange.TaskResponse{
				Type:        exchange.Failed,
				Message:     "unreadable",
				Fields:      map[string]interface{}{"state": "unknown"},
				Assignments: map[string]any{"partial": true},
			}
			result := exchange.NewQueryFailure(failure)
			m := &verdictModuleSpy{result: &result}

			req, resp, err := RunTask(t.Context(), connection.NewAbsent(), m, nil, tc.check)

			if err != nil || req != nil || resp == nil {
				t.Fatalf("RunTask = %+v, %+v, %v, want only a response", req, resp, err)
			}
			if got := m.Calls(); !slices.Equal(got, []string{"Query"}) {
				t.Errorf("calls = %v, want only Query", got)
			}
			if resp.Type != exchange.Failed || resp.Message != "unreadable" || resp.Fields["state"] != "unknown" {
				t.Errorf("response = %+v, want the failure and its fields", resp)
			}
			if resp.CheckMode != tc.check || resp.SkipReason != "" {
				t.Errorf("check mode = %t, skip reason = %q, want %t and no skip", resp.CheckMode, resp.SkipReason, tc.check)
			}
			if resp.Assignments != nil {
				t.Errorf("assignments = %v, want none from incomplete discovery", resp.Assignments)
			}
		})
	}

	boom := errors.New("boom")
	failed := exchange.NewQueryFailure(&exchange.TaskResponse{Type: exchange.Failed})
	broken := exchange.NewQueryFailure(&exchange.TaskResponse{Type: exchange.Failed, Error: boom})
	for _, tc := range []struct {
		name   string
		result exchange.QueryResult
		err    error
		want   error
	}{
		{name: "invalid result"},
		{name: "error beside failure", result: failed, err: boom, want: boom},
		{name: "error inside failure", result: broken, want: boom},
		{name: "cancelled during failure", result: failed, want: context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			m := &verdictModuleSpy{result: &tc.result, onQuery: func(context.Context) error {
				if tc.want == context.Canceled {
					cancel()
				}
				return tc.err
			}}
			task := Task{Name: "t", Module: m, Retries: 3, OnFailure: exchange.Ignore}
			var outcome TaskOutcome

			Run(ctx, newHosts("solo"), []Task{task}, Options{Forks: 1, Strategy: TaskOrder}, func(o TaskOutcome) { outcome = o })

			var invalid *exchange.InvalidQueryResultError
			if tc.want == nil && !errors.As(outcome.Err, &invalid) {
				t.Errorf("err = %v, want *exchange.InvalidQueryResultError", outcome.Err)
			}
			if tc.want != nil && !errors.Is(outcome.Err, tc.want) {
				t.Errorf("err = %v, want %v", outcome.Err, tc.want)
			}
			if got := m.Calls(); !slices.Equal(got, []string{"Query"}) {
				t.Errorf("calls = %v, want one Query - terminal errors are never retried", got)
			}
			if outcome.Result != nil {
				t.Errorf("result = %v, want nothing to save", outcome.Result)
			}
		})
	}
}
