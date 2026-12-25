package modules

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestItemsDecoding(t *testing.T) {
	t.Run("dictionary", func(t *testing.T) {
		doc := "items: {a: 1, b: 2}\n"

		spec := decodeItems(t, doc)

		if spec.LiteralMap == nil || spec.LiteralMap["a"] != 1 || spec.LiteralMap["b"] != 2 {
			t.Fatalf("LiteralMap = %#v, want {a: 1, b: 2}", spec.LiteralMap)
		}
	})

	t.Run("empty dictionary", func(t *testing.T) {
		doc := "items: {}\n"

		spec := decodeItems(t, doc)

		if spec.LiteralMap == nil || len(spec.LiteralMap) != 0 {
			t.Fatalf("LiteralMap = %#v, want a non-nil empty mapping distinct from an omitted source", spec.LiteralMap)
		}
	})

	t.Run("null", func(t *testing.T) {
		// A pointer field never calls UnmarshalYAML for an explicit null,
		// so it matches an omitted with.items.
		doc := "items: null\n"

		spec, err := decodeItemsErr(t, doc)

		if err != nil || spec != nil {
			t.Fatalf("decodeItemsErr(items: null) = %v, %v, want a nil spec and no error", spec, err)
		}
	})

	t.Run("number", func(t *testing.T) {
		doc := "items: 8\n"

		_, err := decodeItemsErr(t, doc)

		if err == nil {
			t.Fatal("expected items: 8 to be rejected - a number is never a valid items source")
		}
	})
}

func TestAndDecoding(t *testing.T) {
	t.Run("explicit fail", func(t *testing.T) {
		doc := "and:\n  errors: " + string(ErrorsFail) + "\n"

		and, err := decodeAnd(t, doc)

		if err != nil {
			t.Fatalf("decodeAnd(%q): %v", doc, err)
		}
		if and.Errors != ErrorsFail {
			t.Errorf("Errors = %q, want %q", and.Errors, ErrorsFail)
		}
	})

	t.Run("zero retry", func(t *testing.T) {
		doc := "and:\n  retry: 0\n"

		and, err := decodeAnd(t, doc)

		if err != nil {
			t.Fatalf("decodeAnd(%q): %v", doc, err)
		}
		if and.Retry != 0 {
			t.Errorf("Retry = %d, want 0", and.Retry)
		}
	})

	t.Run("one retry with defaults", func(t *testing.T) {
		doc := "and:\n  retry: 1\n"

		and, err := decodeAnd(t, doc)

		if err != nil {
			t.Fatalf("decodeAnd(%q): %v", doc, err)
		}
		if and.Retry != 1 {
			t.Errorf("Retry = %d, want 1", and.Retry)
		}
		if got := and.Policy(); got != ErrorsFail {
			t.Errorf("Policy() = %q, want fail", got)
		}
		if got := and.EffectiveDelay(); got != defaultDelay {
			t.Errorf("EffectiveDelay() = %v, want %v", got, defaultDelay)
		}
	})
}

func TestAndRejectsInvalidInput(t *testing.T) {
	overflow := int64(maxDelaySeconds) + 1
	for _, tt := range []struct {
		name string
		doc  string
		// want is the typed error message, empty when any error will do.
		want string
	}{
		{name: "unknown errors value", doc: "and:\n  errors: retry\n", want: (&InvalidErrorsValueError{Value: "retry"}).Error()},
		{name: "retired ignore_errors key", doc: "and:\n  ignore_errors: true\n"},
		{name: "negative retry", doc: "and:\n  retry: -1\n", want: (&InvalidRetryValueError{Value: -1}).Error()},
		{name: "fractional retry", doc: "and:\n  retry: 2.5\n"},
		{name: "negative delay", doc: "and:\n  retry: 1\n  delay: -1\n", want: (&InvalidDelayValueError{Value: -1}).Error()},
		{name: "fractional delay", doc: "and:\n  retry: 1\n  delay: 2.5\n"},
		{
			name: "overflowing delay",
			doc:  fmt.Sprintf("and:\n  retry: 1\n  delay: %d\n", overflow),
			want: (&InvalidDelayValueError{Value: int(overflow)}).Error(),
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			doc := tt.doc

			_, err := decodeAnd(t, doc)

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("decodeAnd(%q) = %v, want an error containing %q", doc, err, tt.want)
			}
		})
	}
}

func TestAndEffectiveDelay(t *testing.T) {
	t.Run("explicit", func(t *testing.T) {
		and, err := decodeAnd(t, "and:\n  retry: 1\n  delay: 10\n")
		if err != nil {
			t.Fatalf("decodeAnd: %v", err)
		}

		got := and.EffectiveDelay()

		if and.Delay != 10 {
			t.Errorf("Delay = %d, want 10", and.Delay)
		}
		if got != 10*time.Second {
			t.Errorf("EffectiveDelay() = %v, want 10s", got)
		}
	})

	t.Run("nil", func(t *testing.T) {
		var and *And

		policy, delay := and.Policy(), and.EffectiveDelay()

		if policy != ErrorsFail {
			t.Errorf("Policy() on nil And = %q, want fail", policy)
		}
		if delay != 0 {
			t.Errorf("EffectiveDelay() on nil And = %v, want 0", delay)
		}
	})

	t.Run("no retry", func(t *testing.T) {
		and, err := decodeAnd(t, "and:\n  errors: ignore\n")
		if err != nil {
			t.Fatalf("decodeAnd: %v", err)
		}

		got := and.EffectiveDelay()

		if got != 0 {
			t.Errorf("EffectiveDelay() with no retry = %v, want 0", got)
		}
	})

	t.Run("explicit zero", func(t *testing.T) {
		and, err := decodeAnd(t, "and: {retry: 2, delay: 0}\n")
		if err != nil {
			t.Fatalf("decodeAnd: %v", err)
		}

		got := and.EffectiveDelay()

		if got != 0 {
			t.Errorf("EffectiveDelay() = %v, want zero", got)
		}
	})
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

func TestAndDelayRequiresRetry(t *testing.T) {
	_, err := decodeAnd(t, "and:\n  delay: 10\n")
	want := (&DelayRequiresRetryError{}).Error()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Unmarshal(delay: 10, no retry) = %v, want it to contain %q", err, want)
	}
}
