// report.go implements D12: report.changed and report.failed reclassify
// one attempt's verdict without rewriting what the module actually did.
// Evaluation runs after the module's own raw response comes back and
// before any outcome consumer - save, events, retries, totals - sees it.

package tasks

import (
	"fmt"
	"maps"
	"strconv"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/templar"
	"github.com/smahm006/gear/internal/yamlx"
)

// InvalidReportValueError reports a report.changed or report.failed value
// that is neither a boolean nor a scalar expression - a list or mapping,
// which this keyword can never accept.
type InvalidReportValueError struct {
	Field string
}

func (e *InvalidReportValueError) Error() string {
	return fmt.Sprintf("report.%s must be a boolean or an expression string", e.Field)
}

// Report carries report.changed and report.failed (D12): a parsed,
// whitelist-validated condition evaluated against the current attempt's
// variables and typed result fields. A nil axis means the keyword was
// omitted - the module's own default verdict stands for that axis. An
// explicit YAML boolean is preserved distinctly from omission by compiling
// to the matching literal condition, so both forms evaluate through the
// same path at the same cost.
type Report struct {
	Changed *templar.Condition
	Failed  *templar.Condition
}

// UnmarshalYAML decodes report.changed and report.failed from either form
// at load time, so a malformed expression fails before any host runs.
func (r *Report) UnmarshalYAML(value *yamlx.Node) error {
	var fields struct {
		Changed yamlx.Node `yaml:"changed"`
		Failed  yamlx.Node `yaml:"failed"`
	}
	if err := yamlx.Decode(value, &fields); err != nil {
		return err
	}
	changed, err := parseReportExpr("changed", &fields.Changed)
	if err != nil {
		return err
	}
	failed, err := parseReportExpr("failed", &fields.Failed)
	if err != nil {
		return err
	}
	r.Changed, r.Failed = changed, failed
	return nil
}

// parseReportExpr accepts a native YAML boolean or a scalar expression
// string, bare or quoted, rejecting any other node shape. node's zero
// Kind means the key was absent entirely, distinct from an explicit
// value. A boolean compiles to the equivalent literal condition
// ("true"/"false") rather than being tracked separately, so a native YAML
// bool and the quoted string "true" evaluate identically.
func parseReportExpr(field string, node *yamlx.Node) (*templar.Condition, error) {
	if node.Kind == 0 {
		return nil, nil
	}
	if node.Kind != yamlx.ScalarNode || (node.Tag != "!!bool" && node.Tag != "!!str") {
		return nil, &InvalidReportValueError{Field: field}
	}
	expr := node.Value
	if node.Tag == "!!bool" {
		var b bool
		if err := yamlx.Decode(node, &b); err != nil {
			return nil, err
		}
		expr = strconv.FormatBool(b)
	}
	return templar.ParseCondition(expr)
}

// apply evaluates both axes against the same raw result. A shell preview
// has no process output. Query previews retain the query evidence even if
// the reported change differs or an expression cannot yet be resolved.
// notify is D6's own gate: only a task that actually declares and.notify
// needs its shell preview's Potential resolved at all - a plain preview
// with nothing to notify stays exactly the ordinary skip it always was.
func (r *Report) apply(out *engine.TaskOutcome, vars map[string]any, notify bool) error {
	if notify && shellPreview(out) {
		r.applyShellPreview(out, vars)
		return nil
	}
	if r == nil || (r.Changed == nil && r.Failed == nil) {
		return nil
	}
	resp := out.Response
	query_preview := resp.CheckMode && out.Request != nil && out.Request.Type != exchange.Execute
	if resp.Error != nil || (resp.Type == exchange.Skipped && !query_preview) {
		return nil
	}
	raw := make(map[string]any, len(vars)+len(out.Result))
	maps.Copy(raw, vars)
	maps.Copy(raw, out.Result)
	failed, err := reportValue(r.Failed, raw, out.Result["failed"].(bool))
	if err != nil {
		return reportError(out, "failed", err)
	}
	changed, err := reportValue(r.Changed, raw, out.Result["changed"].(bool))
	if err != nil {
		return reportError(out, "changed", err)
	}
	out.Result["failed"], out.Result["changed"] = failed, changed
	switch {
	case failed:
		resp.Type = exchange.Failed
	case resp.CheckMode:
		// Keep the query verdict separate from the predicted change.
	case changed:
		resp.Type = exchange.Executed
	default:
		resp.Type = exchange.Validated
	}
	return nil
}

func reportValue(condition *templar.Condition, vars map[string]any, fallback bool) (bool, error) {
	if condition == nil {
		return fallback, nil
	}
	return condition.Eval(vars)
}

// shellPreview reports a shell task previewed under --check (D6, D38): the
// command never ran, so none of the raw attempt fields report.changed
// might read - .rc, .out, .err - were ever produced. Distinct from a query
// preview, whose Query already observed real state to compare.
func shellPreview(out *engine.TaskOutcome) bool {
	resp := out.Response
	return resp.Type == exchange.Skipped && resp.CheckMode && out.Request != nil && out.Request.Type == exchange.Execute
}

// applyShellPreview resolves D6's "mark its possible notification as
// potential unless a known false change report rules it out". report.changed
// can only rule the notification out when it resolves without touching an
// unavailable attempt field - an omitted report.changed is exactly as
// unresolvable as one, since D12's own "a successful execution counts as
// changed" default is itself contingent on a command that never ran.
// Result's own "changed" field is left exactly as BuildResult computed it
// (always false here, D38) - Potential is the only place this uncertainty
// is recorded, so a preview never claims to know what it does not.
func (r *Report) applyShellPreview(out *engine.TaskOutcome, vars map[string]any) {
	if r == nil || r.Changed == nil {
		out.Response.Potential = true
		return
	}
	raw := make(map[string]any, len(vars)+len(out.Result))
	maps.Copy(raw, vars)
	maps.Copy(raw, out.Result)
	changed, err := r.Changed.Eval(raw)
	if err != nil {
		out.Response.Potential = true
		return
	}
	out.Response.Potential = changed
}

func reportError(out *engine.TaskOutcome, axis string, err error) error {
	if !out.Response.CheckMode {
		return fmt.Errorf("report.%s: %w", axis, err)
	}
	out.Response.Message = fmt.Sprintf("uncertain preview for report.%s: %v", axis, err)
	out.Result["msg"] = out.Response.Message
	return nil
}
