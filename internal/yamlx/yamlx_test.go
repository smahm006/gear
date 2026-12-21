package yamlx

import (
	"errors"
	"strings"
	"testing"
)

type nameOnly struct {
	Name string `yaml:"name"`
}

func TestUnmarshalUnknownKeyRejected(t *testing.T) {
	data := []byte("name: foo\nignore_erros: bar\n")
	var v nameOnly
	err := Unmarshal("playbook.yml", data, &v)
	if err == nil {
		t.Fatal("expected an error for an unknown key, got nil")
	}
	var yerr *Error
	if !errors.As(err, &yerr) {
		t.Fatalf("expected *Error, got %T: %v", err, err)
	}
	if yerr.Path != "playbook.yml" {
		t.Errorf("Path = %q, want %q", yerr.Path, "playbook.yml")
	}
	if yerr.Line != 2 {
		t.Errorf("Line = %d, want 2", yerr.Line)
	}
	if yerr.Column != 1 {
		t.Errorf("Column = %d, want 1", yerr.Column)
	}
}

func TestErrorCaretGolden(t *testing.T) {
	yerr := &Error{
		Path:   "playbook.yml",
		Line:   2,
		Column: 5,
		Source: "    ignore_erros: bar",
		Msg:    `field ignore_erros not found in type yamlx.nameOnly`,
	}
	want := "playbook.yml:2:5: field ignore_erros not found in type yamlx.nameOnly\n" +
		"    ignore_erros: bar\n" +
		"    ^"
	if got := yerr.Error(); got != want {
		t.Errorf("Error() =\n%s\nwant\n%s", got, want)
	}
}

func TestUnmarshalTypeMismatchReportsPosition(t *testing.T) {
	data := []byte("name: [1, 2, 3]\n")
	var v nameOnly
	err := Unmarshal("playbook.yml", data, &v)
	if err == nil {
		t.Fatal("expected an error for a type mismatch, got nil")
	}
	var yerr *Error
	if !errors.As(err, &yerr) {
		t.Fatalf("expected *Error, got %T: %v", err, err)
	}
	if yerr.Line == 0 || yerr.Column == 0 {
		t.Errorf("expected a non-zero position, got line=%d column=%d", yerr.Line, yerr.Column)
	}
	if yerr.Path != "playbook.yml" {
		t.Errorf("Path = %q, want %q", yerr.Path, "playbook.yml")
	}
}

func TestUnmarshalSyntaxErrorReportsPosition(t *testing.T) {
	data := []byte("name: [unclosed\n")
	var v nameOnly
	err := Unmarshal("playbook.yml", data, &v)
	if err == nil {
		t.Fatal("expected an error for malformed YAML, got nil")
	}
	var yerr *Error
	if !errors.As(err, &yerr) {
		t.Fatalf("expected *Error, got %T: %v", err, err)
	}
	if yerr.Line == 0 {
		t.Errorf("expected a non-zero line, got %d", yerr.Line)
	}
}

func TestNodeTagStripsBang(t *testing.T) {
	var doc Node
	data := []byte("!shell\nname: foo\n")
	if err := Unmarshal("task.yml", data, &doc); err != nil {
		t.Fatalf("Unmarshal into Node: %v", err)
	}
	node := doc.Content[0]
	if got := NodeTag(node); got != "shell" {
		t.Errorf("NodeTag() = %q, want %q", got, "shell")
	}
}

func TestDecodeEnforcesKnownFieldsInsideCustomUnmarshal(t *testing.T) {
	data := []byte("!shell\nname: foo\nignore_erros: bar\n")
	var root Node
	if err := Unmarshal("task.yml", data, &root); err != nil {
		t.Fatalf("Unmarshal into Node: %v", err)
	}
	var v nameOnly
	err := Decode(&root, &v)
	if err == nil {
		t.Fatal("expected an error for an unknown key inside a nested decode, got nil")
	}
	var yerr *Error
	if !errors.As(err, &yerr) {
		t.Fatalf("expected *Error, got %T: %v", err, err)
	}
	if yerr.Line != 3 {
		t.Errorf("Line = %d, want 3", yerr.Line)
	}
}

func TestUnmarshalEmptyDocumentIsNotAnError(t *testing.T) {
	var v nameOnly
	if err := Unmarshal("playbook.yml", []byte(""), &v); err != nil {
		t.Errorf("Unmarshal of an empty document: %v", err)
	}
}

func TestErrorsJoinsMultiple(t *testing.T) {
	es := Errors{
		{Path: "a.yml", Line: 1, Column: 1, Msg: "first"},
		{Path: "a.yml", Line: 2, Column: 1, Msg: "second"},
	}
	got := es.Error()
	if !strings.Contains(got, "first") || !strings.Contains(got, "second") {
		t.Errorf("Errors.Error() = %q, want it to contain both messages", got)
	}
}
