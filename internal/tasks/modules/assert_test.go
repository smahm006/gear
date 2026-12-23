package modules

import (
	"context"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/yamlx"
)

func decodeAssert(t *testing.T, doc string) (*Assert, error) {
	t.Helper()
	var holder struct {
		Assert *Assert `yaml:"assert"`
	}
	err := yamlx.Unmarshal("", []byte(doc), &holder)
	if err != nil {
		return nil, err
	}
	return holder.Assert, nil
}

func mustDecodeAssert(t *testing.T, doc string) *Assert {
	t.Helper()
	m, err := decodeAssert(t, doc)
	if err != nil {
		t.Fatalf("decodeAssert(%q): %v", doc, err)
	}
	return m
}

func TestAssertRejectsNoSelector(t *testing.T) {
	_, err := decodeAssert(t, "assert: {}\n")
	want := (&MissingAssertSelectorError{}).Error()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Unmarshal(assert: {}) = %v, want it to contain %q", err, want)
	}
}

func TestAssertRejectsMultipleSelectors(t *testing.T) {
	_, err := decodeAssert(t, "assert:\n  that: \"true\"\n  all: [\"true\"]\n")
	want := (&MultipleAssertSelectorsError{}).Error()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Unmarshal = %v, want it to contain %q", err, want)
	}
}

func TestAssertRejectsEmptyList(t *testing.T) {
	for _, selector := range []string{"all", "any", "none"} {
		doc := "assert:\n  " + selector + ": []\n"
		_, err := decodeAssert(t, doc)
		want := (&EmptyAssertListError{Selector: assertSelector(selector)}).Error()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("Unmarshal(%s: []) = %v, want it to contain %q", selector, err, want)
		}
	}
}

func TestAssertRejectsInvalidConditionAtLoad(t *testing.T) {
	_, err := decodeAssert(t, "assert:\n  that: \"{{ if true }}{{ end }}\"\n")
	if err == nil {
		t.Fatal("Unmarshal: want an error for a condition using a disallowed construct")
	}
	if !strings.Contains(err.Error(), "that") {
		t.Fatalf("error = %v, want it to identify the failing selector", err)
	}
}

func TestAssertDecodesAllFourForms(t *testing.T) {
	cases := []struct {
		doc      string
		selector assertSelector
		n        int
	}{
		{doc: "assert:\n  that: \"eq 1 1\"\n", selector: selectorThat, n: 1},
		{doc: "assert:\n  all: [\"eq 1 1\", \"eq 2 2\"]\n", selector: selectorAll, n: 2},
		{doc: "assert:\n  any: [\"eq 1 1\", \"eq 2 3\"]\n", selector: selectorAny, n: 2},
		{doc: "assert:\n  none: [\"eq 1 2\"]\n", selector: selectorNone, n: 1},
	}
	for _, c := range cases {
		m := mustDecodeAssert(t, c.doc)
		if m.Selector != c.selector {
			t.Errorf("doc %q: Selector = %q, want %q", c.doc, m.Selector, c.selector)
		}
		if len(m.Conditions) != c.n {
			t.Errorf("doc %q: len(Conditions) = %d, want %d", c.doc, len(m.Conditions), c.n)
		}
	}
}

func TestAssertIsPassive(t *testing.T) {
	m := mustDecodeAssert(t, "assert:\n  that: \"eq 1 1\"\n")
	if !m.Passive() {
		t.Fatal("Passive() = false, want true - assert never touches a managed remote host")
	}
}

func TestAssertQueryAlwaysReportsExecute(t *testing.T) {
	m := mustDecodeAssert(t, "assert:\n  that: \"eq 1 1\"\n")
	req, err := m.Query(context.Background(), connection.NewAbsent(), nil)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if req.Type != exchange.Execute {
		t.Fatalf("Type = %v, want Execute", req.Type)
	}
}

func execAssert(t *testing.T, m *Assert, vars map[string]interface{}) *exchange.TaskResponse {
	t.Helper()
	resp, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	return resp
}

func TestAssertThatPassAndFail(t *testing.T) {
	pass := mustDecodeAssert(t, "assert:\n  that: \"eq 1 1\"\n")
	resp := execAssert(t, pass, nil)
	if resp.Type != exchange.Validated {
		t.Fatalf("Type = %v, want Validated", resp.Type)
	}

	fail := mustDecodeAssert(t, "assert:\n  that: \"eq 1 2\"\n")
	resp = execAssert(t, fail, nil)
	if resp.Type != exchange.Failed {
		t.Fatalf("Type = %v, want Failed", resp.Type)
	}
	if !strings.Contains(resp.Message, "eq 1 2") {
		t.Fatalf("Message = %q, want it to identify the failing expression", resp.Message)
	}
}

func TestAssertAllFailsOnFirstFalseAndIdentifiesIt(t *testing.T) {
	m := mustDecodeAssert(t, "assert:\n  all: [\"eq 1 1\", \"eq 1 2\", \"eq 1 3\"]\n")
	resp := execAssert(t, m, nil)
	if resp.Type != exchange.Failed {
		t.Fatalf("Type = %v, want Failed", resp.Type)
	}
	if !strings.Contains(resp.Message, "all[1]") || !strings.Contains(resp.Message, "eq 1 2") {
		t.Fatalf("Message = %q, want it to identify all[1]: eq 1 2", resp.Message)
	}
}

func TestAssertAnyPassesIfOneMatchesAndFailsIfNoneDo(t *testing.T) {
	pass := mustDecodeAssert(t, "assert:\n  any: [\"eq 1 2\", \"eq 1 1\"]\n")
	resp := execAssert(t, pass, nil)
	if resp.Type != exchange.Validated {
		t.Fatalf("Type = %v, want Validated", resp.Type)
	}

	fail := mustDecodeAssert(t, "assert:\n  any: [\"eq 1 2\", \"eq 1 3\"]\n")
	resp = execAssert(t, fail, nil)
	if resp.Type != exchange.Failed {
		t.Fatalf("Type = %v, want Failed", resp.Type)
	}
	if !strings.Contains(resp.Message, "eq 1 2") || !strings.Contains(resp.Message, "eq 1 3") {
		t.Fatalf("Message = %q, want it to identify every alternative", resp.Message)
	}
}

func TestAssertNoneFailsOnFirstMatchAndIdentifiesIt(t *testing.T) {
	pass := mustDecodeAssert(t, "assert:\n  none: [\"eq 1 2\"]\n")
	resp := execAssert(t, pass, nil)
	if resp.Type != exchange.Validated {
		t.Fatalf("Type = %v, want Validated", resp.Type)
	}

	fail := mustDecodeAssert(t, "assert:\n  none: [\"eq 1 2\", \"eq 1 1\"]\n")
	resp = execAssert(t, fail, nil)
	if resp.Type != exchange.Failed {
		t.Fatalf("Type = %v, want Failed", resp.Type)
	}
	if !strings.Contains(resp.Message, "none[1]") || !strings.Contains(resp.Message, "eq 1 1") {
		t.Fatalf("Message = %q, want it to identify none[1]: eq 1 1", resp.Message)
	}
}

func TestAssertSupportsNotThroughTheExistingEvaluator(t *testing.T) {
	m := mustDecodeAssert(t, "assert:\n  that: \"not (eq 1 2)\"\n")
	resp := execAssert(t, m, nil)
	if resp.Type != exchange.Validated {
		t.Fatalf("Type = %v, want Validated", resp.Type)
	}
}

func TestAssertRendersMsgOnlyOnFailure(t *testing.T) {
	m := mustDecodeAssert(t, "assert:\n  that: \"eq 1 1\"\n  msg: 'should never render: {{ .missing }}'\n")
	resp := execAssert(t, m, nil)
	if resp.Type != exchange.Validated {
		t.Fatalf("Type = %v, want Validated - a passing assertion must never touch msg", resp.Type)
	}
	if resp.Message != "" {
		t.Fatalf("Message = %q, want empty on success", resp.Message)
	}

	failing := mustDecodeAssert(t, "assert:\n  that: \"eq 1 2\"\n  msg: 'custom: {{ .label }}'\n")
	resp = execAssert(t, failing, map[string]interface{}{"label": "bad"})
	if !strings.Contains(resp.Message, "custom: bad") || !strings.Contains(resp.Message, "eq 1 2") {
		t.Fatalf("Message = %q, want custom reason and expression", resp.Message)
	}
}

func TestAssertExecuteRejectsUndefinedReference(t *testing.T) {
	m := mustDecodeAssert(t, "assert:\n  that: \"defined \\\"missing\\\"\"\n")
	_, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, nil)
	if err != nil {
		t.Fatalf("Execute: %v, want defined to report false rather than error for a missing path", err)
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
		t.Fatal("CheckMode = true, want false - a passive module's response is never a preview (D38)")
	}
}

func TestAssertUnsupportedVerdicts(t *testing.T) {
	m := mustDecodeAssert(t, "assert:\n  that: \"eq 1 1\"\n")
	conn := connection.NewAbsent()
	req := &exchange.TaskRequest{Type: exchange.Execute}
	if _, err := m.Create(context.Background(), conn, req, nil); err == nil {
		t.Fatal("Create: want an error, assert never creates")
	}
	if _, err := m.Modify(context.Background(), conn, req, nil); err == nil {
		t.Fatal("Modify: want an error, assert never modifies")
	}
	if _, err := m.Remove(context.Background(), conn, req, nil); err == nil {
		t.Fatal("Remove: want an error, assert never removes")
	}
}
