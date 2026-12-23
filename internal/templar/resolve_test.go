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
		{name: "native bool literal", expr: "{{ true }}", want: true},
		{name: "native int literal", expr: "{{ 8 }}", want: int64(8)},
		{name: "bool field reference", expr: "{{ .flag }}", want: true},
		{name: "int field reference", expr: "{{ .count }}", want: int64(8)},
		{name: "list field reference, nested container preserved", expr: "{{ .list }}", want: []interface{}{"x", "y"}},
		{name: "map field reference, nested container preserved", expr: "{{ .mapped }}", want: map[string]interface{}{"a": int64(1)}},
		{name: "explicit null field reference", expr: "{{ .n }}", want: nil},
		{name: "whole-context dot", expr: "{{ . }}", want: vars},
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
	native_true, err := Resolve("{{ true }}", vars)
	if err != nil {
		t.Fatalf("Resolve(native true): %v", err)
	}
	if native_true != true {
		t.Errorf("native true = %#v, want bool true", native_true)
	}

	quoted_true, err := Resolve("true", vars)
	if err != nil {
		t.Fatalf("Resolve(quoted true): %v", err)
	}
	if quoted_true != "true" {
		t.Errorf("quoted true = %#v, want string \"true\"", quoted_true)
	}

	native_eight, err := Resolve("{{ 8 }}", vars)
	if err != nil {
		t.Fatalf("Resolve(native 8): %v", err)
	}
	if native_eight != int64(8) {
		t.Errorf("native 8 = %#v, want int64 8", native_eight)
	}

	quoted_eight, err := Resolve("8", vars)
	if err != nil {
		t.Fatalf("Resolve(quoted 8): %v", err)
	}
	if quoted_eight != "8" {
		t.Errorf("quoted 8 = %#v, want string \"8\"", quoted_eight)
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
	if _, is_string := got.(string); !is_string {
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

func TestResolveUnavailableSkippedFieldIsDistinctFromUndefined(t *testing.T) {
	vars := map[string]interface{}{
		"cpu": map[string]interface{}{"skipped": true, "skip_reason": "condition", "changed": false, "failed": false},
	}
	_, err := Resolve("{{ .cpu.out }}", vars)
	if err == nil {
		t.Fatal("Resolve(.cpu.out): expected an error, got none")
	}
	var unavailable *UnavailableSkippedFieldError
	if !errors.As(err, &unavailable) {
		t.Fatalf("Resolve(.cpu.out) on a skipped result: got %T %v, want *UnavailableSkippedFieldError", err, err)
	}
	if unavailable.Path != "cpu.out" {
		t.Errorf("Path = %q, want %q", unavailable.Path, "cpu.out")
	}

	// A present field on the same skipped result resolves normally - only
	// the missing ones are reinterpreted.
	skipped, err := Resolve("{{ .cpu.skipped }}", vars)
	if err != nil {
		t.Fatalf("Resolve(.cpu.skipped): %v", err)
	}
	if skipped != true {
		t.Errorf("Resolve(.cpu.skipped) = %v, want true", skipped)
	}

	// A missing field on an ordinary mapping with no skipped marker stays
	// an ordinary UndefinedPathError.
	var undefined *UndefinedPathError
	_, err = Resolve("{{ .gear_facts.missing }}", map[string]interface{}{"gear_facts": map[string]interface{}{"os_type": "linux"}})
	if !errors.As(err, &undefined) {
		t.Fatalf("Resolve on an ordinary mapping: got %T %v, want *UndefinedPathError", err, err)
	}
}

// TestResolveUnavailableDiagnosticIsConsistentAcrossSkipCauses proves
// D38's "the same unavailable-output diagnostic for different skip
// causes" - a condition skip, a check-mode preview and an empty-items
// skip all report the identical UnavailableSkippedFieldError shape for a
// missing module output.
func TestResolveUnavailableDiagnosticIsConsistentAcrossSkipCauses(t *testing.T) {
	for _, reason := range []string{"condition", "check_mode", "empty_items"} {
		t.Run(reason, func(t *testing.T) {
			vars := map[string]interface{}{
				"cpu": map[string]interface{}{"skipped": true, "skip_reason": reason, "changed": false, "failed": false},
			}
			_, err := Resolve("{{ .cpu.out }}", vars)
			var unavailable *UnavailableSkippedFieldError
			if !errors.As(err, &unavailable) || unavailable.Path != "cpu.out" {
				t.Fatalf("skip_reason=%s: Resolve(.cpu.out) = %T %v, want *UnavailableSkippedFieldError for cpu.out", reason, err, err)
			}
		})
	}
}

// TestResolveUnavailableDiagnosticIgnoresStaleSaveContents proves the
// diagnostic reads only the current value under a save name - a stale
// save replaced by a later skip (D17's "later assignment replaces
// earlier") never leaves a prior real rc/out/err reachable, nor does its
// absence change which error a missing field now reports.
func TestResolveUnavailableDiagnosticIgnoresStaleSaveContents(t *testing.T) {
	// The first run's real result would have carried rc/out/err; D18's
	// whole-value replace means none of that survives once "cpu" is
	// reassigned to a later skip under the same name.
	vars := map[string]interface{}{
		"cpu": map[string]interface{}{"skipped": true, "skip_reason": "check_mode", "check_mode": true, "changed": false, "failed": false},
	}
	_, err := Resolve("{{ .cpu.out }}", vars)
	var unavailable *UnavailableSkippedFieldError
	if !errors.As(err, &unavailable) || unavailable.Path != "cpu.out" {
		t.Fatalf("Resolve(.cpu.out) after a stale save was replaced = %T %v, want *UnavailableSkippedFieldError for cpu.out", err, err)
	}
}

// TestResolveTagFilteredAbsenceIsOrdinaryUndefined proves a save whose
// producing task never ran at all - filtered out by tags, so it was never
// even skipped - is a plain UndefinedPathError for the save name itself,
// never the skipped-field diagnostic D38 reserves for a task that did run
// (or was itself skipped) and left a known result shape behind.
func TestResolveTagFilteredAbsenceIsOrdinaryUndefined(t *testing.T) {
	vars := map[string]interface{}{}
	_, err := Resolve("{{ .cpu.out }}", vars)
	var undefined *UndefinedPathError
	if !errors.As(err, &undefined) {
		t.Fatalf("Resolve(.cpu.out) with no save at all = %T %v, want *UndefinedPathError for cpu itself", err, err)
	}
	if undefined.Path != "cpu" {
		t.Errorf("Path = %q, want %q - the whole save is missing, not just one of its fields", undefined.Path, "cpu")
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
		{expr: `{{ defined "gear_facts.os_release_minor" }}`, want: true}, // present, null
		{expr: `{{ defined "gear_facts.missing" }}`, want: false},         // missing dotted path
		{expr: `{{ defined "disabled" }}`, want: true},                    // present, false
		{expr: `{{ defined "zero" }}`, want: true},                        // present, zero
		{expr: `{{ defined "empty" }}`, want: true},                       // present, empty string
		{expr: `{{ defined "nope" }}`, want: false},                       // missing top-level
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

func TestExpressionAgreement(t *testing.T) {
	vars := map[string]any{"results": []any{map[string]any{"out": "ok"}}, "ports": []any{80}, "password": nil}
	for _, expr := range []string{
		`eq (index .results 0).out "ok"`,
		`contains .ports 80`,
		`lt 9007199254740992 9007199254740993`,
		`ne 9007199254740992 9007199254740993`,
		`or false true .missing`,
		`eq 2 1 2`,
		`and (defined "password") (eq .password nil)`,
		`eq (int "008") (add 6 2)`,
		`eq (div (float 7) 2) 3.5`,
		`eq (string (bool "true")) "true"`,
		`eq (sub (mul 3 4) 2) (max 10 (min 11 9))`,
		`eq (mod 7 3) 1`,
		`eq (ceil 1.5) (floor 2.5)`,
		`eq (round -2.5) -3`,
		`eq (" a " | trim_start | upper | trim_end) "A"`,
		`eq (" A " | trim | lower) "a"`,
		`eq (join (split "web-db" "-") ",") "web,db"`,
		`eq (replace "web-db" "-" ".") "web.db"`,
		`and (starts_with "web-db" "web") (ends_with "web-db" "db")`,
		`eq (len .ports) 1`,
	} {
		t.Run(expr, func(t *testing.T) {
			text := "{{ " + expr + " }}"
			if got, err := Resolve(text, vars); err != nil || got != true {
				t.Errorf("Resolve(%q) = %v, %v, want true", expr, got, err)
			}
			if got, err := Render(text, vars); err != nil || got != "true" {
				t.Errorf("Render(%q) = %v, %v, want true", expr, got, err)
			}
			if !evalCondition(t, expr, vars) {
				t.Errorf("Eval(%q) = false, want true", expr)
			}
		})
	}
}

func TestRejectUnapprovedFunctionsBeforeEvaluation(t *testing.T) {
	for _, text := range []string{`prefix {{ printf "%d" 1 }}`, `{{ or true (call .f) }}`, `{{ isdefined "x" }}`} {
		if _, err := Resolve(text, nil); err == nil {
			t.Errorf("Resolve(%q) succeeded", text)
		}
		if _, err := Render(text, nil); err == nil {
			t.Errorf("Render(%q) succeeded", text)
		}
	}
}

func TestConditionRequiresNativeBoolean(t *testing.T) {
	cond, err := ParseCondition(".value")
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"true", "false"} {
		_, err := cond.Eval(map[string]any{"value": value})
		var non_bool *NonBooleanResultError
		if !errors.As(err, &non_bool) {
			t.Errorf("Eval(%q) error = %v, want NonBooleanResultError", value, err)
		}
	}
}

func TestSkippedResultTypoIsUndefined(t *testing.T) {
	vars := map[string]any{"cpu": map[string]any{"skipped": true, "skip_reason": "condition"}}
	_, err := Resolve("{{ .cpu.typo }}", vars)
	var undefined *UndefinedPathError
	if !errors.As(err, &undefined) {
		t.Errorf("typo error = %v, want UndefinedPathError", err)
	}
}
