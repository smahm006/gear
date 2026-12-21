package cmd

import "strings"

// shellMetachars are POSIX sh characters that change how the rest of the
// line is parsed - pipes, redirects, substitutions, quoting, globbing,
// comments and control characters. A character from this set appearing
// outside single quotes in a built command means a dynamic value reached
// the shell unquoted.
const shellMetachars = "|&;<>()$`\"\\\n*?[]#~!{}"

// quote wraps s in single quotes, the only quoting POSIX sh needs to make
// an arbitrary byte string into one word: nothing inside single quotes is
// special except a single quote itself, which is closed, escaped, and
// reopened.
func quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// assertQuoted is a defense-in-depth check run on every command this
// package builds: it fails if a shell metacharacter appears outside single
// quotes. Every builder quotes its interpolated values, so this should
// never trigger - it exists to catch a future builder that forgets to.
//
// It understands the one escape quote itself produces: closing a quoted
// span, an outside-quote `\'` standing for a literal quote, then
// reopening - e.g. what quote("it's") builds:
//
//	'it'\''s'
func assertQuoted(command string) error {
	runes := []rune(command)
	inQuote := false
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if inQuote {
			if r == '\'' {
				inQuote = false
			}
			continue
		}
		if r == '\'' {
			inQuote = true
			continue
		}
		if r == '\\' && i+1 < len(runes) && runes[i+1] == '\'' {
			i++ // the escaped quote itself needs no separate check
			continue
		}
		if strings.ContainsRune(shellMetachars, r) {
			return &UnsafeCommandError{Command: command, Char: r}
		}
	}
	return nil
}
