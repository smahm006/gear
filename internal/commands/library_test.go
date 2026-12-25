package commands

import (
	"errors"
	"testing"
)

func TestWithEnv(t *testing.T) {
	t.Run("keys are sorted for a deterministic result", func(t *testing.T) {
		body := "stat -c '%a' -- '/tmp/x'"
		env := map[string]string{"LANG": "C", "LC_ALL": "bar; rm -rf /"}

		got, err := WithEnv(body, env)

		if err != nil {
			t.Fatalf("WithEnv error = %v", err)
		}
		want := "env LANG='C' LC_ALL='bar; rm -rf /' " + body
		if got != want {
			t.Errorf("WithEnv(...) = %q, want %q", got, want)
		}
	})

	t.Run("first invalid key in order", func(t *testing.T) {
		env := map[string]string{"bad-b": "b", "bad-a": "a"}

		// Map iteration order is random, so one run could pass by luck.
		for i := range 100 {
			_, err := WithEnv("true", env)

			var invalid *InvalidEnvKeyError
			if !errors.As(err, &invalid) || invalid.Key != "bad-a" {
				t.Fatalf("run %d: WithEnv error = %v, want invalid key bad-a", i, err)
			}
		}
	})
}

func TestWithShellEnv(t *testing.T) {
	t.Run("env reaches the whole pipeline, not just the first word", func(t *testing.T) {
		env := map[string]string{"FOO": "bar"}

		got, err := WithShellEnv("echo $FOO | grep hi", env)

		if err != nil {
			t.Fatalf("WithShellEnv error = %v", err)
		}
		want := `env FOO='bar' /usr/bin/env sh -c 'echo $FOO | grep hi'`
		if got != want {
			t.Errorf("WithShellEnv(...) = %q, want %q", got, want)
		}
	})

	t.Run("a hostile command is quoted as one argument, not scanned", func(t *testing.T) {
		command := "echo $(rm -rf /); cat /etc/passwd"

		got, err := WithShellEnv(command, nil)

		if err != nil {
			t.Fatalf("WithShellEnv error = %v", err)
		}
		want := `/usr/bin/env sh -c 'echo $(rm -rf /); cat /etc/passwd'`
		if got != want {
			t.Errorf("WithShellEnv(...) = %q, want %q", got, want)
		}
	})

	t.Run("invalid key is refused", func(t *testing.T) {
		env := map[string]string{"FOO; rm -rf /": "bar"}

		_, err := WithShellEnv("echo hi", env)

		var keyErr *InvalidEnvKeyError
		if !errors.As(err, &keyErr) {
			t.Errorf("WithShellEnv error = %v, want *InvalidEnvKeyError", err)
		}
	})
}

func TestWithSudo(t *testing.T) {
	t.Run("quotes user and command", func(t *testing.T) {
		body := "stat -c '%a' -- '/tmp/x'"

		got, err := WithSudo(body, "deploy; rm -rf /")

		if err != nil {
			t.Fatalf("WithSudo error = %v", err)
		}
		want := `sudo -u 'deploy; rm -rf /' /usr/bin/env sh -c 'stat -c '\''%a'\'' -- '\''/tmp/x'\'''`
		if got != want {
			t.Errorf("WithSudo(...) = %q, want %q", got, want)
		}
	})
}
