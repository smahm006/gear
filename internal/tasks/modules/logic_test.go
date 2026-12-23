package modules

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/yamlx"
)

func decodeItems(t *testing.T, doc string) *ItemsSpec {
	t.Helper()
	holder, err := decodeItemsErr(t, doc)
	if err != nil {
		t.Fatalf("Unmarshal(%q): %v", doc, err)
	}
	return holder
}

func decodeItemsErr(t *testing.T, doc string) (*ItemsSpec, error) {
	t.Helper()
	var holder struct {
		Items *ItemsSpec `yaml:"items"`
	}
	err := yamlx.Unmarshal("", []byte(doc), &holder)
	return holder.Items, err
}

func TestItemsSpecUnmarshalInlineList(t *testing.T) {
	spec := decodeItems(t, "items: [a, b, c]\n")
	if spec.VarName != "" {
		t.Fatalf("VarName = %q, want empty for an inline list", spec.VarName)
	}
	want := []interface{}{"a", "b", "c"}
	if len(spec.Literal) != len(want) {
		t.Fatalf("Literal = %v, want %v", spec.Literal, want)
	}
	for i := range want {
		if spec.Literal[i] != want[i] {
			t.Errorf("Literal[%d] = %v, want %v", i, spec.Literal[i], want[i])
		}
	}
}

func TestItemsSpecUnmarshalInlineEmptyList(t *testing.T) {
	spec := decodeItems(t, "items: []\n")
	if spec.Literal == nil || len(spec.Literal) != 0 {
		t.Fatalf("Literal = %#v, want a non-nil empty list distinct from an omitted source", spec.Literal)
	}
}

func TestItemsSpecUnmarshalInlineDictionary(t *testing.T) {
	spec := decodeItems(t, "items: {a: 1, b: 2}\n")
	if spec.LiteralMap == nil || spec.LiteralMap["a"] != 1 || spec.LiteralMap["b"] != 2 {
		t.Fatalf("LiteralMap = %#v, want {a: 1, b: 2}", spec.LiteralMap)
	}
}

func TestItemsSpecUnmarshalInlineEmptyDictionary(t *testing.T) {
	spec := decodeItems(t, "items: {}\n")
	if spec.LiteralMap == nil || len(spec.LiteralMap) != 0 {
		t.Fatalf("LiteralMap = %#v, want a non-nil empty mapping distinct from an omitted source", spec.LiteralMap)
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

func TestItemsSpecUnmarshalDottedVariablePath(t *testing.T) {
	spec := decodeItems(t, "items: some.nested.list\n")
	if spec.VarName != "some.nested.list" {
		t.Fatalf("VarName = %q, want %q", spec.VarName, "some.nested.list")
	}
}

func TestItemsSpecUnmarshalNullBehavesLikeOmitted(t *testing.T) {
	// A pointer field never calls UnmarshalYAML for an explicit null -
	// the same as with.items being absent entirely, not a rejected
	// source.
	spec, err := decodeItemsErr(t, "items: null\n")
	if err != nil || spec != nil {
		t.Fatalf("decodeItemsErr(items: null) = %v, %v, want a nil spec and no error", spec, err)
	}
}

func TestItemsSpecUnmarshalRejectsScalarNumber(t *testing.T) {
	_, err := decodeItemsErr(t, "items: 8\n")
	if err == nil {
		t.Fatal("expected items: 8 to be rejected - a number is never a valid items source")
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
