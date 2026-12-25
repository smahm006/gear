package playbook

import (
	"slices"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/cli"
)

func TestPlaybookLoadMissingHandlersFileIsError(t *testing.T) {
	play := "- groups: [web]\n  handlers_files: [missing.yml]\n"
	path := writePlaybookFile(t, t.TempDir(), "site.yml", play)
	rs := buildRunState(t, path)
	var p Playbook

	err := p.Load(rs.ParsedFlags, &cli.Config{}, rs.Inventory)

	if err == nil {
		t.Fatal("expected Load to fail for a missing handlers_files entry")
	}
}

func TestPlaybookHandlers(t *testing.T) {
	t.Run("repeated roles stay private", func(t *testing.T) {
		base := t.TempDir()
		writeRoleWithPrivateHandler(t, base, "svc")
		play := "- groups: [web]\n" +
			"  roles:\n" +
			"    - {role: svc, vars: {site: a}}\n" +
			"    - {role: svc, vars: {site: b}}\n"
		path := writePlaybookFile(t, base, "site.yml", play)
		sink := &collectSink{}
		rs := buildRunState(t, path, sink)
		var p Playbook

		if err := p.Load(rs.ParsedFlags, &cli.Config{}, rs.Inventory); err != nil {
			t.Fatalf("Playbook.Load: %v", err)
		}
		if err := p.Run(t.Context(), rs); err != nil {
			t.Fatalf("Playbook.Run: %v", err)
		}
		rs.Stop()

		got := sink.echoMessages()
		want := map[string]int{"restarted for a": 0, "restarted for b": 0}
		for _, msg := range got {
			want[msg]++
		}
		if want["restarted for a"] != 1 || want["restarted for b"] != 1 {
			t.Fatalf("handler messages = %v, want exactly one for each invocation, no cross-invocation delivery", got)
		}
	})

	t.Run("imported block", func(t *testing.T) {
		for _, tc := range []struct{ name, child, wantError string }{
			{name: "only parent subscribes", child: "!echo {msg: '{{ .trigger.out }}'}"},
			{name: "no chaining", child: "!echo {msg: bad, and: {notify: update}}", wantError: "cannot itself notify"},
			{name: "no nested subscription", child: "!echo {msg: bad, with: {subscribe: update}}", wantError: "only valid on a handler"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				path := writePlaybookFile(t, dir, "play.yml", `- groups: [web]
  handlers_files: [handlers.yml]
  handlers:
    - !echo {msg: inline, with: {subscribe: update}}
    - !echo {name: unused, msg: never, with: {subscribe: never fired}}
  pre:
    - !shell
      cmd: printf update
      save: trigger
      with: {delegate_to: localhost}
      and: {notify: "{{ .trigger.out }}"}
`)
				writePlaybookFile(t, dir, "handlers.yml", "- !block\n  with: {subscribe: update}\n  tasks:\n    - "+tc.child+"\n")
				sink := &collectSink{}
				rs := buildRunState(t, path, sink)
				rs.ParsedFlags.Forks = 1
				var p Playbook

				err := p.Load(rs.ParsedFlags, &cli.Config{}, rs.Inventory)

				if tc.wantError != "" {
					if err == nil || !strings.Contains(err.Error(), tc.wantError) || !strings.Contains(err.Error(), "handlers.yml") || !strings.Contains(err.Error(), "4:7") {
						t.Errorf("Load() = %v, want handlers.yml at 4:7 and %q", err, tc.wantError)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if err := p.Run(t.Context(), rs); err != nil {
					t.Fatal(err)
				}
				rs.Stop()
				if got := sink.echoMessages(); !slices.Equal(got, []string{"update", "inline"}) {
					t.Errorf("echo messages = %v, want [update inline]", got)
				}
			})
		}
	})
}
