package expression

import "strings"

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokIdent
	tokAnd
	tokOr
	tokNot
	tokLParen
	tokRParen
)

type token struct {
	kind tokenKind
	text string
	pos  int
}

// lex tokenizes expr. Identifiers are any run of characters other than
// whitespace and parens; the three keywords are matched case-sensitively
// against that run, same as the grammar's existing AND/OR/NOT convention.
func lex(expr string) []token {
	var toks []token
	i := 0
	for i < len(expr) {
		c := expr[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == '(':
			toks = append(toks, token{kind: tokLParen, text: "(", pos: i})
			i++
		case c == ')':
			toks = append(toks, token{kind: tokRParen, text: ")", pos: i})
			i++
		default:
			start := i
			for i < len(expr) && !strings.ContainsRune(" \t\n\r()", rune(expr[i])) {
				i++
			}
			word := expr[start:i]
			toks = append(toks, token{kind: keywordOrIdent(word), text: word, pos: start})
		}
	}
	toks = append(toks, token{kind: tokEOF, text: "", pos: len(expr)})
	return toks
}

func keywordOrIdent(word string) tokenKind {
	switch word {
	case "AND":
		return tokAnd
	case "OR":
		return tokOr
	case "NOT":
		return tokNot
	default:
		return tokIdent
	}
}
