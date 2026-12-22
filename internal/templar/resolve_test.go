package templar

import (
	"errors"
	"reflect"
	"testing"
)

func TestResolvePreservesNativeTypesForSingleExpressions(t *testing.T) {
	vars := map[string]interface{}{
		"flag":   true,
		"count":  int64(8),
		"list":   []interface{}{"x", "y"},
		"mapped": map[string]interface{}{"a": int64(1)},
		"n":      nil,
	}
	tests := []struct {
		name string
		expr string
		want any
	}{
		{"native bool literal", "{{ true }}", true},
		{"native int literal", "{{ 8 }}", int64(8)},
		{"bool field reference", "{{ .flag }}", true},
		{"int field reference", "{{ .count }}", int64(8)},
		{"list field reference, nested container preserved", "{{ .list }}", []interface{}{"x", "y"}},
		{"map field reference, nested container preserved", "{{ .mapped }}", map[string]interface{}{"a": int64(1)}},
		{"explicit null field reference", "{{ .n }}", nil},
		{"whole-context dot", "{{ . }}", vars},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Resolve(tc.expr, vars)
			if err != nil {
				t.Fatalf("Resolve(%q): %v", tc.expr, err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Resolve(%q) = %#v (%T), want %#v (%T)", tc.expr, got, got, tc.want, tc.want)
			}
		})
	}
}

func TestResolveQuotedVersusNativeTrueAndEight(t *testing.T) {
	vars := map[string]interface{}{}
	nativeTrue, err := Resolve("{{ true }}", vars)
	if err != nil {
		t.Fatalf("Resolve(native true): %v", err)
	}
	if nativeTrue != true {
		t.Errorf("native true = %#v, want bool true", nativeTrue)
	}

	quotedTrue, err := Resolve("true", vars)
	if err != nil {
		t.Fatalf("Resolve(quoted true): %v", err)
	}
	if quotedTrue != "true" {
		t.Errorf("quoted true = %#v, want string \"true\"", quotedTrue)
	}

	nativeEight, err := Resolve("{{ 8 }}", vars)
	if err != nil {
		t.Fatalf("Resolve(native 8): %v", err)
	}
	if nativeEight != int64(8) {
		t.Errorf("native 8 = %#v, want int64 8", nativeEight)
	}

	quotedEight, err := Resolve("8", vars)
	if err != nil {
		t.Fatalf("Resolve(quoted 8): %v", err)
	}
	if quotedEight != "8" {
		t.Errorf("quoted 8 = %#v, want string \"8\"", quotedEight)
	}
}

func TestResolveLeadingZeroIsGoOctalNotYAML(t *testing.T) {
	// A typed numeric literal follows Go's own number syntax (D26), not
	// YAML's: "0755" written directly in a typed expression is Go's legacy
	// octal literal, 493 decimal. The equivalent YAML string "0755" used as
	// a textual parameter (e.g. a shell command) is unaffected - Render never
	// reinterprets it.
	got, err := Resolve("{{ 0755 }}", map[string]interface{}{})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got != int64(493) {
		t.Errorf("Resolve(0755) = %#v, want int64 493", got)
	}

	text, err := Render("0755", map[string]interface{}{})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if text != "0755" {
		t.Errorf("Render(0755) = %q, want unchanged %q", text, "0755")
	}
}

func TestResolveFloatLiteralStaysFloat(t *testing.T) {
	got, err := Resolve("{{ 8.0 }}", map[string]interface{}{})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got != float64(8) {
		t.Errorf("Resolve(8.0) = %#v (%T), want float64 8", got, got)
	}
}

func TestResolveLiteralEmbeddedTemplateIsNotReparsed(t *testing.T) {
	// A quoted string literal that itself looks like a template must come
	// back verbatim - Resolve must never feed its own output back through
	// the template engine.
	got, err := Resolve(`{{ "{{ .not_a_var }}" }}`, map[string]interface{}{})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	want := "{{ .not_a_var }}"
	if got != want {
		t.Errorf("Resolve = %#v, want %q", got, want)
	}
}

func TestResolveMixedTextRendersAsString(t *testing.T) {
	vars := map[string]interface{}{"workers": int64(5)}
	got, err := Resolve("Workers: {{ .workers }}", vars)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got != "Workers: 5" {
		t.Errorf("Resolve = %#v, want %q", got, "Workers: 5")
	}
	if _, isString := got.(string); !isString {
		t.Errorf("Resolve of mixed text returned %T, want string", got)
	}
}

func TestResolvePlainTextIsItsOwnString(t *testing.T) {
	got, err := Resolve("hello", map[string]interface{}{})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got != "hello" {
		t.Errorf("Resolve = %#v, want %q", got, "hello")
	}
}

func TestResolveDottedPaths(t *testing.T) {
	vars := map[string]interface{}{
		"gear_facts": map[string]interface{}{
			"os_type": "linux",
			"arch":    "x86_64",
		},
	}
	got, err := Resolve("{{ .gear_facts.arch }}", vars)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got != "x86_64" {
		t.Errorf("Resolve = %#v, want %q", got, "x86_64")
	}
}

func TestResolveNullVersusUndefined(t *testing.T) {
	vars := map[string]interface{}{"present": nil}

	null, err := Resolve("{{ .present }}", vars)
	if err != nil {
		t.Fatalf("Resolve(present null): %v", err)
	}
	if null != nil {
		t.Errorf("Resolve(present null) = %#v, want nil", null)
	}

	_, err = Resolve("{{ .absent }}", vars)
	if err == nil {
		t.Fatal("Resolve(absent): expected an error, got none")
	}
	var undefined *UndefinedPathError
	if !errors.As(err, &undefined) {
		t.Fatalf("Resolve(absent): got %T %v, want *UndefinedPathError", err, err)
	}
	if undefined.Path != "absent" {
		t.Errorf("UndefinedPathError.Path = %q, want %q", undefined.Path, "absent")
	}
}

func TestResolveUndefinedNestedPath(t *testing.T) {
	vars := map[string]interface{}{"gear_facts": map[string]interface{}{"os_type": "linux"}}
	_, err := Resolve("{{ .gear_facts.missing }}", vars)
	if err == nil {
		t.Fatal("expected an error for a missing nested path, got none")
	}
	var undefined *UndefinedPathError
	if !errors.As(err, &undefined) {
		t.Fatalf("got %T %v, want *UndefinedPathError", err, err)
	}
	if undefined.Path != "gear_facts.missing" {
		t.Errorf("Path = %q, want %q", undefined.Path, "gear_facts.missing")
	}
}

func TestResolveContextualLookupErrorOnNonMapping(t *testing.T) {
	vars := map[string]interface{}{"hostname": "web01"}
	_, err := Resolve("{{ .hostname.arch }}", vars)
	if err == nil {
		t.Fatal("expected a contextual lookup error, got none")
	}
	var undefined *UndefinedPathError
	if errors.As(err, &undefined) {
		t.Fatalf("got *UndefinedPathError, want a type-mismatch error distinct from a missing path: %v", err)
	}
}

func TestResolveDefinedDistinguishesMissingFromFalsyPresent(t *testing.T) {
	vars := map[string]interface{}{
		"gear_facts": map[string]interface{}{
			"os_release_minor": nil,
		},
		"disabled": false,
		"zero":     int64(0),
		"empty":    "",
	}
	tests := []struct {
		expr string
		want bool
	}{
		{`{{ defined "gear_facts.os_release_minor" }}`, true}, // present, null
		{`{{ defined "gear_facts.missing" }}`, false},         // missing dotted path
		{`{{ defined "disabled" }}`, true},                    // present, false
		{`{{ defined "zero" }}`, true},                        // present, zero
		{`{{ defined "empty" }}`, true},                       // present, empty string
		{`{{ defined "nope" }}`, false},                       // missing top-level
	}
	for _, tc := range tests {
		t.Run(tc.expr, func(t *testing.T) {
			got, err := Resolve(tc.expr, vars)
			if err != nil {
				t.Fatalf("Resolve(%q): %v", tc.expr, err)
			}
			if got != tc.want {
				t.Errorf("Resolve(%q) = %#v, want %v", tc.expr, got, tc.want)
			}
		})
	}
}

func TestResolveShortCircuitGuardAvoidsAbsentField(t *testing.T) {
	// "and" short-circuits: once (defined "cpu") is false, .cpu.changed is
	// never evaluated, so a guarded absent field never raises an undefined
	// variable error. Without laziness this would fail evaluating
	// .cpu.changed before "and" ever runs.
	vars := map[string]interface{}{}
	got, err := Resolve(`{{ and (defined "cpu") (eq .cpu.changed true) }}`, vars)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got != false {
		t.Errorf("Resolve = %#v, want false", got)
	}
}

func TestResolveIncompatibleComparisonsFail(t *testing.T) {
	_, err := Resolve(`{{ eq 1 "1" }}`, map[string]interface{}{})
	if err == nil {
		t.Fatal("expected an error for an incompatible comparison, got none")
	}
	var incompatible *IncompatibleComparisonError
	if !errors.As(err, &incompatible) {
		t.Fatalf("got %T %v, want *IncompatibleComparisonError", err, err)
	}
}

func TestResolveDisallowedFunctionsRejected(t *testing.T) {
	tests := []string{
		`{{ slice .list 0 1 }}`,
		`{{ printf "%d" 1 }}`,
		`{{ call .f }}`,
	}
	for _, expr := range tests {
		t.Run(expr, func(t *testing.T) {
			_, err := Resolve(expr, map[string]interface{}{"list": []interface{}{1}})
			if err == nil {
				t.Fatalf("Resolve(%q): expected an error, got none", expr)
			}
		})
	}
}

func TestResolveRejectsVariableAssignment(t *testing.T) {
	_, err := Resolve("{{ $x := 1 }}", map[string]interface{}{})
	if err == nil {
		t.Fatal("expected an error for variable assignment, got none")
	}
	var disallowed *DisallowedConstructError
	if !errors.As(err, &disallowed) {
		t.Fatalf("got %T %v, want *DisallowedConstructError", err, err)
	}
}

func TestResolvePipelineThroughWhitelistedFunctions(t *testing.T) {
	vars := map[string]interface{}{"hostname": "web01", "needle": "web"}
	got, err := Resolve(`{{ contains .hostname .needle }}`, vars)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got != true {
		t.Errorf("Resolve = %#v, want true", got)
	}
}
