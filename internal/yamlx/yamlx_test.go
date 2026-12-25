package yamlx

import (
	"errors"
	"testing"
)

type nameOnly struct {
	Name string `yaml:"name"`
}

func TestDecodingErrors(t *testing.T) {
	t.Run("unknown key", func(t *testing.T) {
		data := []byte("name: foo\nignore_erros: bar\n")
		var v nameOnly

		err := Unmarshal("playbook.yml", data, &v)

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
	})
	t.Run("wrong type", func(t *testing.T) {
		data := []byte("name: [1, 2, 3]\n")
		var v nameOnly

		err := Unmarshal("playbook.yml", data, &v)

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
	})
	t.Run("syntax", func(t *testing.T) {
		data := []byte("name: [unclosed\n")
		var v nameOnly

		err := Unmarshal("playbook.yml", data, &v)

		var yerr *Error
		if !errors.As(err, &yerr) {
			t.Fatalf("expected *Error, got %T: %v", err, err)
		}
		if yerr.Line == 0 {
			t.Errorf("expected a non-zero line, got %d", yerr.Line)
		}
	})
	t.Run("nested decode", func(t *testing.T) {
		data := []byte("!shell\nname: foo\nignore_erros: bar\n")
		var root Node
		if err := Unmarshal("task.yml", data, &root); err != nil {
			t.Fatalf("Unmarshal into Node: %v", err)
		}
		var v nameOnly

		err := Decode(&root, &v)

		var yerr *Error
		if !errors.As(err, &yerr) {
			t.Fatalf("expected *Error, got %T: %v", err, err)
		}
		if yerr.Line != 3 {
			t.Errorf("Line = %d, want 3", yerr.Line)
		}
	})
}

func TestErrorFormatting(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
		want string
	}{
		{
			name: "caret",
			err: &Error{
				Path:   "playbook.yml",
				Line:   2,
				Column: 5,
				Source: "    ignore_erros: bar",
				Msg:    `field ignore_erros not found in type yamlx.nameOnly`,
			},
			want: "playbook.yml:2:5: field ignore_erros not found in type yamlx.nameOnly\n" +
				"    ignore_erros: bar\n" +
				"    ^",
		},
		{
			name: "several errors",
			err: Errors{
				{Path: "a.yml", Line: 1, Column: 1, Msg: "first"},
				{Path: "a.yml", Line: 2, Column: 1, Msg: "second"},
			},
			want: "a.yml:1:1: first\n\na.yml:2:1: second",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.err

			got := err.Error()

			if got != tt.want {
				t.Errorf("Error() =\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

func TestUnmarshalAccepts(t *testing.T) {
	t.Run("custom tag", func(t *testing.T) {
		var doc Node
		data := []byte("!shell\nname: foo\n")

		if err := Unmarshal("task.yml", data, &doc); err != nil {
			t.Fatalf("Unmarshal into Node: %v", err)
		}

		if got := NodeTag(doc.Content[0]); got != "shell" {
			t.Errorf("NodeTag() = %q, want %q", got, "shell")
		}
	})
	t.Run("empty document", func(t *testing.T) {
		var v nameOnly

		err := Unmarshal("playbook.yml", []byte(""), &v)

		if err != nil {
			t.Errorf("Unmarshal of an empty document: %v", err)
		}
	})
}
