package commands

import (
	"errors"
	"testing"
)

func TestQuote(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "empty", input: "", want: "''"},
		{name: "plain", input: "hello", want: "'hello'"},
		{
			name:  "embedded single quotes",
			input: "it's multiple''''quotes /path/with spaces/and'quotes",
			want:  `'it'\''s multiple'\'''\'''\'''\''quotes /path/with spaces/and'\''quotes'`,
		},
		{
			name:  "metacharacters",
			input: "-|&&;<>()$`\"\\\n\n*?[]#~!{} \t",
			want:  "'-|&&;<>()$`\"\\\n\n*?[]#~!{} \t'",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := tt.input

			got := quote(input)

			if got != tt.want {
				t.Errorf("quote(%q) = %q, want %q", input, got, tt.want)
			}
		})
	}
}

func TestAssertQuoted(t *testing.T) {
	tests := []struct {
		name    string
		command string
	}{
		{name: "bare semicolon", command: "stat -- /tmp/x; rm -rf /"},
		{name: "bare pipe", command: "stat -- /tmp/x | cat"},
		{name: "bare dollar", command: "stat -- $HOME"},
		{name: "bare backtick", command: "stat -- `whoami`"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			command := tt.command

			err := assertQuoted(command)

			var unsafe *UnsafeCommandError
			if !errors.As(err, &unsafe) {
				t.Errorf("assertQuoted(%q) error = %v, want *UnsafeCommandError", command, err)
			}
		})
	}
}
