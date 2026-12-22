package modules

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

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

func TestAndRetryAcceptsZeroAndPositive(t *testing.T) {
	for _, n := range []int{0, 1, 5, 100} {
		and, err := decodeAnd(t, fmt.Sprintf("and:\n  retry: %d\n", n))
		if err != nil {
			t.Fatalf("retry: %d: %v", n, err)
		}
		if and.Retry != n {
			t.Fatalf("Retry = %d, want %d", and.Retry, n)
		}
	}
}

func TestAndRetryRejectsNegative(t *testing.T) {
	_, err := decodeAnd(t, "and:\n  retry: -1\n")
	want := (&InvalidRetryValueError{Value: -1}).Error()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Unmarshal(retry: -1) = %v, want it to contain %q", err, want)
	}
}

func TestAndRetryRejectsFractionalCount(t *testing.T) {
	_, err := decodeAnd(t, "and:\n  retry: 2.5\n")
	if err == nil {
		t.Fatal("expected and.retry: 2.5 to be rejected - retry is an integer attempt count")
	}
}

func TestAndDelayRequiresRetry(t *testing.T) {
	_, err := decodeAnd(t, "and:\n  delay: 10\n")
	want := (&DelayRequiresRetryError{}).Error()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Unmarshal(delay: 10, no retry) = %v, want it to contain %q", err, want)
	}
}

func TestAndDelayWithRetryIsAccepted(t *testing.T) {
	and, err := decodeAnd(t, "and:\n  retry: 1\n  delay: 10\n")
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if and.Delay != 10 {
		t.Fatalf("Delay = %d, want 10", and.Delay)
	}
}

func TestAndDelayRejectsNegative(t *testing.T) {
	_, err := decodeAnd(t, "and:\n  retry: 1\n  delay: -1\n")
	want := (&InvalidDelayValueError{Value: -1}).Error()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Unmarshal(delay: -1) = %v, want it to contain %q", err, want)
	}
}

func TestAndDelayRejectsFractionalSeconds(t *testing.T) {
	_, err := decodeAnd(t, "and:\n  retry: 1\n  delay: 2.5\n")
	if err == nil {
		t.Fatal("expected and.delay: 2.5 to be rejected - delay is whole seconds")
	}
}

func TestAndDelayRejectsOverflow(t *testing.T) {
	overflow := int64(maxDelaySeconds) + 1
	_, err := decodeAnd(t, fmt.Sprintf("and:\n  retry: 1\n  delay: %d\n", overflow))
	want := (&InvalidDelayValueError{Value: int(overflow)}).Error()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Unmarshal(delay: overflow) = %v, want it to contain %q", err, want)
	}
}

func TestAndEffectiveDelayDefaultsToOneSecond(t *testing.T) {
	and, err := decodeAnd(t, "and:\n  retry: 1\n")
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got := and.EffectiveDelay(); got != defaultDelay {
		t.Fatalf("EffectiveDelay() = %v, want %v", got, defaultDelay)
	}
}

func TestAndEffectiveDelayUsesExplicitValue(t *testing.T) {
	and, err := decodeAnd(t, "and:\n  retry: 1\n  delay: 10\n")
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got := and.EffectiveDelay(); got != 10*time.Second {
		t.Fatalf("EffectiveDelay() = %v, want 10s", got)
	}
}

func TestAndEffectiveDelayIsZeroWithoutRetry(t *testing.T) {
	var and *And
	if got := and.EffectiveDelay(); got != 0 {
		t.Fatalf("EffectiveDelay() on nil And = %v, want 0", got)
	}
	and2, err := decodeAnd(t, "and:\n  errors: ignore\n")
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got := and2.EffectiveDelay(); got != 0 {
		t.Fatalf("EffectiveDelay() with no retry = %v, want 0", got)
	}
}

func TestAndExplicitZeroDelay(t *testing.T) {
	and, err := decodeAnd(t, "and: {retry: 2, delay: 0}\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := and.EffectiveDelay(); got != 0 {
		t.Errorf("EffectiveDelay() = %v, want zero", got)
	}
}
