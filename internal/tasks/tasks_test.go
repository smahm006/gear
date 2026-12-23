package tasks

import (
	"errors"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/tasks/modules"
	"github.com/smahm006/gear/internal/yamlx"
)

func decodeTasks(t *testing.T, doc string) (Tasks, error) {
	t.Helper()
	var ts Tasks
	err := yamlx.Unmarshal("", []byte(doc), &ts)
	return ts, err
}

func mustDecodeTasks(t *testing.T, doc string) Tasks {
	t.Helper()
	ts, err := decodeTasks(t, doc)
	if err != nil {
		t.Fatalf("decodeTasks(%q): %v", doc, err)
	}
	return ts
}

func TestTaskNormalMappingSyntaxStillLoads(t *testing.T) {
	ts, err := decodeTasks(t, "- !shell\n  name: greet\n  cmd: echo hi\n  save: result\n")
	if err != nil {
		t.Fatalf("decodeTasks: %v", err)
	}
	if len(ts) != 1 || ts[0].Name != "greet" {
		t.Fatalf("got %+v, want one task named greet", ts)
	}
	shell, ok := ts[0].Module.(*modules.Shell)
	if !ok || shell.Cmd != "echo hi" {
		t.Fatalf("Module = %#v, want shell with cmd", ts[0].Module)
	}
}

func TestTaskBareTagWithNoArgumentsDecodesThroughNormalValidation(t *testing.T) {
	// normalizeTaskNode only normalises the envelope; whether a bare tag is
	// actually acceptable is left to the module's own decode - shell
	// requires a command and rejects it (D20), but a module with no
	// required fields must decode cleanly from nothing at all.
	var holder struct {
		Value noArgsModule `yaml:"value"`
	}
	node := &yamlx.Node{Kind: yamlx.ScalarNode, Tag: "!noargs", Value: ""}
	normalized, err := normalizeTaskNode(node)
	if err != nil {
		t.Fatalf("normalizeTaskNode(bare tagged scalar): %v", err)
	}
	if normalized.Kind != yamlx.MappingNode || len(normalized.Content) != 0 {
		t.Fatalf("normalizeTaskNode(bare tagged scalar) = %+v, want an empty mapping", normalized)
	}
	if err := yamlx.Decode(normalized, &holder.Value); err != nil {
		t.Fatalf("decoding a bare parameterless module: %v", err)
	}
}

// noArgsModule proves a module with no required fields round-trips
// through a genuinely bare tag - nothing in the engine or module registry
// is specific to shell here, only the envelope splitting is.
type noArgsModule struct {
	Flag bool `yaml:"flag"`
}

func TestTaskBareScalarWithCustomTagAndValueIsRejected(t *testing.T) {
	_, err := decodeTasks(t, "- !shell hello\n")
	if err == nil {
		t.Fatal("decodeTasks(!shell hello) = nil error, want a rejection")
	}
}

func TestTaskUntaggedMappingIsMissingModuleTag(t *testing.T) {
	node := &yamlx.Node{Kind: yamlx.MappingNode, Tag: "!!map"}
	if _, err := normalizeTaskNode(node); !errors.Is(err, ErrMissingModuleTag) {
		t.Fatalf("normalizeTaskNode(untagged mapping) = %v, want ErrMissingModuleTag", err)
	}

	_, err := decodeTasks(t, "- {name: greet}\n")
	if err == nil || !strings.Contains(err.Error(), "no module tag") {
		t.Fatalf("decodeTasks(untagged mapping) = %v, want a missing-module-tag error", err)
	}
}

func TestTaskUntaggedScalarIsMissingModuleTag(t *testing.T) {
	node := &yamlx.Node{Kind: yamlx.ScalarNode, Tag: "!!null", Value: ""}
	if _, err := normalizeTaskNode(node); !errors.Is(err, ErrMissingModuleTag) {
		t.Fatalf("normalizeTaskNode(untagged null) = %v, want ErrMissingModuleTag", err)
	}
}

func TestTaskUnknownModuleTagIsError(t *testing.T) {
	_, err := decodeTasks(t, "- !bogus\n  cmd: echo hi\n")
	if err == nil {
		t.Fatal("decodeTasks(!bogus) = nil error, want unknown module")
	}
}

func TestTaskBareShellHasSpecificMissingCmdError(t *testing.T) {
	for _, doc := range []string{"- !shell\n", "- !shell {}\n"} {
		_, err := decodeTasks(t, doc)
		if err == nil || !strings.Contains(err.Error(), (&modules.MissingCmdError{}).Error()) {
			t.Fatalf("decodeTasks(%q) = %v, want a MissingCmdError", doc, err)
		}
	}
}

func TestTaskDuplicateKeysAreRejected(t *testing.T) {
	_, err := decodeTasks(t, "- !shell\n  cmd: echo hi\n  cmd: echo bye\n")
	if err == nil {
		t.Fatal("decodeTasks(duplicate cmd) = nil error, want a rejection")
	}
}

func TestTaskUnknownTopLevelKeyIsRejected(t *testing.T) {
	_, err := decodeTasks(t, "- !shell\n  cmd: echo hi\n  bogus: true\n")
	if err == nil {
		t.Fatal("decodeTasks(unknown module key) = nil error, want a rejection")
	}
}

func TestTaskUnsupportedWithModifierIsRejected(t *testing.T) {
	_, err := decodeTasks(t, "- !shell\n  cmd: echo hi\n  with:\n    bogus: true\n")
	if err == nil {
		t.Fatal("decodeTasks(unsupported with modifier) = nil error, want a rejection")
	}
}

func TestTaskUnsupportedAndModifierIsRejected(t *testing.T) {
	_, err := decodeTasks(t, "- !shell\n  cmd: echo hi\n  and:\n    bogus: true\n")
	if err == nil {
		t.Fatal("decodeTasks(unsupported and modifier) = nil error, want a rejection")
	}
}

func TestTaskRejectsInvalidModifiers(t *testing.T) {
	for _, field := range []string{"save: gear_check_mode", "report: {changed: 5}", "and: {delay: 0}", "and: {errors: ''}", "with: {sudo: ''}"} {
		if _, err := decodeTasks(t, "- !shell\n  cmd: echo hi\n  "+field+"\n"); err == nil {
			t.Errorf("decodeTasks accepted %q", field)
		}
	}
}

func TestFactsBareTagDecodesAsEveryField(t *testing.T) {
	ts, err := decodeTasks(t, "- !facts\n")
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
}

func TestInvalidControlInputs(t *testing.T) {
	for _, doc := range []string{
		"- !set {vars: {x: 1, x: 2}}",
		"- !set {vars: {x: {key: 1, key: 2}}}",
		"- !debug {vars: ''}",
		"- !debug {vars: null}",
		"- !debug {vars: [x, {}]}",
		"- !debug {vars: 'x | upper'}",
		"- !debug {vars: x, msg: ''}",
		"- !facts {gather: ''}",
		"- !facts {gather: []}",
		"- !facts {gather: null}",
	} {
		if _, err := decodeTasks(t, doc); err == nil {
			t.Errorf("decodeTasks(%q) succeeded, want invalid input error", doc)
		}
	}
}

func TestReservedItemBinding(t *testing.T) {
	for _, doc := range []string{"- !set {vars: {item: 1}}", "- !echo {msg: hi, save: item}"} {
		if _, err := decodeTasks(t, doc); err == nil {
			t.Errorf("decodeTasks(%q) succeeded, want reserved name error", doc)
		}
	}
}
