package roles

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSearchPath(t *testing.T) {
	t.Run("configured before playbook", func(t *testing.T) {
		configured := []string{"/configured/a", "/configured/b"}

		got := SearchPath(configured, "/playbooks/site.yml")

		want := []string{"/configured/a", "/configured/b", "/playbooks/roles"}
		if !slices.Equal(got, want) {
			t.Errorf("SearchPath() = %v, want %v", got, want)
		}
	})
}

func TestRoleLoad(t *testing.T) {
	t.Run("configured", func(t *testing.T) {
		configured := t.TempDir()
		besidePlaybook := t.TempDir()
		writeRole(t, configured, "shared")
		writeRole(t, besidePlaybook, "shared")
		role := NewRole("shared", nil, nil)

		err := role.Load([]string{configured, besidePlaybook}, nil)

		if err != nil {
			t.Fatalf("Role.Load(shared): %v", err)
		}
		if role.Path != filepath.Join(configured, "shared") {
			t.Errorf("Path = %q, want the configured directory to win", role.Path)
		}
	})

	t.Run("fallback", func(t *testing.T) {
		configured := t.TempDir()
		besidePlaybook := t.TempDir()
		writeRole(t, besidePlaybook, "only-beside")
		role := NewRole("only-beside", nil, nil)

		err := role.Load([]string{configured, besidePlaybook}, nil)

		if err != nil {
			t.Fatalf("Role.Load(only-beside): %v", err)
		}
		if role.Path != filepath.Join(besidePlaybook, "only-beside") {
			t.Errorf("Path = %q, want it found beside the playbook", role.Path)
		}
	})

	t.Run("vars only", func(t *testing.T) {
		base := t.TempDir()
		writeRoleFile(t, base, "vars-only", "name: vars-only\ntasks: []\nvars: {who: from_vars}\n")
		role := NewRole("vars-only", nil, nil)

		err := role.Load([]string{base}, nil)

		if err != nil {
			t.Fatalf("Role.Load(vars-only): %v", err)
		}
		if role.definition.Vars["who"] != "from_vars" || role.definition.Defaults != nil {
			t.Errorf("vars-only role = Vars %v, Defaults %v", role.definition.Vars, role.definition.Defaults)
		}
	})

	t.Run("tags", func(t *testing.T) {
		base := t.TempDir()
		writeRoleFile(t, base, "r", "name: r\ntasks: []\ntags: [fromyml, shared]\n")
		role := NewRole("r", nil, []string{"fromspec", "shared"})

		err := role.Load([]string{base}, nil)

		if err != nil {
			t.Fatalf("Role.Load: %v", err)
		}
		if got, want := role.Tags(), []string{"fromspec", "shared", "fromyml"}; !slices.Equal(got, want) {
			t.Errorf("role.Tags() = %v, want %v", got, want)
		}
	})

	t.Run("handler without subscribe", func(t *testing.T) {
		base := t.TempDir()
		dir := filepath.Join(base, "withhandler")
		writeRoleFile(t, base, "withhandler", "name: withhandler\ntasks: []\nhandlers: [restart.yml]\n")
		if err := os.MkdirAll(filepath.Join(dir, "handlers"), 0o755); err != nil {
			t.Fatal(err)
		}
		handler := "- !shell\n  name: restart\n  cmd: \"true\"\n"
		if err := os.WriteFile(filepath.Join(dir, "handlers", "restart.yml"), []byte(handler), 0o644); err != nil {
			t.Fatal(err)
		}
		role := NewRole("withhandler", nil, nil)

		err := role.Load([]string{base}, nil)

		if err == nil {
			t.Fatal("expected Role.Load to reject a handler task without subscribe")
		}
	})
}

func TestScopedDefaults(t *testing.T) {
	t.Run("merges tiers", func(t *testing.T) {
		base := t.TempDir()
		writeRoleFile(t, base, "r", `name: r
tasks: []
defaults: {server: {port: 8080, timeout: 30}, who: from_defaults}
vars: {server: {port: 9090}, who: from_role_yml}
`)
		role := NewRole("r", map[string]any{"server": map[string]any{"port": 443}}, nil)
		if err := role.Load([]string{base}, nil); err != nil {
			t.Fatalf("Role.Load: %v", err)
		}
		play_defaults := map[string]any{"server": map[string]any{"name": "web"}}

		got := role.scopedDefaults(play_defaults)

		server, ok := got["server"].(map[string]any)
		if !ok {
			t.Fatalf("scopedDefaults()[server] = %#v, want a map", got["server"])
		}
		if server["port"] != 443 {
			t.Errorf("server[port] = %v, want the invocation's own vars (rank 7) to win", server["port"])
		}
		if server["timeout"] != 30 {
			t.Errorf("server[timeout] = %v, want role defaults' sibling key preserved", server["timeout"])
		}
		if server["name"] != "web" {
			t.Errorf("server[name] = %v, want the play defaults' sibling key preserved", server["name"])
		}
		if got["who"] != "from_role_yml" {
			t.Errorf("scopedDefaults()[who] = %v, want role vars to win over role defaults", got["who"])
		}
		if role.definition.Defaults["who"] != "from_defaults" || role.definition.Defaults["server"].(map[string]any)["port"] != 8080 {
			t.Errorf("scopedDefaults mutated the role's own loaded definition: %v", role.definition.Defaults)
		}
	})

	t.Run("separate invocations", func(t *testing.T) {
		base := t.TempDir()
		writeRoleFile(t, base, "r", `name: r
tasks: []
defaults: {server: {port: 8080}}
`)
		first := NewRole("r", map[string]any{"server": map[string]any{"site": "a"}}, nil)
		if err := first.Load([]string{base}, nil); err != nil {
			t.Fatalf("Role.Load(first): %v", err)
		}
		second := NewRole("r", map[string]any{"server": map[string]any{"site": "b"}}, nil)
		if err := second.Load([]string{base}, nil); err != nil {
			t.Fatalf("Role.Load(second): %v", err)
		}

		first_defaults := first.scopedDefaults(nil)
		second_defaults := second.scopedDefaults(nil)

		if first_defaults["server"].(map[string]any)["site"] != "a" {
			t.Fatalf("first invocation's scopedDefaults = %v, want site %q", first_defaults, "a")
		}
		if second_defaults["server"].(map[string]any)["site"] != "b" {
			t.Fatalf("second invocation's scopedDefaults = %v, want site %q", second_defaults, "b")
		}
		if role := first.definition.Defaults["server"].(map[string]any); role["port"] != 8080 {
			t.Fatal("an invocation's scopedDefaults mutated the shared role definition")
		}
	})
}
