package engine

import (
	"context"

	"github.com/smahm006/gear/internal/exchange"
)

// blockResult belongs to one host and contains only direct children.
// Both schedulers use the same failure and reporting rules at block exit.
type blockResult struct {
	changed, failed, executed, potential bool
	previewed, sensitive                 bool
	stopped                              bool
	disposition                          exchange.Disposition
	err                                  error
	entries                              []exchange.BlockChildEntry
}

func (b *blockResult) add(out TaskOutcome, save bool) {
	b.sensitive = b.sensitive || out.Sensitive
	if out.Err != nil {
		b.err = out.Err
		b.stopped = true
		return
	}
	b.executed = b.executed || out.Response.Type != exchange.Skipped
	b.changed = b.changed || out.Result["changed"] == true
	b.failed = b.failed || out.Result["failed"] == true
	b.potential = b.potential || out.Response.Potential
	b.previewed = b.previewed || out.Result["check_mode"] == true
	if save && out.Save != "" {
		b.entries = append(b.entries, exchange.BlockChildEntry{Save: out.Save, Result: out.Result})
	}
	if out.Failed() {
		b.failed = true
		b.stopped = true
		b.disposition = out.Response.Disposition
	}
}

func blockOutcome(t Task, host string) TaskOutcome {
	return TaskOutcome{Host: host, Task: t.Name, Role: t.Role, Save: t.Save, Aggregate: true, Sensitive: t.Sensitive}
}

// markPreview distinguishes predicted aggregate changes from applied ones.
func markPreview(result exchange.Result, previewed bool) {
	if previewed {
		result["check_mode"] = true
	}
}

func (b *blockResult) finalize(t Task, h Host, check bool) TaskOutcome {
	out := blockOutcome(t, h.Name)
	out.Sensitive = out.Sensitive || b.sensitive
	if b.err != nil {
		out.Err = b.err
		return out
	}
	out.Response = &exchange.TaskResponse{Type: aggregateVerdict(b.changed, b.failed, !b.executed), CheckMode: check, Potential: b.potential}
	out.Result = exchange.BuildBlockAggregate(t.Save != "", b.entries, b.changed, b.failed, !b.executed)
	markPreview(out.Result, b.previewed)
	if b.disposition == exchange.Abort {
		out.Response.Disposition = exchange.Abort
		return out
	}
	if b.failed && !b.stopped {
		// An ignored child remains visible without escalating at its parent.
		out.Response.Disposition = exchange.Ignore
	}
	if t.Report != nil {
		if err := t.Report(&out, h.Vars); err != nil {
			out.Err = err
			out.Diagnostic = true
			out.Result = nil
			return out
		}
	}
	if out.Response.Type == exchange.Failed && out.Response.Disposition != exchange.Ignore {
		out.Response.Disposition = t.OnFailure
		if !b.stopped {
			// No leaf failed the block, so nothing else explains it.
			out.Diagnostic = true
			out.Response.Message = "block failed by report.failed"
			out.Result["msg"] = out.Response.Message
		}
		if out.Response.Disposition == exchange.Abort && t.abort != nil {
			t.abort()
		}
	}
	return out
}

func (t Task) begin(ctx context.Context, h *Host, item any, check bool) (TaskOutcome, bool) {
	if t.Enter == nil {
		return TaskOutcome{}, true
	}
	entered, err := t.Enter(ctx, h, item)
	if entered && err == nil {
		return TaskOutcome{}, true
	}
	out := blockOutcome(t, h.Name)
	if err != nil {
		out.Err = err
		out.Diagnostic = true
		return out, false
	}
	out.Response = &exchange.TaskResponse{Type: exchange.Skipped, SkipReason: exchange.SkipCondition, CheckMode: check}
	out.Result = exchange.EmptyBlockAggregate(t.Save != "")
	markPreview(out.Result, check)
	return out, false
}

// runBlockOnce walks one independent subtree in host order or inside a loop.
func (t Task) runBlockOnce(ctx context.Context, h Host, check bool, sem capacity, item any, publish func(TaskOutcome)) TaskOutcome {
	if out, ok := t.begin(ctx, &h, item, check); !ok {
		return out
	}
	var b blockResult
	for _, child := range t.Children {
		child.abort = t.abort
		child.onDelay = t.onDelay
		out := child.run(ctx, h, check, sem, publish)
		b.add(out, t.Save != "")
		if b.stopped {
			break
		}
	}
	return b.finalize(t, h, check)
}
