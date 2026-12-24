package variables

import "testing"

func TestResolveWarnsAcrossTiers(t *testing.T) {
	host := HostInput{Name: "10.0.0.1"}
	host.Values = map[string]interface{}{"x": "host-value"}
	resolved := Sources{Inline: map[string]any{"x": "play-value"}}.Resolve(host, nil)
	if len(resolved.Warnings) == 0 {
		t.Fatal("expected a duplicate-tier warning for \"x\"")
	}
	w := resolved.Warnings[0]
	if w.Key != "x" || w.Losing == "" || w.Winning == "" {
		t.Fatalf("warning = %+v, want both locations named", w)
	}
}

func TestResolveWithoutOverlapHasNoWarning(t *testing.T) {
	host := HostInput{Name: "10.0.0.1"}
	host.Values = map[string]interface{}{"a": 1}
	resolved := Sources{Inline: map[string]any{"b": 2}}.Resolve(host, nil)
	if len(resolved.Warnings) != 0 {
		t.Fatalf("expected no warnings, got %v", resolved.Warnings)
	}
	if resolved.Values["a"] != 1 || resolved.Values["b"] != 2 {
		t.Fatalf("resolved = %v, want both a and b present", resolved.Values)
	}
}

func TestResolvePreservesSiblingKeys(t *testing.T) {
	host := HostInput{Name: "10.0.0.1"}
	host.Values = map[string]interface{}{
		"server": map[string]interface{}{"host": "host-value", "port": 22},
	}
	vars_files := map[string]interface{}{
		"server": map[string]interface{}{"port": 443},
	}

	resolved := Sources{Files: []File{{Values: vars_files}}}.Resolve(host, nil)

	server, ok := resolved.Values["server"].(map[string]interface{})
	if !ok {
		t.Fatalf("resolved[server] = %#v, want a map", resolved.Values["server"])
	}
	if server["host"] != "host-value" {
		t.Fatalf("server[host] = %v, want sibling key preserved from host vars", server["host"])
	}
	if server["port"] != 443 {
		t.Fatalf("server[port] = %v, want vars_files override", server["port"])
	}
	if host.Values["server"].(map[string]interface{})["port"] != 22 {
		t.Fatal("Resolve mutated the original host.Values map")
	}
}
