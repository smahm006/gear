package roles

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// writeRole drops a minimal role.yml - no tasks or handlers - at
// <base>/<name>/role.yml.
func writeRole(t *testing.T, base, name string) {
	t.Helper()
	writeRoleFile(t, base, name, "name: "+name+"\ntasks: []\n")
}

func TestSearchPathOrder(t *testing.T) {
	got := SearchPath([]string{"/configured/a", "/configured/b"}, "/playbooks/site.yml")
	want := []string{"/configured/a", "/configured/b", "/playbooks/roles"}
	if len(got) != len(want) {
		t.Fatalf("SearchPath() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("SearchPath()[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestSearchPathEmptyConfiguredFallsBackToBesidePlaybook(t *testing.T) {
	got := SearchPath(nil, "/playbooks/sub/site.yml")
	want := []string{"/playbooks/sub/roles"}
	if len(got) != 1 || got[0] != want[0] {
		t.Fatalf("SearchPath() = %v, want %v", got, want)
	}
}

func TestRoleLoadResolvesAcrossSearchPathInPriorityOrder(t *testing.T) {
	configured := t.TempDir()
	besidePlaybook := t.TempDir()

	// "shared" exists in both locations - the configured directory, which
	// is first in the search path, must win.
	writeRole(t, configured, "shared")
	writeRole(t, besidePlaybook, "shared")
	// "only-beside" exists only beside the playbook, so resolution must
	// fall through to it rather than stopping at the first entry.
	writeRole(t, besidePlaybook, "only-beside")

	searchPath := []string{configured, besidePlaybook}

	shared := NewRole("shared", nil, nil)
	if err := shared.Load(searchPath, nil); err != nil {
		t.Fatalf("Role.Load(shared): %v", err)
	}
	if shared.Path != filepath.Join(configured, "shared") {
		t.Fatalf("shared.Path = %q, want the configured directory to win", shared.Path)
	}

	onlyBeside := NewRole("only-beside", nil, nil)
	if err := onlyBeside.Load(searchPath, nil); err != nil {
		t.Fatalf("Role.Load(only-beside): %v", err)
	}
	if onlyBeside.Path != filepath.Join(besidePlaybook, "only-beside") {
		t.Fatalf("onlyBeside.Path = %q, want it found beside the playbook", onlyBeside.Path)
	}
}

func TestRoleLoadNotFoundAnywhereIsError(t *testing.T) {
	searchPath := []string{t.TempDir(), t.TempDir()}
	role := NewRole("nope", nil, nil)
	if err := role.Load(searchPath, nil); err == nil {
		t.Fatal("expected an error for a role absent from every search path entry")
	}
}

// writeRoleFile drops a role.yml with arbitrary content, unlike writeRole
// which always writes the minimal fixture.
func writeRoleFile(t *testing.T, base, name, roleYAML string) {
	t.Helper()
	dir := filepath.Join(base, name)
	if err := os.MkdirAll(filepath.Join(dir, "tasks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "role.yml"), []byte(roleYAML), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRoleLoadKeepsRoleFileVarsAsItsOwnTier(t *testing.T) {
	base := t.TempDir()
	writeRoleFile(t, base, "r", "name: r\ntasks: []\nvars: {who: from_role_yml}\ndefaults: {who: from_defaults}\n")

	role := NewRole("r", nil, nil)
	if err := role.Load([]string{base}, nil); err != nil {
		t.Fatalf("Role.Load: %v", err)
	}
	if role.definition.Vars["who"] != "from_role_yml" {
		t.Errorf("role.definition.Vars[who] = %v, want %q", role.definition.Vars["who"], "from_role_yml")
	}
	if role.definition.Defaults["who"] != "from_defaults" {
		t.Errorf("role.definition.Defaults[who] = %v, want %q", role.definition.Defaults["who"], "from_defaults")
	}
}

func TestRoleLoadVarsWithoutDefaultsAndDefaultsWithoutVars(t *testing.T) {
	base := t.TempDir()
	writeRoleFile(t, base, "vars-only", "name: vars-only\ntasks: []\nvars: {who: from_vars}\n")
	writeRoleFile(t, base, "defaults-only", "name: defaults-only\ntasks: []\ndefaults: {who: from_defaults}\n")

	varsOnly := NewRole("vars-only", nil, nil)
	if err := varsOnly.Load([]string{base}, nil); err != nil {
		t.Fatalf("Role.Load(vars-only): %v", err)
	}
	if varsOnly.definition.Vars["who"] != "from_vars" || varsOnly.definition.Defaults != nil {
		t.Errorf("vars-only role = Vars %v, Defaults %v", varsOnly.definition.Vars, varsOnly.definition.Defaults)
	}

	defaultsOnly := NewRole("defaults-only", nil, nil)
	if err := defaultsOnly.Load([]string{base}, nil); err != nil {
		t.Fatalf("Role.Load(defaults-only): %v", err)
	}
	if defaultsOnly.definition.Defaults["who"] != "from_defaults" || defaultsOnly.definition.Vars != nil {
		t.Errorf("defaults-only role = Vars %v, Defaults %v", defaultsOnly.definition.Vars, defaultsOnly.definition.Defaults)
	}
}

func TestRoleLoadUnionsSpecTagsAndRoleFileTags(t *testing.T) {
	base := t.TempDir()
	writeRoleFile(t, base, "r", "name: r\ntasks: []\ntags: [fromyml, shared]\n")

	role := NewRole("r", nil, []string{"fromspec", "shared"})
	if err := role.Load([]string{base}, nil); err != nil {
		t.Fatalf("Role.Load: %v", err)
	}
	want := []string{"fromspec", "shared", "fromyml"}
	if !slices.Equal(role.Tags(), want) {
		t.Errorf("role.Tags() = %v, want %v", role.Tags(), want)
	}
}

// TestScopedDefaultsRecursivelyMergesFallbackTiers proves (D17-D18) that
// scopedDefaults merges play defaults, role defaults, role.yml vars and the
// invocation's own vars recursively, in increasing precedence, preserving
// sibling keys at every tier rather than replacing a nested dict wholesale.
func TestScopedDefaultsRecursivelyMergesFallbackTiers(t *testing.T) {
	base := t.TempDir()
	writeRoleFile(t, base, "r", `name: r
tasks: []
defaults: {server: {port: 8080, timeout: 30}}
vars: {server: {port: 9090}}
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
	if role.definition.Defaults["server"].(map[string]any)["port"] != 8080 {
		t.Fatal("scopedDefaults mutated the role's own loaded definition")
	}
}

// TestScopedDefaultsDoesNotLeakBetweenInvocations proves two invocations of
// the same role, with different invocation vars, do not alias each other's
// merged defaults (D17: "role invocation isolation").
func TestScopedDefaultsDoesNotLeakBetweenInvocations(t *testing.T) {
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
}

func TestRoleLoadHandlerMissingSubscribeFailsAtLoadTime(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "withhandler")
	if err := os.MkdirAll(filepath.Join(dir, "tasks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "handlers"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "role.yml"), []byte("name: withhandler\ntasks: []\nhandlers: [restart.yml]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// No subscribe: - must fail validation before any host is touched.
	if err := os.WriteFile(filepath.Join(dir, "handlers", "restart.yml"), []byte("- !shell\n  name: restart\n  cmd: \"true\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	role := NewRole("withhandler", nil, nil)
	err := role.Load([]string{base}, nil)
	if err == nil {
		t.Fatal("expected Role.Load to reject a handler task without subscribe")
	}
}
