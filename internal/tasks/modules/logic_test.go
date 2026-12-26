package modules

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/yamlx"
)

func TestItemsDecoding(t *testing.T) {
	t.Run("dictionary", func(t *testing.T) {
		doc := "items: {a: 1, b: 2}\n"

		spec := decodeItems(t, doc)

		if spec.LiteralMap == nil || spec.LiteralMap["a"] != 1 || spec.LiteralMap["b"] != 2 {
			t.Fatalf("LiteralMap = %#v, want {a: 1, b: 2}", spec.LiteralMap)
		}
	})

	t.Run("empty list", func(t *testing.T) {
		doc := "items: []\n"

		spec := decodeItems(t, doc)

		if spec.Literal == nil || len(spec.Literal) != 0 {
			t.Fatalf("Literal = %#v, want a non-nil empty list", spec.Literal)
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

func TestCaptureSize(t *testing.T) {
	bounded := func(limit int) connection.Capture {
		return connection.Capture{Mode: connection.CaptureBounded, Limit: limit}
	}
	for _, tt := range []struct {
		name string
		text string
		want connection.Capture
	}{
		{name: "full", text: "full", want: connection.Capture{Mode: connection.CaptureComplete}},
		{name: "none", text: "none", want: connection.Capture{Mode: connection.CaptureDiscard}},
		{name: "bytes", text: "70000", want: bounded(70000)},
		{name: "kilo", text: "2K", want: bounded(2048)},
		{name: "kibi in mixed case", text: "2kIb", want: bounded(2048)},
		{name: "mega", text: "10M", want: bounded(10485760)},
		{name: "mebi in lower case", text: "10mib", want: bounded(10485760)},
		{name: "giga in lower case", text: "1g", want: bounded(1073741824)},
		{name: "gibi", text: "1GiB", want: bounded(1073741824)},
		{name: "largest count", text: strconv.Itoa(math.MaxInt), want: bounded(math.MaxInt)},
		{name: "largest scaled count", text: strconv.Itoa(math.MaxInt/1024) + "K", want: bounded(math.MaxInt / 1024 * 1024)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseCapture(tt.text)

			if err != nil || got != tt.want {
				t.Errorf("parseCapture(%q) = %+v, %v, want %+v", tt.text, got, err, tt.want)
			}
		})
	}

	for _, tt := range []struct{ name, text string }{
		{name: "empty", text: ""},
		{name: "zero", text: "0"},
		{name: "zero with unit", text: "0K"},
		{name: "negative", text: "-1"},
		{name: "fraction", text: "1.5M"},
		{name: "boolean", text: "true"},
		{name: "spaced unit", text: "1 MiB"},
		{name: "unit without count", text: "MiB"},
		{name: "decimal unit", text: "1KB"},
		{name: "unknown unit", text: "1T"},
		{name: "trailing text", text: "1M2"},
		{name: "conversion overflow", text: strconv.FormatUint(math.MaxInt+1, 10)},
		{name: "multiplication overflow", text: strconv.Itoa(math.MaxInt/1024+1) + "K"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseCapture(tt.text)

			if err == nil {
				t.Errorf("parseCapture(%q) = %+v, want an error", tt.text, got)
			}
		})
	}
}

func TestOutputDecoding(t *testing.T) {
	decode := func(doc string) (*Output, error) {
		var holder struct {
			Output *Output `yaml:"output"`
		}
		err := yamlx.Unmarshal("", []byte(doc), &holder)
		return holder.Output, err
	}
	for _, tt := range []struct {
		name string
		doc  string
		// want is meaningful when set is true.
		want connection.Capture
		set  bool
	}{
		{name: "omitted capture", doc: "output: {}"},
		{name: "explicit full", doc: "output: {capture: full}", want: connection.Capture{Mode: connection.CaptureComplete}, set: true},
		{name: "explicit none", doc: "output: {capture: none}", want: connection.Capture{Mode: connection.CaptureDiscard}, set: true},
		{name: "integer limit", doc: "output: {capture: 8}", want: connection.Capture{Mode: connection.CaptureBounded, Limit: 8}, set: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			output, err := decode(tt.doc)

			if err != nil {
				t.Fatalf("Unmarshal(%q): %v", tt.doc, err)
			}
			if got, set := output.Capture.Resolved(); got != tt.want || set != tt.set {
				t.Errorf("Resolved() = %+v, %v, want %+v, %v", got, set, tt.want, tt.set)
			}
		})
	}

	for _, tt := range []struct{ name, doc, want string }{
		{name: "scalar output", doc: "output: full", want: (&InvalidOutputError{}).Error()},
		{name: "list output", doc: "output: [full]", want: (&InvalidOutputError{}).Error()},
		{name: "null capture", doc: "output: {capture: null}", want: (&InvalidCaptureError{}).Error()},
		{name: "mapping capture", doc: "output: {capture: {bytes: 1}}", want: (&InvalidCaptureError{}).Error()},
		{name: "templated capture", doc: "output: {capture: '{{ .size }}'}", want: (&InvalidCaptureError{}).Error()},
		{name: "unknown key", doc: "output: {captur: full}", want: "captur"},
		{name: "null sensitivity", doc: "output: {sensitive: null}", want: (&InvalidSensitiveError{}).Error()},
		{name: "quoted sensitivity", doc: "output: {sensitive: 'true'}", want: (&InvalidSensitiveError{}).Error()},
		{name: "templated sensitivity", doc: "output: {sensitive: '{{ .hide }}'}", want: (&InvalidSensitiveError{}).Error()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := decode(tt.doc)

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Unmarshal(%q) = %v, want an error containing %q", tt.doc, err, tt.want)
			}
		})
	}
}
