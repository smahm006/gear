package tasks

import (
	"errors"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/tasks/modules"
)

func TestBlockLoadsNestedTasksRecursively(t *testing.T) {
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  tasks:
    - !shell
      name: inner
      cmd: echo hi
      save: result
    - !block
      name: nested
      tasks:
        - !echo
          name: deepest
          msg: hi
`)
	if len(ts) != 1 || ts[0].Block == nil {
		t.Fatalf("got %+v, want one block task", ts)
	}
	outer := ts[0].Block.Tasks
	if len(outer) != 2 {
		t.Fatalf("outer block has %d children, want 2", len(outer))
	}
	shell, ok := outer[0].Module.(*modules.Shell)
	if !ok || shell.Cmd != "echo hi" {
		t.Fatalf("outer[0].Module = %#v, want shell echo hi", outer[0].Module)
	}
	nested := outer[1]
	if nested.Block == nil || len(nested.Block.Tasks) != 1 || nested.Block.Tasks[0].Name != "deepest" {
		t.Fatalf("nested block = %+v, want one child named deepest", nested.Block)
	}
}

func TestBlockRejectsEmptyTasksList(t *testing.T) {
	_, err := decodeTasks(t, "- !block\n  name: outer\n  tasks: []\n")
	if err == nil || !strings.Contains(err.Error(), ErrEmptyBlock.Error()) {
		t.Fatalf("decodeTasks(empty block) = %v, want ErrEmptyBlock", err)
	}
}

func TestBlockRejectsOmittedTasksList(t *testing.T) {
	_, err := decodeTasks(t, "- !block\n  name: outer\n")
	if err == nil || !strings.Contains(err.Error(), ErrEmptyBlock.Error()) {
		t.Fatalf("decodeTasks(block with no tasks key) = %v, want ErrEmptyBlock", err)
	}
}

func TestBlockRejectsRetry(t *testing.T) {
	_, err := decodeTasks(t, "- !block\n  name: outer\n  tasks:\n    - !echo\n      msg: hi\n  and:\n    retry: 3\n")
	if err == nil || !strings.Contains(err.Error(), ErrBlockRetryNotAllowed.Error()) {
		t.Fatalf("decodeTasks(block with retry) = %v, want ErrBlockRetryNotAllowed", err)
	}
}

func TestBlockRejectsDelay(t *testing.T) {
	_, err := decodeTasks(t, "- !block\n  name: outer\n  tasks:\n    - !echo\n      msg: hi\n  and:\n    retry: 1\n    delay: 5\n")
	if err == nil || !strings.Contains(err.Error(), ErrBlockRetryNotAllowed.Error()) {
		t.Fatalf("decodeTasks(block with delay) = %v, want ErrBlockRetryNotAllowed", err)
	}
}

func TestBlockChildRetryStillAllowed(t *testing.T) {
	// D9: and.retry/delay is rejected on the block itself, not on its
	// children, which may retry independently.
	ts := mustDecodeTasks(t, "- !block\n  name: outer\n  tasks:\n    - !echo\n      msg: hi\n      and:\n        retry: 3\n        delay: 1\n")
	if ts[0].Block.Tasks[0].And.Retry != 3 {
		t.Fatalf("child retry = %+v, want 3", ts[0].Block.Tasks[0].And)
	}
}

func TestValidateRejectsDuplicateSaveInSavedBlock(t *testing.T) {
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  save: configuration
  tasks:
    - !echo
      msg: a
      save: main_config
    - !echo
      msg: b
      save: main_config
`)
	err := Validate(ts, false, nil, nil)
	var dup *DuplicateBlockSaveError
	if !errors.As(err, &dup) || dup.Save != "main_config" {
		t.Fatalf("Validate(duplicate saves) = %v, want DuplicateBlockSaveError(main_config)", err)
	}
}

func TestValidateAllowsDuplicateSaveWhenBlockItselfIsNotSaved(t *testing.T) {
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  tasks:
    - !echo
      msg: a
      save: result
    - !echo
      msg: b
      save: result
`)
	if err := Validate(ts, false, nil, nil); err != nil {
		t.Fatalf("Validate(unsaved block with duplicate child saves) = %v, want nil", err)
	}
}

func TestValidateAllowsDuplicateSaveAcrossDifferentBlocks(t *testing.T) {
	ts := mustDecodeTasks(t, `
- !block
  name: first
  save: a
  tasks:
    - !echo
      msg: x
      save: shared
- !block
  name: second
  save: b
  tasks:
    - !echo
      msg: y
      save: shared
`)
	if err := Validate(ts, false, nil, nil); err != nil {
		t.Fatalf("Validate(same save name in different blocks) = %v, want nil", err)
	}
}

func TestValidateRecursesIntoNestedBlocks(t *testing.T) {
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  tasks:
    - !block
      name: inner
      save: nested
      tasks:
        - !echo
          msg: a
          save: dup
        - !echo
          msg: b
          save: dup
`)
	err := Validate(ts, false, nil, nil)
	var dup *DuplicateBlockSaveError
	if !errors.As(err, &dup) {
		t.Fatalf("Validate(nested duplicate) = %v, want DuplicateBlockSaveError", err)
	}
}

func TestValidateRejectsSubscribeOnBlockOutsideHandlers(t *testing.T) {
	ts := mustDecodeTasks(t, "- !block\n  name: outer\n  with:\n    subscribe: reload\n  tasks:\n    - !echo\n      msg: hi\n")
	err := Validate(ts, false, nil, nil)
	if !errors.Is(err, ErrSubscribeOutsideHandlers) {
		t.Fatalf("Validate(block subscribe outside handlers) = %v, want ErrSubscribeOutsideHandlers", err)
	}
}

func TestBlockScopeMergesTagsWithRoleAndRestoresOutsideTheBlock(t *testing.T) {
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  with:
    tags: [nginx]
  tasks:
    - !echo
      name: inner
      msg: hi
- !echo
  name: sibling
  msg: bye
`)
	scoped := ts.Scoped("web", nil, []string{"deploy"}, nil, nil)
	block := scoped[0]
	inner := block.Block.Tasks[0]
	sibling := scoped[1]

	if !inner.hasTag("nginx") {
		t.Error("inner task should inherit the enclosing block's tag")
	}
	if !inner.hasTag("deploy") {
		t.Error("inner task should still inherit the role's tag through the block")
	}
	if sibling.hasTag("nginx") {
		t.Error("a sibling outside the block must not inherit the block's own tag")
	}
	if !sibling.hasTag("deploy") {
		t.Error("a sibling outside the block must still see the role's own tag")
	}
}

func TestBlockScopeNestedTagsAccumulate(t *testing.T) {
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  with:
    tags: [outer-tag]
  tasks:
    - !block
      name: inner
      with:
        tags: [inner-tag]
      tasks:
        - !echo
          name: leaf
          msg: hi
`)
	scoped := ts.Scoped("", nil, nil, nil, nil)
	leaf := scoped[0].Block.Tasks[0].Block.Tasks[0]
	if !leaf.hasTag("outer-tag") || !leaf.hasTag("inner-tag") {
		t.Errorf("leaf should inherit tags from every enclosing block")
	}
}

func TestBlockScopeSudoNearestWins(t *testing.T) {
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  with:
    sudo: root
  tasks:
    - !block
      name: inner
      tasks:
        - !echo
          name: leaf
          msg: hi
    - !block
      name: overridden
      with:
        sudo: carol
      tasks:
        - !echo
          name: leaf2
          msg: hi
`)
	scoped := ts.Scoped("", nil, nil, nil, nil)
	outer := scoped[0]
	inner := outer.Block.Tasks[0]
	leaf := inner.Block.Tasks[0]
	if user, set := leaf.scope.effectiveSudo(); !set || user != "root" {
		t.Errorf("leaf.scope.effectiveSudo() = (%q, %v), want (root, true) inherited from outer block", user, set)
	}

	overridden := outer.Block.Tasks[1]
	leaf2 := overridden.Block.Tasks[0]
	if user, set := leaf2.scope.effectiveSudo(); !set || user != "carol" {
		t.Errorf("leaf2.scope.effectiveSudo() = (%q, %v), want (carol, true) - nearest block wins", user, set)
	}
}

func TestBlockScopeSudoFalseCancelsInheritedEscalation(t *testing.T) {
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  with:
    sudo: root
  tasks:
    - !block
      name: inner
      with:
        sudo: false
      tasks:
        - !echo
          name: leaf
          msg: hi
`)
	scoped := ts.Scoped("", nil, nil, nil, nil)
	leaf := scoped[0].Block.Tasks[0].Block.Tasks[0]
	user := resolveSudo("cli-user", modules.SudoSetting{}, leaf.With, leaf.scope, nil)
	if user != "" {
		t.Errorf("resolveSudo = %q, want \"\" - with.sudo: false on the inner block cancels the outer block's escalation", user)
	}
}

func TestBlockScopeDelegateInheritsAndOverrides(t *testing.T) {
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  with:
    delegate_to: worker
  tasks:
    - !echo
      name: leaf
      msg: hi
    - !block
      name: inner
      with:
        delegate_to: other
      tasks:
        - !echo
          name: leaf2
          msg: hi
`)
	scoped := ts.Scoped("", nil, nil, nil, nil)
	leaf := scoped[0].Block.Tasks[0]
	if name, set := leaf.scope.effectiveDelegate(); !set || name != "worker" {
		t.Errorf("leaf delegate = (%q, %v), want (worker, true)", name, set)
	}
	leaf2 := scoped[0].Block.Tasks[1].Block.Tasks[0]
	if name, set := leaf2.scope.effectiveDelegate(); !set || name != "other" {
		t.Errorf("leaf2 delegate = (%q, %v), want (other, true) - nearest block wins", name, set)
	}
}

func TestFilterKeepsBlockWhenAnyDescendantMatchesAndPrunesTheRest(t *testing.T) {
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  tasks:
    - !echo
      name: matched
      msg: hi
      with:
        tags: [keep]
    - !echo
      name: unmatched
      msg: hi
- !echo
  name: untouched
  msg: hi
`)
	selected, err := ts.Filter("keep")
	if err != nil {
		t.Fatalf("Filter: %v", err)
	}
	block := ts[0]
	if !selected[block] {
		t.Fatal("block should be kept because one of its descendants matched")
	}
	if len(block.Block.Tasks) != 1 || block.Block.Tasks[0].Name != "matched" {
		t.Fatalf("block.Block.Tasks = %v, want only the matched child", names(block.Block.Tasks))
	}
	if selected[ts[1]] {
		t.Error("an untagged sibling outside the block must not be selected")
	}
}

func TestFilterSelectingBlockTagKeepsEveryChild(t *testing.T) {
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  with:
    tags: [nginx]
  tasks:
    - !echo
      name: a
      msg: hi
    - !echo
      name: b
      msg: hi
`)
	scoped := ts.Scoped("", nil, nil, nil, nil)
	selected, err := scoped.Filter("nginx")
	if err != nil {
		t.Fatalf("Filter: %v", err)
	}
	block := scoped[0]
	if !selected[block] || len(block.Block.Tasks) != 2 {
		t.Fatalf("selecting the block's own tag should keep every child, got %v", names(block.Block.Tasks))
	}
}

func TestFilterPrunesWholeBlockWhenNothingInsideMatches(t *testing.T) {
	ts := mustDecodeTasks(t, `
- !block
  name: outer
  tasks:
    - !echo
      name: a
      msg: hi
- !echo
  name: b
  msg: hi
  with:
    tags: [keep]
`)
	selected, err := ts.Filter("keep")
	if err != nil {
		t.Fatalf("Filter: %v", err)
	}
	if selected[ts[0]] {
		t.Error("a block with no matching descendant must not be selected")
	}
	if !selected[ts[1]] {
		t.Error("the matching sibling must still be selected")
	}
}

func TestBlockRejectsExplicitZeroRetries(t *testing.T) {
	_, err := decodeTasks(t, `- !block
  and: {retry: 0}
  tasks:
    - !fail
`)
	if err == nil || !strings.Contains(err.Error(), ErrBlockRetryNotAllowed.Error()) {
		t.Errorf("decodeTasks() = %v, want ErrBlockRetryNotAllowed", err)
	}
}

func TestFilterExcludesBlockWithoutSelectedChildren(t *testing.T) {
	ts := mustDecodeTasks(t, `
- !block
  tasks:
    - !echo {msg: hidden, with: {tags: [hidden]}}
`).Scoped("", nil, nil, nil, nil)
	got, err := selectTasks("NOT hidden", ts)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("selected %d empty blocks, want 0", len(got))
	}
}
