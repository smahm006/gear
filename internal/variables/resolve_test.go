package variables

import (
	"reflect"
	"slices"
	"testing"
)

func TestSourcesResolve(t *testing.T) {
	t.Run("merges siblings and warns once", func(t *testing.T) {
		host := HostInput{Name: "10.0.0.1"}
		host.Values = map[string]any{
			"server": map[string]any{"host": "host-value", "port": 22},
			"rack":   "r1",
		}
		sources := Sources{Files: []File{{Path: "vars.yml", Values: map[string]any{
			"server": map[string]any{"port": 443},
			"region": "eu",
		}}}}

		resolved := sources.Resolve(host, nil)

		want := map[string]any{
			"server": map[string]any{"host": "host-value", "port": 443},
			"rack":   "r1",
			"region": "eu",
		}
		if !reflect.DeepEqual(resolved.Values, want) {
			t.Errorf("values = %#v, want %#v", resolved.Values, want)
		}
		warnings := []DuplicateWarning{{Key: "server", Losing: `host "10.0.0.1"`, Winning: `vars_files "vars.yml"`}}
		if !slices.Equal(resolved.Warnings, warnings) {
			t.Errorf("warnings = %v, want %v", resolved.Warnings, warnings)
		}
		if host.Values["server"].(map[string]any)["port"] != 22 {
			t.Error("Resolve mutated the original host.Values map")
		}
	})
}
