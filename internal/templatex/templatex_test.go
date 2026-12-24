package templatex

import "testing"

func TestRenderDoesNotEscape(t *testing.T) {
	vars := map[string]interface{}{"value": `& < > ' "`}
	got, err := Render("{{.value}}", vars)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	want := `& < > ' "`
	if got != want {
		t.Errorf("Render = %q, want %q (html-escaped)", got, want)
	}
}

func TestRenderUndefinedVariableErrors(t *testing.T) {
	_, err := Render("{{.missing}}", map[string]interface{}{"present": "x"})
	if err == nil {
		t.Fatal("expected an error for an undefined variable, got none")
	}
}
