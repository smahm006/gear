package tasks

import (
	"fmt"
	"maps"
	"strconv"

	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/templatex"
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

// Report holds optional expressions for classifying a task attempt.
type Report struct {
	Changed *templatex.Condition
	Failed  *templatex.Condition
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

// parseReportExpr accepts a boolean or a boolean expression string.
func parseReportExpr(field string, node *yamlx.Node) (*templatex.Condition, error) {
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
	return templatex.ParseCondition(expr)
}

// apply evaluates both overrides against the raw outcome. A shell preview without
// output can leave notification delivery uncertain.
func (r *Report) apply(out *engine.TaskOutcome, vars map[string]any, notify bool) error {
	if notify && (shellPreview(out) || (out.Aggregate && out.Response.Type == exchange.Skipped && out.Response.Potential)) {
		r.applyPotential(out, vars)
		return nil
	}
	if r == nil || (r.Changed == nil && r.Failed == nil) {
		return nil
	}
	resp := out.Response
	query_preview := resp.CheckMode && out.Request != nil && out.Request.Type != exchange.NeedsExecution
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
	if r.Changed != nil {
		resp.Potential = false
	}
	if r.Failed != nil {
		// An explicit verdict is judged by this task's own and.errors, not
		// by the policy that let a block's child failure pass.
		resp.Disposition = exchange.Drop
	}
	switch {
	case failed:
		resp.Type = exchange.Failed
	case resp.CheckMode && !out.Aggregate && out.Request != nil:
		// Keep the query verdict separate from the predicted change.
	case changed:
		resp.Type = exchange.Executed
	default:
		resp.Type = exchange.Validated
	}
	return nil
}

func reportValue(condition *templatex.Condition, vars map[string]any, fallback bool) (bool, error) {
	if condition == nil {
		return fallback, nil
	}
	return condition.Eval(vars)
}

// shellPreview identifies a command skipped under check mode.
func shellPreview(out *engine.TaskOutcome) bool {
	resp := out.Response
	return resp.Type == exchange.Skipped && resp.CheckMode && out.Request != nil && out.Request.Type == exchange.NeedsExecution
}

// applyPotential preserves uncertainty unless the report rules out a
// change without consulting unavailable command output.
func (r *Report) applyPotential(out *engine.TaskOutcome, vars map[string]any) {
	if r == nil || r.Changed == nil {
		out.Response.Potential = true
		return
	}
	raw := make(map[string]any, len(vars)+len(out.Result))
	maps.Copy(raw, vars)
	maps.Copy(raw, out.Result)
	if shellPreview(out) {
		// A same-named host variable is not evidence from this command.
		delete(raw, "rc")
		delete(raw, "out")
		delete(raw, "err")
	}
	changed, err := r.Changed.Eval(raw)
	out.Response.Potential = err != nil || changed
}

func reportError(out *engine.TaskOutcome, axis string, err error) error {
	if !out.Response.CheckMode {
		return fmt.Errorf("report.%s: %w", axis, err)
	}
	out.Response.Message = fmt.Sprintf("uncertain preview for report.%s: %v", axis, err)
	out.Result["msg"] = out.Response.Message
	return nil
}
