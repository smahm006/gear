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
		{name: "matched needs no write", verdict: exchange.IsMatched, wantCalls: []string{"Query"}, wantType: exchange.Validated},
		{name: "needs creation dispatches create", verdict: exchange.NeedsCreation, wantCalls: []string{"Query", "Create"}, wantType: exchange.Executed},
		{name: "needs modification dispatches modify", verdict: exchange.NeedsModification, wantCalls: []string{"Query", "Modify"}, wantType: exchange.Executed},
		{name: "needs removal dispatches remove", verdict: exchange.NeedsRemoval, wantCalls: []string{"Query", "Remove"}, wantType: exchange.Executed},
		{name: "execute dispatches execute", verdict: exchange.Execute, wantCalls: []string{"Query", "Execute"}, wantType: exchange.Executed},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &verdictModuleSpy{verdict: tc.verdict, respType: exchange.Executed}

			_, resp, err := RunTask(context.Background(), connection.NewAbsent(), m, nil, false)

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

		_, _, err := RunTask(context.Background(), connection.NewAbsent(), m, nil, false)

		var unknown *UnknownVerdictError
		if !errors.As(err, &unknown) {
			t.Errorf("RunTask = %v, want *UnknownVerdictError", err)
		}
		if got := m.Calls(); !slices.Equal(got, []string{"Query"}) {
			t.Errorf("calls = %v, want only Query", got)
		}
	})

	t.Run("query error writes nothing", func(t *testing.T) {
		boom := errors.New("boom")
		m := &verdictModuleSpy{
			verdict: exchange.NeedsCreation,
			onQuery: func(context.Context) error { return boom },
		}

		_, resp, err := RunTask(context.Background(), connection.NewAbsent(), m, nil, false)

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
		{name: "execute", verdict: exchange.Execute, wantType: exchange.Skipped, wantSkip: exchange.SkipCheckMode},
		{name: "matched", verdict: exchange.IsMatched, wantType: exchange.Validated},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := &verdictModuleSpy{verdict: tc.verdict, changes: []string{"mode"}, observed: tc.observed}

			req, resp, err := RunTask(context.Background(), connection.NewAbsent(), m, nil, true)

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
		m := &passiveModuleSpy{verdictModuleSpy{verdict: exchange.Execute, respType: exchange.Modified}}

		_, resp, err := RunTask(context.Background(), connection.NewAbsent(), m, nil, true)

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
