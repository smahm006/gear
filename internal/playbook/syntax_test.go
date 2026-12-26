package playbook

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/inventory"
)

// Load is the whole of --syntax-check, so every static mistake must fail here.
func TestLoadRejectsStaticErrors(t *testing.T) {
	const play = "- name: site\n  groups: [web]\n"
	// The role's tag is excluded by every case that filters.
	const excluded = play + "  pre: [!shell {cmd: ok, with: {tags: [keep]}}]\n  roles: [{role: db, tags: [skip]}]\n"
	tests := []struct {
		name     string
		book     string
		bookFile string // replaces book for a long document
		files    map[string]string
		flags    cli.Flags
		want     []string
	}{
		{name: "empty playbook", book: "[]", want: []string{"site.yml", "at least one play"}},
		{name: "second document", book: play + "---\n- groups: [nope]\n", want: []string{"site.yml:3:", "single YAML document"}},
		{name: "missing groups", book: "- name: site", want: []string{"site.yml", `play "site"`, "groups"}},
		{name: "empty groups", book: "- groups: []", want: []string{"site.yml", "groups"}},
		{name: "unknown group after all", book: "- name: site\n  groups: [all, nope]\n", want: []string{`play "site"`, "(nope)"}},
		{name: "missing vars file", book: play + "  vars_files: [gone.yml]\n", want: []string{"site.yml", `play "site"`, "gone.yml"}},
		{name: "missing handlers file", book: play + "  handlers_files: [gone.yml]\n", want: []string{`play "site"`, "gone.yml"}},
		{name: "missing role", book: play + "  roles: [{role: gone}]\n", want: []string{`play "site": role "gone"`}},
		{
			name:  "missing role task file",
			book:  excluded,
			files: map[string]string{"roles/db/role.yml": "tasks: [gone.yml]"},
			want:  []string{`role "db"`, "roles/db/tasks/gone.yml"},
		},
		{
			name:  "broken template in excluded role",
			book:  excluded,
			files: map[string]string{"roles/db/tasks/main.yml": "- !shell {cmd: 'echo {{ .a'}"},
			flags: cli.Flags{Tags: "keep"},
			want:  []string{`play "site": role "db"`, "roles/db/tasks/main.yml:1:", "cmd:"},
		},
		{name: "shell template", book: play + "  pre: [!shell {cmd: '{{ nosuch }}'}]\n", want: []string{"site.yml:3:", "cmd:"}},
		{name: "echo template", book: play + "  pre: [!echo {msg: '{{'}]\n", want: []string{"msg:"}},
		{name: "debug template", book: play + "  pre: [!debug {msg: '{{'}]\n", want: []string{"msg:"}},
		{name: "fail template", book: play + "  pre: [!fail {msg: '{{'}]\n", want: []string{"msg:"}},
		{name: "assert template", book: play + "  pre: [!assert {that: 'true', msg: '{{'}]\n", want: []string{"msg:"}},
		{name: "non-string set key", book: play + "  pre: [!set {vars: {a: {1: '{{'}}}]\n", want: []string{"vars.a:", "dictionary keys must be strings"}},
		{name: "nested set template", book: play + "  pre: [!set {vars: {a: {b: ['{{']}}}]\n", want: []string{"vars.a:"}},
		{name: "set assignment", book: play + "  pre: [!set {vars: {a: '{{ $x := 1 }}'}}]\n", want: []string{"vars.a:", "variable assignment"}},
		{name: "delegate template", book: play + "  pre: [!shell {name: d, cmd: ok, with: {delegate_to: '{{'}}]\n", want: []string{`"d"`, "with.delegate_to"}},
		{name: "condition", book: play + "  pre: [!shell {cmd: ok, with: {condition: printf}}]\n", want: []string{"site.yml:3:", "printf"}},
		{name: "module field", book: play + "  pre: [!shell {cmd: ok, creates: /a}]\n", want: []string{"site.yml:3:", "creates"}},
		{name: "modifier", book: play + "  pre: [!shell {cmd: ok, and: {ignore_errors: true}}]\n", want: []string{"site.yml:3:", "ignore_errors"}},
		{name: "capture size in excluded task", book: play + "  pre: [!shell {cmd: ok, with: {tags: [skip]}, output: {capture: 1KB}}, !shell {cmd: ok, with: {tags: [keep]}}]\n", flags: cli.Flags{Tags: "keep"}, want: []string{"site.yml:3:", "output.capture"}},
		{
			name:  "capture on a control in excluded role",
			book:  excluded,
			files: map[string]string{"roles/db/tasks/main.yml": "- !echo {msg: hi, output: {capture: none}}"},
			flags: cli.Flags{Tags: "keep"},
			want:  []string{`role "db"`, "roles/db/tasks/main.yml:1:", "output.capture"},
		},
		{
			name:  "capture in handler",
			book:  play + "  handlers_files: [handlers.yml]\n",
			files: map[string]string{"handlers.yml": "- !shell {cmd: ok, with: {subscribe: a}, output: {capture: 0}}"},
			want:  []string{"handlers.yml:1:", "output.capture"},
		},
		{name: "block modifier", book: play + "  pre: [!block {tasks: [!shell {cmd: ok}], and: {retry: 1}}]\n", want: []string{"retry"}},
		{name: "empty block", book: play + "  pre: [!block {tasks: []}]\n", want: []string{"block has no tasks"}},
		{
			name:     "task inside blocks",
			bookFile: "testdata/syntax/test_load_rejects_static_errors/nested_blocks.yaml",
			want:     []string{"site.yml", `play "site"`, `task "leaf" in block "inner" in block "outer"`, "nobody"},
		},
		{name: "static notification", book: play + "  post: [!shell {cmd: ok, and: {notify: nobody}}]\n", want: []string{`play "site"`, "3:", "nobody"}},
		{name: "duplicate literal key", book: play + "  pre: [!shell {cmd: ok, with: {items: [a, a], key: item}}]\n", want: []string{"3:", `duplicate key "a"`}},
		{name: "extra vars", book: play, flags: cli.Flags{ExtraVars: []string{"novalue"}}, want: []string{`--extra-vars "novalue"`}},
		{name: "limit syntax", book: play, flags: cli.Flags{Limit: "web AND"}, want: []string{`invalid limit "web AND"`}},
		{name: "limit name", book: play, flags: cli.Flags{Limit: "web AND nope"}, want: []string{"invalid limit", "nope"}},
		{name: "tags syntax", book: play, flags: cli.Flags{Tags: "("}, want: []string{`invalid tags "("`}},
		{name: "tags name", book: play + "  pre: [!shell {cmd: ok}]\n", flags: cli.Flags{Tags: "nope"}, want: []string{"nope"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			files := map[string]string{"roles/db/role.yml": "tasks: [main.yml]", "roles/db/tasks/main.yml": "- !shell {cmd: ok}"}
			for name, body := range tt.files {
				files[name] = body
			}
			files["site.yml"] = tt.book
			if tt.bookFile != "" {
				data, err := os.ReadFile(tt.bookFile)
				if err != nil {
					t.Fatal(err)
				}
				files["site.yml"] = string(data)
			}
			for name, body := range files {
				writePlaybookFile(t, dir, name, body)
			}
			inv := inventory.NewInventory()
			inv.Groups["web"] = inventory.NewGroup("web")
			flags := tt.flags
			flags.PlaybookPath = filepath.Join(dir, "site.yml")

			err := NewPlaybook().Load(&flags, &cli.Config{}, inv)

			if err == nil {
				t.Fatal("Load succeeded, want error")
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("Load error = %q, want it to contain %q", err, want)
				}
			}
		})
	}
}
