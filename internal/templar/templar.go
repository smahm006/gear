// Package templar renders module parameters through text/template and
// evaluates task conditions against a whitelisted function set.
package templar

import (
	"bytes"
	"fmt"
	"text/template"
)

// Render renders text against vars using text/template, so characters
// meaningful to a remote config file (&, <, >) reach the host unescaped.
// An undefined variable fails the render rather than producing
// "<no value>".
func Render(text string, vars map[string]interface{}) (string, error) {
	tmpl, err := template.New("template").Option("missingkey=error").Funcs(templateFuncs(vars)).Parse(text)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, vars); err != nil {
		return "", fmt.Errorf("rendering %q: %w", text, err)
	}
	return buf.String(), nil
}
