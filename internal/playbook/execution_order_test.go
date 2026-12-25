package playbook

import (
	"errors"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/cli"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/inventory"
	"github.com/smahm006/gear/internal/yamlx"
)

func TestExecutionOrder(t *testing.T) {
	t.Run("cli task overrides play host", func(t *testing.T) {
		inv := inventory.NewInventory()
		inv.Groups["web"] = inventory.NewGroup("web")
		path := writePlaybookFile(t, t.TempDir(), "site.yml", "- groups: [web]\n  execution_order: host\n")
		flags := &cli.Flags{PlaybookPath: path, ExecutionOrder: "task"}
		var p Playbook

		err := p.Load(flags, &cli.Config{}, inv)

		if err != nil {
			t.Fatalf("Playbook.Load: %v", err)
		}
		if got := p[0].executionOrder; got != engine.TaskOrder {
			t.Errorf("executionOrder = %v, want %v", got, engine.TaskOrder)
		}
	})

	for _, order := range []string{"task", "host"} {
		t.Run("play barrier in "+order+" order", func(t *testing.T) {
			testPlayBarrier(t, order)
		})
	}
}

func TestExecutionOrderRejectsInvalidInput(t *testing.T) {
	inv := inventory.NewInventory()
	inv.Groups["web"] = inventory.NewGroup("web")

	for _, tc := range []struct{ name, value, override string }{
		{name: "unknown value", value: "sideways"},
		{name: "independent under override", value: "independent", override: "task"},
		{name: "lockstep under override", value: "lockstep", override: "task"},
		{name: "empty string under override", value: `""`, override: "task"},
		{name: "null under override", value: "null", override: "task"},
		{name: "list under override", value: "[host]", override: "task"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writePlaybookFile(t, t.TempDir(), "site.yml", "- groups: [web]\n  execution_order: "+tc.value+"\n")
			var p Playbook

			err := p.Load(&cli.Flags{PlaybookPath: path, ExecutionOrder: tc.override}, &cli.Config{}, inv)

			var verr *PlayValidationError
			if !errors.As(err, &verr) {
				t.Errorf("Load(order=%s, override=%q) = %v, want *PlayValidationError", tc.value, tc.override, err)
			}
		})
	}

	for _, tc := range []struct{ name, body string }{
		{name: "role invocation", body: "roles: [{role: db, execution_order: host}]"},
		{name: "task modifier", body: "pre: [!shell {cmd: echo, with: {execution_order: host}}]"},
		{name: "task", body: "pre: [!shell {cmd: echo, execution_order: host}]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writePlaybookFile(t, t.TempDir(), "site.yml", "- groups: [web]\n  "+tc.body+"\n")
			var p Playbook

			err := p.Load(&cli.Flags{PlaybookPath: path}, &cli.Config{}, inv)

			var yerr yamlx.Errors
			var yone *yamlx.Error
			if (!errors.As(err, &yerr) && !errors.As(err, &yone)) || !strings.Contains(err.Error(), "execution_order") {
				t.Fatalf("Load(%s) = %v, want strict decoding error for execution_order", tc.body, err)
			}
		})
	}
}
