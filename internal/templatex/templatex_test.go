package templatex

import "testing"

func TestRender(t *testing.T) {
	t.Run("no escaping", func(t *testing.T) {
		vars := map[string]any{"value": `& < > ' "`}

		got, err := Render("{{.value}}", vars)

		if err != nil {
			t.Fatalf("Render: %v", err)
		}
		if want := `& < > ' "`; got != want {
			t.Errorf("Render = %q, want %q unescaped", got, want)
		}
	})

	t.Run("undefined variable", func(t *testing.T) {
		vars := map[string]any{"present": "x"}

		got, err := Render("{{.missing}}", vars)

		if err == nil {
			t.Errorf("Render(.missing) = %q, want an error", got)
		}
	})
}
