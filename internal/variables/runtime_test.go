package variables

import (
	"reflect"
	"testing"
)

func TestSaveIsolatesRuntimeAndEffectiveValues(t *testing.T) {
	runtime := Runtime{}
	effective := map[string]any{"masked": "cli"}
	input := map[string]any{"port": 443}
	runtime.Save(map[string]any{"server": input, "masked": "saved"}, effective, map[string]any{"masked": "cli"})
	if runtime["masked"] != "saved" || effective["masked"] != "cli" {
		t.Fatalf("masked values = (%v, %v), want (saved, cli)", runtime["masked"], effective["masked"])
	}
	input["port"] = 80
	current := effective["server"].(map[string]any)
	if current["port"] != 443 {
		t.Fatal("effective values alias input")
	}
	current["port"] = 22
	if runtime["server"].(map[string]any)["port"] != 443 {
		t.Fatal("runtime values alias input or effective values")
	}
}

func TestRuntimeViewReplacesSavedMappings(t *testing.T) {
	runtime := Runtime{}
	effective := map[string]any{}
	runtime.Save(map[string]any{"server": map[string]any{"port": 443}}, effective, nil)
	defaults := map[string]any{"server": map[string]any{"host": "old"}, "timeout": 10}
	got := runtime.View(defaults, effective)
	want := map[string]any{"server": map[string]any{"port": 443}, "timeout": 10}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("View() = %#v, want %#v", got, want)
	}
}
