package modules

import (
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/exchange"
)

func TestSetDecoding(t *testing.T) {
	for _, tt := range []struct {
		name string
		doc  string
		want string
	}{
		{name: "no variables", doc: "set:\n  vars: {}\n", want: (&EmptyVarsError{}).Error()},
		{name: "reserved name", doc: "set:\n  vars:\n    gear_sudo: alice\n", want: (&ReservedVarNameError{Name: "gear_sudo"}).Error()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			doc := tt.doc

			_, err := decodeSet(t, doc)

			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("decodeSet(%q) = %v, want it to contain %q", doc, err, tt.want)
			}
		})
	}
}

func TestSetExecute(t *testing.T) {
	t.Run("native type", func(t *testing.T) {
		m := mustDecodeSet(t, "set:\n  vars:\n    cpu_count: '{{ int .cpu.out }}'\n")
		vars := map[string]interface{}{"cpu": map[string]interface{}{"out": "4"}}

		resp, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.NeedsExecution}, vars)

		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		if got, ok := resp.Assignments["cpu_count"].(int64); !ok || got != 4 {
			t.Errorf("cpu_count = %#v (%T), want int64(4)", resp.Assignments["cpu_count"], resp.Assignments["cpu_count"])
		}
	})

	t.Run("nested values", func(t *testing.T) {
		m := mustDecodeSet(t, `set:
  vars:
    info:
      name: '{{ .hostname }}'
      tags: ['{{ .env }}', 'static']
`)
		vars := map[string]interface{}{"hostname": "web-01", "env": "prod"}

		resp, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.NeedsExecution}, vars)

		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
		info, ok := resp.Assignments["info"].(map[string]interface{})
		if !ok {
			t.Fatalf("info = %#v (%T), want map[string]interface{}", resp.Assignments["info"], resp.Assignments["info"])
		}
		if info["name"] != "web-01" {
			t.Errorf("info.name = %#v, want %q", info["name"], "web-01")
		}
		tags, ok := info["tags"].([]interface{})
		if !ok || len(tags) != 2 || tags[0] != "prod" || tags[1] != "static" {
			t.Errorf("info.tags = %#v, want [prod static]", info["tags"])
		}
	})

	t.Run("failed assignment", func(t *testing.T) {
		m := mustDecodeSet(t, `set:
  vars:
    good: ok
    bad: '{{ .missing }}'
`)

		resp, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.NeedsExecution}, map[string]interface{}{})

		if err == nil {
			t.Fatal("Execute: want an error for an undefined reference")
		}
		if resp.Type != exchange.Failed {
			t.Errorf("Type = %v, want Failed", resp.Type)
		}
		if resp.Assignments != nil {
			t.Errorf("Assignments = %#v, want nil - no partial commit on failure", resp.Assignments)
		}
	})
}
