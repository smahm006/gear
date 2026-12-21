package cmd

import (
	"errors"
	"strings"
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
		{name: "space", input: "hello world", want: "'hello world'"},
		{name: "single quote", input: "it's", want: `'it'\''s'`},
		{name: "double quote", input: `say "hi"`, want: `'say "hi"'`},
		{name: "backtick", input: "`whoami`", want: "'`whoami`'"},
		{name: "dollar paren", input: "$(whoami)", want: "'$(whoami)'"},
		{name: "semicolon", input: "a; rm -rf /", want: "'a; rm -rf /'"},
		{name: "pipe", input: "a | b", want: "'a | b'"},
		{name: "ampersand", input: "a && b", want: "'a && b'"},
		{name: "newline", input: "a\nb", want: "'a\nb'"},
		{name: "glob", input: "*.txt", want: "'*.txt'"},
		{name: "backslash", input: `a\b`, want: `'a\b'`},
		{name: "leading dash", input: "-rf", want: "'-rf'"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := quote(tt.input); got != tt.want {
				t.Errorf("quote(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// TestQuoteRoundTrips feeds a hostile corpus through quote and confirms the
// result always parses back to the exact original string under POSIX sh
// quote-removal rules: a quoted span ends only at an unescaped closing
// quote, and the escape sequence below, found inside it, is quote-removed
// to a literal single quote:
//
//	'\''
func TestQuoteRoundTrips(t *testing.T) {
	hostile := []string{
		"",
		"plain",
		"with space",
		"it's a test",
		`"double quoted"`,
		"`backtick`",
		"$(command substitution)",
		"${parameter}",
		"a;b",
		"a|b",
		"a&b",
		"a<b>c",
		"a\nb\nc",
		"a\tb",
		"glob*?[abc]",
		"hash#comment",
		"tilde~expansion",
		"brace{a,b}",
		"bang!history",
		`back\slash`,
		"multiple''''quotes",
		"/path/with spaces/and'quotes",
	}
	for _, s := range hostile {
		if got := roundTripShellSingleQuote(quote(s)); got != s {
			t.Errorf("quote(%q) round-trips to %q", s, got)
		}
	}
}

// roundTripShellSingleQuote parses q, a string built only from single
// quoted spans and quote's own `\'` escape between them, applying POSIX sh
// quote-removal.
func roundTripShellSingleQuote(q string) string {
	runes := []rune(q)
	var b strings.Builder
	inQuote := false
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if inQuote {
			if r == '\'' {
				inQuote = false
			} else {
				b.WriteRune(r)
			}
			continue
		}
		if r == '\'' {
			inQuote = true
			continue
		}
		if r == '\\' && i+1 < len(runes) && runes[i+1] == '\'' {
			b.WriteRune('\'')
			i++
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func TestAssertQuoted(t *testing.T) {
	tests := []struct {
		name    string
		command string
		wantErr bool
	}{
		{name: "quoted metachars", command: "stat -- 'a;b|c&d'", wantErr: false},
		{name: "flags and dashes", command: "rm -rf -- '/tmp/x'", wantErr: false},
		{name: "bare semicolon", command: "stat -- /tmp/x; rm -rf /", wantErr: true},
		{name: "bare pipe", command: "stat -- /tmp/x | cat", wantErr: true},
		{name: "bare dollar", command: "stat -- $HOME", wantErr: true},
		{name: "bare backtick", command: "stat -- `whoami`", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := assertQuoted(tt.command)
			if (err != nil) != tt.wantErr {
				t.Errorf("assertQuoted(%q) error = %v, wantErr %v", tt.command, err, tt.wantErr)
			}
			var unsafe *UnsafeCommandError
			if err != nil && !errors.As(err, &unsafe) {
				t.Errorf("assertQuoted(%q) error type = %T, want *UnsafeCommandError", tt.command, err)
			}
		})
	}
}
