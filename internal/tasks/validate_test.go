package tasks

import (
	"errors"
	"testing"

	"github.com/smahm006/gear/internal/tasks/modules"
)

func TestValidateTasks(t *testing.T) {
	for _, tc := range []struct {
		name     string
		tasks    Tasks
		handlers bool
		want     error
	}{
		{
			name:  "subscribe outside handlers",
			tasks: Tasks{{Name: "restart nginx", With: &modules.With{Subscribe: "restart nginx"}}},
			want:  ErrSubscribeOutsideHandlers,
		},
		{name: "handler without subscribe", tasks: Tasks{{Name: "restart nginx"}}, handlers: true, want: ErrHandlerMissingSubscribe},
		{
			name:     "templated subscribe",
			tasks:    Tasks{{Name: "restart nginx", With: &modules.With{Subscribe: "{{ .name }}"}}},
			handlers: true,
			want:     ErrDynamicSubscribe,
		},
		{
			name:     "notify from handler",
			tasks:    Tasks{{Name: "restart nginx", With: &modules.With{Subscribe: "a"}, And: &modules.And{Notify: "b"}}},
			handlers: true,
			want:     ErrNotifyFromHandler,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := Validate(tc.tasks, tc.handlers, nil, nil)

			var invalid *ValidationError
			if !errors.As(err, &invalid) || !errors.Is(invalid.Err, tc.want) {
				t.Fatalf("Validate = %v, want %v", err, tc.want)
			}
		})
	}

	t.Run("capture on a control", func(t *testing.T) {
		// The block accepts its own default, the control inside it may not.
		ts := mustDecodeTasks(t, `
- !block
  output: {capture: none}
  tasks:
    - !echo {msg: hi, output: {capture: none}}
`)

		err := Validate(ts, false, nil, nil)

		if !errors.Is(err, ErrCaptureNotAllowed) {
			t.Fatalf("Validate = %v, want %v", err, ErrCaptureNotAllowed)
		}
	})

	t.Run("unmatched notify", func(t *testing.T) {
		ts := Tasks{{Name: "write config", And: &modules.And{Notify: "restart nginx"}}}

		err := Validate(ts, false, nil, nil)

		var invalid *ValidationError
		var unmatched *UnmatchedNotifyError
		if !errors.As(err, &invalid) || !errors.As(err, &unmatched) {
			t.Fatalf("Validate = %v, want UnmatchedNotifyError", err)
		}
	})

	t.Run("malformed templated notify", func(t *testing.T) {
		ts := Tasks{{Name: "write config", And: &modules.And{Notify: "{{ .signal"}}}

		err := Validate(ts, false, nil, nil)

		if err == nil {
			t.Fatal("expected a malformed templated notify to fail at load time")
		}
	})

	t.Run("templated notify is deferred", func(t *testing.T) {
		ts := Tasks{{Name: "write config", And: &modules.And{Notify: "{{ .signal }}"}}}

		err := Validate(ts, false, nil, nil)

		if err != nil {
			t.Fatalf("Validate: %v, want a templated name deferred to runtime", err)
		}
	})

	t.Run("valid handlers and notifications", func(t *testing.T) {
		handlers := Tasks{{Name: "restart nginx", With: &modules.With{Subscribe: "restart nginx"}}}
		ts := Tasks{{Name: "install nginx"}, {Name: "write config", And: &modules.And{Notify: "restart nginx"}}}

		err := Validate(ts, false, nil, handlers)
		handlerErr := Validate(handlers, true, nil, nil)

		if err != nil || handlerErr != nil {
			t.Fatalf("Validate = %v, %v, want both lists accepted", err, handlerErr)
		}
	})

	t.Run("null task", func(t *testing.T) {
		ts := Tasks{nil}

		err := Validate(ts, false, nil, nil)

		var invalid *ValidationError
		if !errors.As(err, &invalid) {
			t.Errorf("Validate returned %v, want *ValidationError", err)
		}
	})
}
