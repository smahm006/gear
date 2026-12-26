// Package templatex renders module parameters through text/template and
// evaluates task conditions against a whitelisted function set.
package templatex

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"text/template"
	"text/template/parse"
)

// Render renders text against vars using text/template, so characters
// meaningful to a remote config file (&, <, >) reach the host unescaped.
// An undefined variable fails the render rather than producing
// "<no value>".
func Render(text string, vars map[string]interface{}) (string, error) {
	trees, err := parseText("template", text)
	if err != nil {
		return "", err
	}
	return render(text, trees, vars)
}

func parseText(name, text string) (map[string]*parse.Tree, error) {
	return parse.Parse(name, text, "{{", "}}", helpers, specialForms)
}

// ValidateSyntax parses text without resolving it against any variables,
// so a caller that only renders it later - per-host, once the value it
// needs actually exists - can still reject a malformed template (an
// unmatched "{{", for instance) at load time.
func ValidateSyntax(text string) error {
	_, err := parseText("template", text)
	return err
}

func render(text string, trees map[string]*parse.Tree, vars map[string]any) (string, error) {
	tmpl := template.New("template").Option("missingkey=error").Funcs(helpers).Funcs(template.FuncMap{"defined": definedFunc(vars)})
	for name, tree := range trees {
		if _, err := tmpl.AddParseTree(name, tree); err != nil {
			return "", err
		}
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, vars); err != nil {
		// text/template exposes the failing action only in its execution
		// diagnostic. Inspect that path alone, preserving lazy branches and
		// the original error for anything other than a missing field.
		if _, tail, ok := strings.Cut(err.Error(), " at <."); ok {
			if path, _, ok := strings.Cut(tail, ">: map has no entry for key "); ok {
				_, lookup_err := lookupField(vars, strings.Split(path, "."))
				var unavailable *UnavailableSkippedFieldError
				var undefined *UndefinedPathError
				switch {
				case errors.As(lookup_err, &unavailable):
					err = unavailable
				case errors.As(lookup_err, &undefined):
					err = undefined
				}
			}
		}
		return "", fmt.Errorf("rendering %q: %w", text, err)
	}
	return buf.String(), nil
}
