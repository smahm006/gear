package tasks

import (
	"errors"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/yamlx"
)

func TestDecodeTaskRejectsInvalidInput(t *testing.T) {
	// naming returns a check for an error whose message contains want.
	naming := func(want string) func(error) bool {
		return func(err error) bool { return strings.Contains(err.Error(), want) }
	}
	for _, tc := range []struct {
		name, doc string
		matches   func(error) bool
	}{
		{name: "bare scalar with a value", doc: "- !shell hello\n"},
		{name: "untagged mapping", doc: "- {name: greet}\n", matches: naming("no module tag")},
		{name: "unknown module tag", doc: "- !bogus\n  cmd: echo hi\n"},
		{name: "bare shell without cmd", doc: "- !shell\n", matches: naming((&modules.MissingCmdError{}).Error())},
		{name: "duplicate task key", doc: "- !shell\n  cmd: echo hi\n  cmd: echo bye\n"},
		{name: "unknown shell key", doc: "- !shell\n  cmd: echo hi\n  bogus: true\n", matches: naming("bogus")},
		{name: "unsupported with modifier", doc: "- !shell\n  cmd: echo hi\n  with:\n    bogus: true\n"},
		{name: "reserved save name", doc: "- !shell\n  cmd: echo hi\n  save: gear_check_mode\n", matches: naming("gear_check_mode")},
		{name: "report value of the wrong type", doc: "- !shell\n  cmd: echo hi\n  report: {changed: 5}\n"},
		{
			name: "delay without retry", doc: "- !shell\n  cmd: echo hi\n  and: {delay: 0}\n",
			matches: naming((&modules.DelayRequiresRetryError{}).Error()),
		},
		{name: "empty errors policy", doc: "- !shell\n  cmd: echo hi\n  and: {errors: ''}\n"},
		{name: "empty sudo user", doc: "- !shell\n  cmd: echo hi\n  with: {sudo: ''}\n"},
		{name: "duplicate nested set key", doc: "- !set {vars: {x: {key: 1, key: 2}}}"},
		{
			name: "debug selector that is not a string", doc: "- !debug {vars: [x, {}]}",
			matches: naming((&modules.InvalidDebugVarsError{}).Error()),
		},
		{name: "debug selector with a pipe", doc: "- !debug {vars: 'x | upper'}"},
		{
			name: "debug vars with an empty msg", doc: "- !debug {vars: x, msg: ''}",
			matches: naming((&modules.MutuallyExclusiveDebugArgsError{}).Error()),
		},
		{name: "empty gather string", doc: "- !facts {gather: ''}"},
		{name: "empty gather list", doc: "- !facts {gather: []}"},
		{name: "null gather", doc: "- !facts {gather: null}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodeTasks(t, tc.doc)

			if err == nil {
				t.Fatalf("decodeTasks(%q) succeeded, want an error", tc.doc)
			}
			if tc.matches != nil && !tc.matches(err) {
				t.Errorf("decodeTasks(%q) = %v, want a different error", tc.doc, err)
			}
		})
	}

	t.Run("untagged scalar", func(t *testing.T) {
		node := &yamlx.Node{Kind: yamlx.ScalarNode, Tag: "!!null", Value: ""}

		_, err := normalizeTaskNode(node)

		if !errors.Is(err, ErrMissingModuleTag) {
			t.Fatalf("normalizeTaskNode(untagged null) = %v, want ErrMissingModuleTag", err)
		}
	})
}

func TestDecodeTaskAcceptsBareTag(t *testing.T) {
	t.Run("facts", func(t *testing.T) {
		doc := "- !facts\n"

		ts, err := decodeTasks(t, doc)

		if err != nil {
			t.Fatalf("decodeTasks: %v", err)
		}
		facts, ok := ts[0].Module.(*modules.Facts)
		if !ok {
			t.Fatalf("Module = %#v, want *modules.Facts", ts[0].Module)
		}
		if len(facts.Gather) == 0 {
			t.Fatal("Gather is empty, want every supported field")
		}
	})
}

func TestTaskUnsupportedAndModifierIsRejected(t *testing.T) {
	_, err := decodeTasks(t, "- !shell\n  cmd: echo hi\n  and:\n    bogus: true\n")

	if err == nil {
		t.Fatal("decodeTasks(unsupported and modifier) = nil error, want a rejection")
	}
}

func TestReservedItemBinding(t *testing.T) {
	_, err := decodeTasks(t, "- !set {vars: {item: 1}}")

	if err == nil {
		t.Error("decodeTasks(!set item) succeeded, want reserved name error")
	}
}
