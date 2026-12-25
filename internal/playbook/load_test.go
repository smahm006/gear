package playbook

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/yamlx"
)

func TestLoadRolesAndTags(t *testing.T) {
	dir := t.TempDir()
	writePlaybookFile(t, dir, "site.yml", `- groups: [web]
  pre: [!shell {name: greet, cmd: echo, with: {tags: [one]}}]
  roles: [{role: db}]
  post: [!shell {name: greet, cmd: echo}]
- groups: [web]
  pre: [!shell {name: other, cmd: echo}]
`)
	writePlaybookFile(t, dir, "roles/db/role.yml", "tasks: [main.yml]")
	writePlaybookFile(t, dir, "roles/db/tasks/main.yml", "- !shell {cmd: echo, report: {failed: 'if .rc'}}")
	inv := inventory.NewInventory()
	inv.Groups["web"] = inventory.NewGroup("web")
	flags := &cli.Flags{PlaybookPath: filepath.Join(dir, "site.yml"), Tags: "one"}
	var p Playbook

	err := p.Load(flags, &cli.Config{}, inv)

	var pos *yamlx.Error
	if !errors.As(err, &pos) || pos.Line != 1 || pos.Column < 1 || pos.Source == "" || pos.Path != filepath.Join(dir, "roles/db/tasks/main.yml") {
		t.Fatalf("Playbook.Load error = %v, want positioned role condition error", err)
	}

	writePlaybookFile(t, dir, "roles/db/tasks/main.yml", "- !shell {name: role, cmd: echo, with: {tags: [one]}}")

	err = p.Load(flags, &cli.Config{}, inv)

	if err != nil {
		t.Fatal(err)
	}
	if len(p[0].sequence) != 2 || p[0].sequence[0].Name != "greet" || p[0].sequence[1].Name != "role" || len(p[1].sequence) != 0 {
		t.Errorf("unexpected selection %v, %v", p[0].sequence, p[1].sequence)
	}
}
