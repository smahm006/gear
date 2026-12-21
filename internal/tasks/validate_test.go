package tasks

import (
	"errors"
	"testing"

	"github.com/smahm006/gear/internal/tasks/modules"
)

func TestValidateSubscribeOutsideHandlersIsError(t *testing.T) {
	ts := []*Task{{Name: "restart nginx", With: &modules.With{Subscribe: "restart nginx"}}}
	err := Validate(ts, false)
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
	err := Validate(ts, true)
	if err == nil {
		t.Fatal("expected an error for a handler task missing subscribe")
	}
	var verr *ValidationError
	if !errors.As(err, &verr) || !errors.Is(verr.Err, ErrHandlerMissingSubscribe) {
		t.Fatalf("got %v, want ErrHandlerMissingSubscribe", err)
	}
}

func TestValidateNotifyIsAlwaysAnError(t *testing.T) {
	ts := []*Task{{Name: "write config", And: &modules.And{Notify: "restart nginx"}}}
	for _, handlers := range []bool{true, false} {
		err := Validate(ts, handlers)
		if err == nil {
			t.Fatalf("handlers=%v: expected notify to be rejected", handlers)
		}
		var verr *ValidationError
		if !errors.As(err, &verr) || !errors.Is(verr.Err, ErrNotifyNotImplemented) {
			t.Fatalf("handlers=%v: got %v, want ErrNotifyNotImplemented", handlers, err)
		}
	}
}

func TestValidateHandlerWithSubscribeIsFine(t *testing.T) {
	ts := []*Task{{Name: "restart nginx", With: &modules.With{Subscribe: "restart nginx"}}}
	if err := Validate(ts, true); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestValidateOrdinaryTaskIsFine(t *testing.T) {
	ts := []*Task{{Name: "install nginx"}}
	if err := Validate(ts, false); err != nil {
		t.Fatalf("Validate: %v", err)
	}
}

func TestValidateRejectsNull(t *testing.T) {
	var invalid *ValidationError
	if err := Validate(Tasks{nil}, false); !errors.As(err, &invalid) {
		t.Errorf("Validate returned %v, want *ValidationError", err)
	}
}
