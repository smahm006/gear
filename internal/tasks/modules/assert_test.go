package modules

import (
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/exchange"
)

func TestAssertDecoding(t *testing.T) {
	for _, tt := range []struct {
		name string
		doc  string
		want string
	}{
		{name: "no selector", doc: "assert: {}\n", want: (&MissingAssertSelectorError{}).Error()},
		{name: "two selectors", doc: "assert:\n  that: \"true\"\n  all: [\"true\"]\n", want: (&MultipleAssertSelectorsError{}).Error()},
		{name: "empty list", doc: "assert:\n  all: []\n", want: (&EmptyAssertListError{Selector: selectorAll}).Error()},
		{name: "disallowed construct", doc: "assert:\n  that: \"{{ if true }}{{ end }}\"\n", want: "that"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			doc := tt.doc

			_, err := decodeAssert(t, doc)

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("decodeAssert(%q) = %v, want it to contain %q", doc, err, tt.want)
			}
		})
	}
}

func TestAssertExecute(t *testing.T) {
	for _, tt := range []struct {
		name       string
		doc        string
		vars       map[string]interface{}
		selector   assertSelector
		conditions int
		want       exchange.Response
		// wantMessage lists fragments of the failure message. A passing
		// assertion must leave the message empty.
		wantMessage []string
	}{
		{
			name:       "that passes without rendering msg",
			doc:        "assert:\n  that: \"eq 1 1\"\n  msg: 'should never render: {{ .missing }}'\n",
			selector:   selectorThat,
			conditions: 1,
			want:       exchange.Validated,
		},
		{
			name:        "all names the first false condition",
			doc:         "assert:\n  all: [\"eq 1 1\", \"eq 1 2\", \"eq 1 3\"]\n",
			selector:    selectorAll,
			conditions:  3,
			want:        exchange.Failed,
			wantMessage: []string{"all[1]", "eq 1 2"},
		},
		{
			name:       "any passes on one match",
			doc:        "assert:\n  any: [\"eq 1 2\", \"eq 1 1\"]\n",
			selector:   selectorAny,
			conditions: 2,
			want:       exchange.Validated,
		},
		{
			name:        "any names every alternative",
			doc:         "assert:\n  any: [\"eq 1 2\", \"eq 1 3\"]\n",
			selector:    selectorAny,
			conditions:  2,
			want:        exchange.Failed,
			wantMessage: []string{"eq 1 2", "eq 1 3"},
		},
		{
			name:       "none passes without a match",
			doc:        "assert:\n  none: [\"eq 1 2\"]\n",
			selector:   selectorNone,
			conditions: 1,
			want:       exchange.Validated,
		},
		{
			name:        "none names the first match",
			doc:         "assert:\n  none: [\"eq 1 2\", \"eq 1 1\"]\n",
			selector:    selectorNone,
			conditions:  2,
			want:        exchange.Failed,
			wantMessage: []string{"none[1]", "eq 1 1"},
		},
		{
			name:        "failure renders msg with the condition",
			doc:         "assert:\n  that: \"eq 1 2\"\n  msg: 'custom: {{ .label }}'\n",
			vars:        map[string]interface{}{"label": "bad"},
			selector:    selectorThat,
			conditions:  1,
			want:        exchange.Failed,
			wantMessage: []string{"custom: bad", "eq 1 2"},
		},
		{
			name:       "defined is false for a missing path",
			doc:        "assert:\n  that: \"defined \\\"missing\\\"\"\n",
			selector:   selectorThat,
			conditions: 1,
			want:       exchange.Failed,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := mustDecodeAssert(t, tt.doc)
			passive := m.Passive()

			req, err := m.Query(t.Context(), connection.NewAbsent(), nil)
			if err != nil {
				t.Fatalf("Query: %v", err)
			}
			resp := execAssert(t, m, tt.vars)

			if !passive {
				t.Error("Passive() = false, want true")
			}
			if req.Type != exchange.Execute {
				t.Errorf("request type = %v, want Execute", req.Type)
			}
			if m.Selector != tt.selector || len(m.Conditions) != tt.conditions {
				t.Errorf("decoded %q with %d conditions, want %q with %d", m.Selector, len(m.Conditions), tt.selector, tt.conditions)
			}
			if resp.Type != tt.want {
				t.Errorf("response type = %v, want %v", resp.Type, tt.want)
			}
			if tt.want == exchange.Validated && resp.Message != "" {
				t.Errorf("Message = %q, want empty on success", resp.Message)
			}
			for _, fragment := range tt.wantMessage {
				if !strings.Contains(resp.Message, fragment) {
					t.Errorf("Message = %q, want it to contain %q", resp.Message, fragment)
				}
			}
		})
	}
}

func TestAssertSupportsNotThroughTheExistingEvaluator(t *testing.T) {
	m := mustDecodeAssert(t, "assert:\n  that: \"not (eq 1 2)\"\n")
	resp := execAssert(t, m, nil)
	if resp.Type != exchange.Validated {
		t.Fatalf("Type = %v, want Validated", resp.Type)
	}
}

func TestAssertExecutesInCheckModeWithoutDialing(t *testing.T) {
	m := mustDecodeAssert(t, "assert:\n  that: \"eq 1 1\"\n")
	req, resp, err := engine.RunTask(t.Context(), connection.NewAbsent(), m, nil, true)
	if err != nil {
		t.Fatalf("RunTask: %v", err)
	}
	if req.Type != exchange.Execute {
		t.Fatalf("request type = %v, want Execute", req.Type)
	}
	if resp.Type != exchange.Validated {
		t.Fatalf("response type = %v, want Validated - check mode still enforces assert, it never dials", resp.Type)
	}
	if resp.CheckMode {
		t.Fatal("CheckMode = true, want false - a passive module's response is never a preview")
	}
}
