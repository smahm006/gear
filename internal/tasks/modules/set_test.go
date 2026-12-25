package modules

import (
	"context"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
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

		resp, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)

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

		resp, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)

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

		resp, err := m.Execute(t.Context(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, map[string]interface{}{})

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

func TestSetIsPassiveAndAssignsRuntime(t *testing.T) {
	m := mustDecodeSet(t, "set:\n  vars:\n    greeting: hi\n")
	if !m.Passive() {
		t.Fatal("Passive() = false, want true - set never touches a managed remote host")
	}
	resp, err := m.Execute(t.Context(), connection.NewAbsent(), nil, nil)
	if err != nil || resp.Assignments["greeting"] != "hi" {
		t.Fatalf("Execute = %v, %v, want greeting assignment", resp, err)
	}
}

func TestSetQueryAlwaysReportsExecute(t *testing.T) {
	m := mustDecodeSet(t, "set:\n  vars:\n    greeting: hi\n")
	req, err := m.Query(context.Background(), connection.NewAbsent(), nil)
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if req.Type != exchange.Execute {
		t.Fatalf("Type = %v, want Execute", req.Type)
	}
}

func TestSetExecuteMixedTextProducesString(t *testing.T) {
	m := mustDecodeSet(t, "set:\n  vars:\n    display: 'Workers: {{ .workers }}'\n")
	vars := map[string]interface{}{"workers": int64(3)}
	resp, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := resp.Assignments["display"]; got != "Workers: 3" {
		t.Fatalf("display = %#v, want %q", got, "Workers: 3")
	}
}

func TestSetExecuteEvaluatesEverySimultaneousAssignmentAgainstTheSamePreTaskSnapshot(t *testing.T) {
	m := mustDecodeSet(t, `set:
  vars:
    a: '{{ .seed }}'
    b: '{{ .seed }}'
`)
	vars := map[string]interface{}{"seed": int64(1)}
	resp, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, vars)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Assignments["a"] != int64(1) || resp.Assignments["b"] != int64(1) {
		t.Fatalf("fields = %#v, want a=1 b=1 - both read the same pre-task value regardless of order", resp.Assignments)
	}
}

func TestSetExecuteReportsUnchangedByDefault(t *testing.T) {
	m := mustDecodeSet(t, "set:\n  vars:\n    greeting: hi\n")
	resp, err := m.Execute(context.Background(), connection.NewAbsent(), &exchange.TaskRequest{Type: exchange.Execute}, nil)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if resp.Type != exchange.Validated {
		t.Fatalf("Type = %v, want Validated (unchanged by default)", resp.Type)
	}
}

func TestSetExecutesInCheckModeWithoutDialing(t *testing.T) {
	m := mustDecodeSet(t, "set:\n  vars:\n    greeting: hi\n")
	req, resp, err := engine.RunTask(t.Context(), connection.NewAbsent(), m, nil, true)
	if err != nil {
		t.Fatalf("RunTask: %v", err)
	}
	if req.Type != exchange.Execute {
		t.Fatalf("request type = %v, want Execute", req.Type)
	}
	if resp.Type != exchange.Validated {
		t.Fatalf("response type = %v, want Validated - check mode still assigns, it never dials", resp.Type)
	}
	if resp.Assignments["greeting"] != "hi" {
		t.Fatalf("Fields[greeting] = %#v, want %q", resp.Assignments["greeting"], "hi")
	}
}
