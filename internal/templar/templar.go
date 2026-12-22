// Package templar renders module parameters through text/template and
// evaluates task conditions against a whitelisted function set.
package templar

import (
	"bytes"
	"fmt"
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

func render(text string, trees map[string]*parse.Tree, vars map[string]any) (string, error) {
	tmpl := template.New("template").Option("missingkey=error").Funcs(helpers).Funcs(template.FuncMap{"defined": definedFunc(vars)})
	for name, tree := range trees {
		if _, err := tmpl.AddParseTree(name, tree); err != nil {
			return "", err
		}
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, vars); err != nil {
		return "", fmt.Errorf("rendering %q: %w", text, err)
	}
	return buf.String(), nil
}
