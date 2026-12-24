package commands

import (
	"errors"
	"testing"
)

func TestWithEnv(t *testing.T) {
	body := "stat -c '%a' -- '/tmp/x'"

	t.Run("empty env is a no-op", func(t *testing.T) {
		got, err := WithEnv(body, nil)
		if err != nil {
			t.Fatalf("WithEnv error = %v", err)
		}
		if got != body {
			t.Errorf("WithEnv(body, nil) = %q, want %q", got, body)
		}
	})

	t.Run("keys are sorted for a deterministic result", func(t *testing.T) {
		env := map[string]string{"LANG": "C", "LC_ALL": "C"}
		got, err := WithEnv(body, env)
		if err != nil {
			t.Fatalf("WithEnv error = %v", err)
		}
		want := "env LANG='C' LC_ALL='C' " + body
		if got != want {
			t.Errorf("WithEnv(...) = %q, want %q", got, want)
		}
	})

	t.Run("value is quoted against injection", func(t *testing.T) {
		env := map[string]string{"FOO": "bar; rm -rf /"}
		got, err := WithEnv(body, env)
		if err != nil {
			t.Fatalf("WithEnv error = %v", err)
		}
		want := "env FOO='bar; rm -rf /' " + body
		if got != want {
			t.Errorf("WithEnv(...) = %q, want %q", got, want)
		}
	})

	t.Run("invalid key is refused", func(t *testing.T) {
		env := map[string]string{"FOO; rm -rf /": "bar"}
		_, err := WithEnv(body, env)
		if err == nil {
			t.Fatal("WithEnv error = nil, want an InvalidEnvKeyError")
		}
		var keyErr *InvalidEnvKeyError
		if !errors.As(err, &keyErr) {
			t.Errorf("WithEnv error type = %T, want *InvalidEnvKeyError", err)
		}
	})
}

func TestWithShellEnv(t *testing.T) {
	t.Run("no env still runs through an explicit shell", func(t *testing.T) {
		got, err := WithShellEnv("echo hi | grep hi", nil)
		if err != nil {
			t.Fatalf("WithShellEnv error = %v", err)
		}
		want := `/usr/bin/env sh -c 'echo hi | grep hi'`
		if got != want {
			t.Errorf("WithShellEnv(...) = %q, want %q", got, want)
		}
	})

	t.Run("env reaches the whole pipeline, not just the first word", func(t *testing.T) {
		got, err := WithShellEnv("echo $FOO | grep hi", map[string]string{"FOO": "bar"})
		if err != nil {
			t.Fatalf("WithShellEnv error = %v", err)
		}
		want := `env FOO='bar' /usr/bin/env sh -c 'echo $FOO | grep hi'`
		if got != want {
			t.Errorf("WithShellEnv(...) = %q, want %q", got, want)
		}
	})

	t.Run("a hostile command is quoted as one argument, not scanned", func(t *testing.T) {
		got, err := WithShellEnv("echo $(rm -rf /); cat /etc/passwd", nil)
		if err != nil {
			t.Fatalf("WithShellEnv error = %v", err)
		}
		want := `/usr/bin/env sh -c 'echo $(rm -rf /); cat /etc/passwd'`
		if got != want {
			t.Errorf("WithShellEnv(...) = %q, want %q", got, want)
		}
	})

	t.Run("invalid key is refused", func(t *testing.T) {
		_, err := WithShellEnv("echo hi", map[string]string{"FOO; rm -rf /": "bar"})
		if err == nil {
			t.Fatal("WithShellEnv error = nil, want an InvalidEnvKeyError")
		}
		var keyErr *InvalidEnvKeyError
		if !errors.As(err, &keyErr) {
			t.Errorf("WithShellEnv error type = %T, want *InvalidEnvKeyError", err)
		}
	})
}

func TestWithSudo(t *testing.T) {
	body := "stat -c '%a' -- '/tmp/x'"
	got, err := WithSudo(body, "deploy")
	if err != nil {
		t.Fatalf("WithSudo error = %v", err)
	}
	want := `sudo -u 'deploy' /usr/bin/env sh -c 'stat -c '\''%a'\'' -- '\''/tmp/x'\'''`
	if got != want {
		t.Errorf("WithSudo(...) = %q, want %q", got, want)
	}
}

func TestWithSudoHostileUser(t *testing.T) {
	_, err := WithSudo("stat -- '/tmp/x'", "deploy; rm -rf /")
	if err != nil {
		t.Fatalf("WithSudo error = %v", err)
	}
}

func TestWithEnvReportsFirstInvalidKeyInOrder(t *testing.T) {
	env := map[string]string{"bad-b": "b", "bad-a": "a"}
	for i := range 100 {
		_, err := WithEnv("true", env)
		var invalid *InvalidEnvKeyError
		if !errors.As(err, &invalid) || invalid.Key != "bad-a" {
			t.Fatalf("run %d: WithEnv error = %v, want invalid key bad-a", i, err)
		}
	}
}
