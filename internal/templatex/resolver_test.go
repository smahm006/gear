package templatex

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/smahm006/gear/internal/secrets"
)

func TestResolver(t *testing.T) {
	t.Run("values keep their types", func(t *testing.T) {
		r := NewResolver("set", map[string]any{"count": int64(4), "name": "web"}, secrets.NewRegistry())
		input := map[string]any{"count": "{{ .count }}", "label": []any{"host {{ .count }}", "{{ .name }}", true}}
		want := map[string]any{"count": int64(4), "label": []any{"host 4", "web", true}}

		got := r.Value("vars", input)

		if err := r.Err(); err != nil {
			t.Fatalf("Err = %v", err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Value = %#v, want %#v", got, want)
		}
	})

	t.Run("secret is registered literally", func(t *testing.T) {
		registry := secrets.NewRegistry()
		r := NewResolver("user", map[string]any{"password": "{{admin}}"}, registry)

		got := r.Secret("password", "{{ .password }}")

		if got != "{{admin}}" || r.Err() != nil {
			t.Fatalf("Secret = %q, %v, want the value unevaluated", got, r.Err())
		}
		if masked := registry.Mask("is {{admin}}"); masked != "is ********" {
			t.Errorf("Mask = %q, want the value registered before return", masked)
		}
	})
}

func TestResolverErrors(t *testing.T) {
	skipped := map[string]any{"skipped": true, "skip_reason": "condition"}
	vars := map[string]any{"result": skipped, "token": "hunter2"}
	non_boolean, err := ParseCondition(".token")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name    string
		resolve func(*Resolver)
		want    string
	}{
		{name: "malformed template", resolve: func(r *Resolver) { r.String("cmd", "echo hunter2 {{") }, want: `shell: failed to resolve parameter "cmd"`},
		{name: "function failure", resolve: func(r *Resolver) { r.Value("cmd", "{{ int .token }}") }, want: `shell: failed to resolve parameter "cmd"`},
		{name: "missing variable", resolve: func(r *Resolver) { r.String("cmd", "hunter2 {{ .absent }}") }, want: `shell: failed to resolve parameter "cmd": undefined variable "absent"`},
		{name: "missing path", resolve: func(r *Resolver) { r.Lookup("vars", "absent.field") }, want: `shell: failed to resolve parameter "vars": undefined variable "absent"`},
		{name: "skipped output", resolve: func(r *Resolver) { r.Lookup("vars", "result.out") }, want: `shell: failed to resolve parameter "vars": result.out is unavailable because the producing task was skipped`},
		{name: "non boolean", resolve: func(r *Resolver) { r.Condition("that", non_boolean) }, want: `shell: failed to resolve parameter "that": condition must evaluate to true or false`},
		{name: "secret", resolve: func(r *Resolver) { r.Secret("password", "hunter2 {{ .absent }}") }, want: `shell: failed to resolve sensitive parameter "password"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := NewResolver("shell", vars, secrets.NewRegistry())

			tc.resolve(r)

			if err := r.Err(); err == nil || err.Error() != tc.want {
				t.Errorf("Err = %v, want %q", err, tc.want)
			}
		})
	}

	t.Run("first error stops later work", func(t *testing.T) {
		registry := secrets.NewRegistry()
		r := NewResolver("user", vars, registry)
		r.String("name", "{{ .absent }}")
		first := r.Err()

		secret := r.Secret("password", "{{ .token }}")
		value := r.Value("shell", "{{ .token }}")
		text := r.String("home", "{{ .token }}")

		if secret != "" || value != nil || text != "" {
			t.Errorf("later calls = %q, %v, %q, want zero values", secret, value, text)
		}
		var undefined *UndefinedPathError
		if r.Err() != first || !errors.As(first, &undefined) {
			t.Errorf("Err = %v, want the first error %v", r.Err(), first)
		}
		if masked := registry.Mask("hunter2"); !strings.Contains(masked, "hunter2") {
			t.Errorf("Mask = %q, want nothing registered after a failure", masked)
		}
		fresh := NewResolver("user", vars, registry)
		if got := fresh.String("name", "{{ .token }}"); got != "hunter2" || fresh.Err() != nil {
			t.Errorf("fresh resolver = %q, %v, want it to succeed", got, fresh.Err())
		}
	})
}
