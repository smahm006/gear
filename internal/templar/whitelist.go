package templar

import (
	"regexp"
	"text/template/parse"
)

// parse.Parse checks only name membership. Execution uses template
// builtins plus the two functions bound by Condition.Eval.
var validationFuncs = map[string]any{
	"eq": true, "ne": true, "lt": true, "le": true, "gt": true, "ge": true,
	"and": true, "or": true, "not": true,
	"isdefined": true, "contains": true,
}

// controlKeyword matches a condition that opens with a block action gear
// does not support. Those actions need a matching {{end}}, which a
// single-action condition can never supply, so text/template's own error for
// them ("unexpected EOF") never names the keyword the author actually wrote.
var controlKeyword = regexp.MustCompile(`^\s*(if|range|with|define)\b`)

// notDefined extracts the function name from text/template's own
// `function "x" not defined` parse error - how it reports any identifier
// absent from the funcs map passed to parse.Parse, which is exactly the
// signal a disallowed function (call, printf, len, ...) produces here.
var notDefined = regexp.MustCompile(`function "([^"]+)" not defined`)

// constructName names the top-level node type of a parsed condition, for an
// error that tells the author which construct they used.
func constructName(t parse.NodeType) string {
	switch t {
	case parse.NodeIf:
		return "if"
	case parse.NodeRange:
		return "range"
	case parse.NodeWith:
		return "with"
	case parse.NodeTemplate:
		return "template"
	case parse.NodeText:
		return "text outside a single action"
	default:
		return "that construct"
	}
}
