// report.go implements D12: report.changed and report.failed reclassify
// one attempt's verdict without rewriting what the module actually did.
// Evaluation runs after the module's own raw response comes back and
// before any outcome consumer - save, events, retries, totals - sees it.

package tasks

import (
	"context"
	"fmt"
	"maps"

	"github.com/smahm006/gear/internal/connection"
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
	if node.Kind != yamlx.ScalarNode {
		return nil, &InvalidReportValueError{Field: field}
	}
	expr := node.Value
	if yamlx.NodeTag(node) == "!bool" {
		var b bool
		if err := yamlx.Decode(node, &b); err != nil {
			return nil, err
		}
		if b {
			expr = "true"
		} else {
			expr = "false"
		}
	}
	return templar.ParseCondition(expr)
}

// apply reclassifies resp's verdict per r, evaluated against vars merged
// with this attempt's typed result fields - fields win on a name
// collision, so a shell's own .rc is never shadowed by an unrelated host
// variable of the same name (D12). Skipped responses and infrastructure
// errors (resp.Error, or err from the module call itself) are untouched -
// reporting reclassifies a result the task actually produced, not an
// infrastructure failure that prevented one. A Report with neither axis
// set - "report:" alone - is a no-op, preserving the module's own verdict
// rather than collapsing it into the three generic buckets below for no
// reason.
func (r *Report) apply(resp *exchange.TaskResponse, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	if resp == nil || resp.Error != nil || resp.Type == exchange.Skipped {
		return resp, nil
	}
	if r.Changed == nil && r.Failed == nil {
		return resp, nil
	}

	condVars := mergeReportFields(vars, resp.Fields)

	failed := resp.Type == exchange.Failed
	if r.Failed != nil {
		v, err := r.Failed.Eval(condVars)
		if err != nil {
			resp.Type, resp.Error = exchange.Failed, err
			return resp, err
		}
		failed = v
	}
	if failed {
		resp.Type = exchange.Failed
		return resp, nil
	}

	changed := exchange.ChangedVerdict(resp.Type)
	if r.Changed != nil {
		v, err := r.Changed.Eval(condVars)
		if err != nil {
			resp.Type, resp.Error = exchange.Failed, err
			return resp, err
		}
		changed = v
	}
	if changed {
		resp.Type = exchange.Executed
	} else {
		resp.Type = exchange.Validated
	}
	return resp, nil
}

// mergeReportFields copies vars and layers fields over it, so evaluating a
// report expression never mutates the map callers share with the rest of
// this host's task.
func mergeReportFields(vars, fields map[string]interface{}) map[string]interface{} {
	merged := make(map[string]interface{}, len(vars)+len(fields))
	maps.Copy(merged, vars)
	maps.Copy(merged, fields)
	return merged
}

// reportPolicy wraps a module's write methods so report.changed and
// report.failed reevaluate against every attempt's own raw result,
// including each retry (D14), rather than once after the fact.
type reportPolicy struct {
	engine.Module
	report *Report
}

// Passive forwards to the wrapped module so engine.Passive still sees
// through the wrapper (D38) - report.changed/failed does not change
// whether a module needs a connection.
func (p *reportPolicy) Passive() bool {
	return engine.Passive(p.Module)
}

func (p *reportPolicy) call(vars map[string]interface{}, fn func() (*exchange.TaskResponse, error)) (*exchange.TaskResponse, error) {
	resp, err := fn()
	if err != nil {
		return resp, err
	}
	return p.report.apply(resp, vars)
}

func (p *reportPolicy) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return p.call(vars, func() (*exchange.TaskResponse, error) { return p.Module.Create(ctx, conn, req, vars) })
}

func (p *reportPolicy) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return p.call(vars, func() (*exchange.TaskResponse, error) { return p.Module.Modify(ctx, conn, req, vars) })
}

func (p *reportPolicy) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return p.call(vars, func() (*exchange.TaskResponse, error) { return p.Module.Remove(ctx, conn, req, vars) })
}

func (p *reportPolicy) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return p.call(vars, func() (*exchange.TaskResponse, error) { return p.Module.Execute(ctx, conn, req, vars) })
}
