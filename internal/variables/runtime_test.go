package variables

import (
	"reflect"
	"testing"
)

func TestRuntime(t *testing.T) {
	t.Run("save isolates values", func(t *testing.T) {
		runtime := Runtime{}
		effective := map[string]any{"masked": "cli"}
		input := map[string]any{"port": 443}

		runtime.Save(map[string]any{"server": input, "masked": "saved"}, effective, map[string]any{"masked": "cli"})
		input["port"] = 80
		current := effective["server"].(map[string]any)
		seen := current["port"]
		current["port"] = 22

		if runtime["masked"] != "saved" || effective["masked"] != "cli" {
			t.Errorf("masked values = (%v, %v), want (saved, cli)", runtime["masked"], effective["masked"])
		}
		if seen != 443 {
			t.Errorf("effective port = %v, want 443 (aliases input)", seen)
		}
		if port := runtime["server"].(map[string]any)["port"]; port != 443 {
			t.Errorf("runtime port = %v, want 443 (aliases input or effective values)", port)
		}
	})
	t.Run("view replaces mappings", func(t *testing.T) {
		runtime := Runtime{}
		effective := map[string]any{}
		runtime.Save(map[string]any{"server": map[string]any{"port": 443}}, effective, nil)
		defaults := map[string]any{"server": map[string]any{"host": "old"}, "timeout": 10}

		got := runtime.View(defaults, effective)

		want := map[string]any{"server": map[string]any{"port": 443}, "timeout": 10}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("View() = %#v, want %#v", got, want)
		}
	})
}
