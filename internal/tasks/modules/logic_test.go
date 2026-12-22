package modules

import (
	"errors"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/yamlx"
)

func decodeItems(t *testing.T, doc string) *ItemsSpec {
	t.Helper()
	var holder struct {
		Items *ItemsSpec `yaml:"items"`
	}
	if err := yamlx.Unmarshal("", []byte(doc), &holder); err != nil {
		t.Fatalf("Unmarshal(%q): %v", doc, err)
	}
	return holder.Items
}

func TestItemsSpecUnmarshalInlineList(t *testing.T) {
	spec := decodeItems(t, "items: [a, b, c]\n")
	if spec.VarName != "" {
		t.Fatalf("VarName = %q, want empty for an inline list", spec.VarName)
	}
	got, err := spec.Resolve(nil)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	want := []interface{}{"a", "b", "c"}
	if len(got) != len(want) {
		t.Fatalf("Resolve() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Resolve()[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestItemsSpecUnmarshalVariableName(t *testing.T) {
	spec := decodeItems(t, "items: my_list\n")
	if spec.VarName != "my_list" {
		t.Fatalf("VarName = %q, want %q", spec.VarName, "my_list")
	}
	if len(spec.Literal) != 0 {
		t.Fatalf("Literal = %v, want empty for a variable name", spec.Literal)
	}
}

func TestItemsSpecResolveFromVariable(t *testing.T) {
	spec := decodeItems(t, "items: my_list\n")
	vars := map[string]interface{}{"my_list": []interface{}{"x", "y"}}
	got, err := spec.Resolve(vars)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(got) != 2 || got[0] != "x" || got[1] != "y" {
		t.Fatalf("Resolve() = %v, want [x y]", got)
	}
}

func TestItemsSpecResolveUndefinedVariable(t *testing.T) {
	spec := decodeItems(t, "items: missing\n")
	_, err := spec.Resolve(nil)
	if err == nil {
		t.Fatal("expected an error for an undefined items variable")
	}
	var undefined *UndefinedItemsVariableError
	if !errors.As(err, &undefined) {
		t.Fatalf("expected *UndefinedItemsVariableError, got %T: %v", err, err)
	}
}

func TestItemsSpecResolveNonListVariable(t *testing.T) {
	spec := decodeItems(t, "items: not_a_list\n")
	vars := map[string]interface{}{"not_a_list": "just a string"}
	_, err := spec.Resolve(vars)
	if err == nil {
		t.Fatal("expected an error for a variable that is not a list")
	}
	var invalid *InvalidItemsVariableError
	if !errors.As(err, &invalid) {
		t.Fatalf("expected *InvalidItemsVariableError, got %T: %v", err, err)
	}
}

func TestItemsSpecResolveNilIsOneEmptyItem(t *testing.T) {
	var spec *ItemsSpec
	got, err := spec.Resolve(nil)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(got) != 1 || got[0] != "" {
		t.Fatalf("Resolve() on nil spec = %v, want one empty-string item", got)
	}
}

func decodeAnd(t *testing.T, doc string) (*And, error) {
	t.Helper()
	var holder struct {
		And *And `yaml:"and"`
	}
	err := yamlx.Unmarshal("", []byte(doc), &holder)
	return holder.And, err
}

func TestAndErrorsAcceptsEachDocumentedValue(t *testing.T) {
	for _, value := range []ErrorPolicy{ErrorsFail, ErrorsIgnore, ErrorsAbort} {
		and, err := decodeAnd(t, "and:\n  errors: "+string(value)+"\n")
		if err != nil {
			t.Fatalf("and.errors: %s: %v", value, err)
		}
		if and.Errors != value {
			t.Fatalf("Errors = %q, want %q", and.Errors, value)
		}
	}
}

func TestAndErrorsOmittedDefaultsToFail(t *testing.T) {
	and, err := decodeAnd(t, "and:\n  retry: 1\n")
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got := and.Policy(); got != ErrorsFail {
		t.Fatalf("Policy() = %q, want fail", got)
	}
}

func TestAndErrorsRejectsUnknownValue(t *testing.T) {
	_, err := decodeAnd(t, "and:\n  errors: retry\n")
	want := (&InvalidErrorsValueError{Value: "retry"}).Error()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Unmarshal(errors: retry) = %v, want it to contain %q", err, want)
	}
}

func TestAndRejectsRetiredIgnoreErrorsKey(t *testing.T) {
	_, err := decodeAnd(t, "and:\n  ignore_errors: true\n")
	if err == nil {
		t.Fatal("expected and.ignore_errors to be rejected as an unknown field - it was retired by D13 in favour of and.errors")
	}
}

func TestNilAndPolicyDefaultsToFail(t *testing.T) {
	var and *And
	if got := and.Policy(); got != ErrorsFail {
		t.Fatalf("Policy() on nil And = %q, want fail", got)
	}
}
