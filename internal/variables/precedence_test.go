package variables

import (
	"slices"
	"testing"
)

func TestLayersWarnings(t *testing.T) {
	t.Run("latest source in key order", func(t *testing.T) {
		layers := NewLayers()
		values := map[string]any{"z": 1, "a": 2}

		layers.Apply(values, TierVarsFiles, "first.yml")
		layers.Apply(values, TierVarsFiles, "second.yml")
		layers.Apply(values, TierPlayVars, "play")

		want := []DuplicateWarning{
			{Key: "a", Losing: "second.yml", Winning: "play"},
			{Key: "z", Losing: "second.yml", Winning: "play"},
		}
		if !slices.Equal(layers.Warnings, want) {
			t.Fatalf("warnings = %v, want %v", layers.Warnings, want)
		}
	})
}
