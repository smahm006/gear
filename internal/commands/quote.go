package commands

import "strings"

// shellMetachars lists characters that require quoting in generated shell commands.
const shellMetachars = "|&;<>()$`\"\\\n*?[]#~!{}"

// quote wraps s in single quotes, the only quoting POSIX sh needs to make
// an arbitrary byte string into one word: nothing inside single quotes is
// special except a single quote itself, which is closed, escaped, and
// reopened.
func quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// assertQuoted rejects unquoted shell metacharacters except escaped single quotes
// produced by quote.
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
