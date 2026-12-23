package tasks

import (
	"errors"
	"testing"

	"github.com/smahm006/gear/internal/tasks/modules"
)

func TestValidateSubscribeOutsideHandlersIsError(t *testing.T) {
	ts := []*Task{{Name: "restart nginx", With: &modules.With{Subscribe: "restart nginx"}}}
	err := Validate(ts, false, nil, nil)
	if err == nil {
		t.Fatal("expected an error for subscribe outside a handlers section")
	}
	var verr *ValidationError
	if !errors.As(err, &verr) || !errors.Is(verr.Err, ErrSubscribeOutsideHandlers) {
		t.Fatalf("got %v, want ErrSubscribeOutsideHandlers", err)
	}
}

func TestValidateHandlerWithoutSubscribeIsError(t *testing.T) {
	ts := []*Task{{Name: "restart nginx"}}
	err := Validate(ts, true, nil, nil)
	if err == nil {
		t.Fatal("expected an error for a handler task missing subscribe")
	}
	var verr *ValidationError
	if !errors.As(err, &verr) || !errors.Is(verr.Err, ErrHandlerMissingSubscribe) {
		t.Fatalf("got %v, want ErrHandlerMissingSubscribe", err)
	}
}

func TestValidateSubscribeTemplatedIsError(t *testing.T) {
	ts := []*Task{{Name: "restart nginx", With: &modules.With{Subscribe: "{{ .name }}"}}}
	err := Validate(ts, true, nil, nil)
	var verr *ValidationError
	if !errors.As(err, &verr) || !errors.Is(verr.Err, ErrDynamicSubscribe) {
		t.Fatalf("got %v, want ErrDynamicSubscribe", err)
	}
}

func TestValidateNotifyFromHandlerIsError(t *testing.T) {
	ts := []*Task{{Name: "restart nginx", With: &modules.With{Subscribe: "a"}, And: &modules.And{Notify: "b"}}}
	err := Validate(ts, true, nil, nil)
	var verr *ValidationError
	if !errors.As(err, &verr) || !errors.Is(verr.Err, ErrNotifyFromHandler) {
		t.Fatalf("got %v, want ErrNotifyFromHandler", err)
	}
}

func TestValidateUnmatchedStaticNotifyIsError(t *testing.T) {
	ts := []*Task{{Name: "write config", And: &modules.And{Notify: "restart nginx"}}}
	err := Validate(ts, false, nil, nil)
	var verr *ValidationError
	var unmatched *UnmatchedNotifyError
	if !errors.As(err, &verr) || !errors.As(err, &unmatched) {
		t.Fatalf("got %v, want UnmatchedNotifyError", err)
	}
}

func TestValidateMatchedStaticNotifyIsFine(t *testing.T) {
	play := []*Task{{Name: "restart nginx", With: &modules.With{Subscribe: "restart nginx"}}}
	ts := []*Task{{Name: "write config", And: &modules.And{Notify: "restart nginx"}}}
	if err := Validate(ts, false, nil, play); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestValidateTemplatedNotifySkipsMatchButChecksSyntax(t *testing.T) {
	ts := []*Task{{Name: "write config", And: &modules.And{Notify: "{{ .signal"}}}
	if err := Validate(ts, false, nil, nil); err == nil {
		t.Fatal("expected a malformed templated notify to fail at load time")
	}

	ts = []*Task{{Name: "write config", And: &modules.And{Notify: "{{ .signal }}"}}}
	if err := Validate(ts, false, nil, nil); err != nil {
		t.Fatalf("Validate: %v, want a templated name deferred to runtime", err)
	}
}

func TestValidateHandlerWithSubscribeIsFine(t *testing.T) {
	ts := []*Task{{Name: "restart nginx", With: &modules.With{Subscribe: "restart nginx"}}}
	if err := Validate(ts, true, nil, nil); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestValidateOrdinaryTaskIsFine(t *testing.T) {
	ts := []*Task{{Name: "install nginx"}}
	if err := Validate(ts, false, nil, nil); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestValidateRejectsNull(t *testing.T) {
	var invalid *ValidationError
	if err := Validate(Tasks{nil}, false, nil, nil); !errors.As(err, &invalid) {
		t.Errorf("Validate returned %v, want *ValidationError", err)
	}
}
