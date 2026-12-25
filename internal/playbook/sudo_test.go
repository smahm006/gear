package playbook

import (
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/tasks/modules"
)

func TestPlaySudoDecodesUsernameAndFalse(t *testing.T) {
	dir := t.TempDir()
	inv := inventory.NewInventory()
	inv.Groups["web"] = inventory.NewGroup("web")

	tests := []struct {
		name     string
		body     string
		wantUser string
		wantSet  bool
	}{
		{name: "omitted", body: "", wantSet: false},
		{name: "username", body: "  sudo: deploy\n", wantUser: "deploy", wantSet: true},
		{name: "disabled", body: "  sudo: false\n", wantUser: "", wantSet: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := writePlaybookFile(t, dir, "site.yml", "- groups: [web]\n"+tc.body)
			var p Playbook
			if err := p.Load(&cli.Flags{PlaybookPath: path}, &cli.Config{}, inv); err != nil {
				t.Fatalf("Playbook.Load: %v", err)
			}
			user, set := p[0].Sudo.Resolved()
			if user != tc.wantUser || set != tc.wantSet {
				t.Errorf("Sudo.Resolved() = (%q, %v), want (%q, %v)", user, set, tc.wantUser, tc.wantSet)
			}
		})
	}
}

func TestPlaySudoRejectsTrue(t *testing.T) {
	dir := t.TempDir()
	inv := inventory.NewInventory()
	inv.Groups["web"] = inventory.NewGroup("web")
	path := writePlaybookFile(t, dir, "site.yml", "- groups: [web]\n  sudo: true\n")
	var p Playbook
	err := p.Load(&cli.Flags{PlaybookPath: path}, &cli.Config{}, inv)
	want := (&modules.InvalidSudoValueError{Value: "true"}).Error()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Load(sudo: true) = %v, want it to contain %q", err, want)
	}
}
