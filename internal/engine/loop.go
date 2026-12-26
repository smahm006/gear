package engine

import (
	"context"
	"fmt"

	"github.com/smahm006/gear/internal/exchange"
)

// LoopItem binds Value to item across retries. Key identifies the saved result in
// keyed loops.
type LoopItem struct {
	Value any
	Key   string
}

// runLoop runs the host's items as one scheduling unit and retains completed
// results on early failure.
func (t Task) runLoop(ctx context.Context, h Host, check bool, sem capacity, publish func(TaskOutcome)) TaskOutcome {
	items, keyed, err := t.Items(ctx, &h)
	out := TaskOutcome{Host: h.Name, Task: t.Name, Role: t.Role, Save: t.Save, Module: t.Module, Aggregate: true, Sensitive: t.Sensitive}
	if err != nil {
		out.Diagnostic = true
		out.Err = err
		return out
	}
	if len(items) == 0 {
		out.Response = &exchange.TaskResponse{Type: exchange.Skipped, SkipReason: exchange.SkipEmptyItems, CheckMode: check}
		out.Result = exchange.EmptyAggregate(keyed)
		markPreview(out.Result, check)
		return out
	}

	save := t.Save != ""
	var entries []exchange.AggregateEntry
	changed, failed, allSkipped := false, false, true
	potential, previewed := false, false
	disposition := exchange.Drop
	stopped := false

	for i, item := range items {
		var one TaskOutcome
		if t.Children != nil {
			one = t.runBlockOnce(ctx, h, check, sem, item.Value, publish)
		} else {
			one = t.runAttempts(ctx, h, check, sem, item.Value)
		}
		one.Iteration = i + 1
		one.Save = ""
		out.Sensitive = out.Sensitive || one.Sensitive
		// An item's block already published its leaves. Only a failure the
		// block itself reported still needs announcing.
		if publish != nil && (!one.Aggregate || (one.Diagnostic && one.Err == nil)) {
			publish(one)
		}
		if one.Err != nil {
			out.Err = one.Err
			out.Diagnostic = one.Diagnostic
			return out
		}
		if one.Response == nil {
			out.Err = fmt.Errorf("task %q: item %d: module returned no response", t.Name, i+1)
			return out
		}
		if one.Response.Type != exchange.Skipped {
			allSkipped = false
		}
		if c, _ := one.Result["changed"].(bool); c {
			changed = true
		}
		if f, _ := one.Result["failed"].(bool); f {
			failed = true
		}
		if one.Response.Potential {
			potential = true
		}
		previewed = previewed || one.Result["check_mode"] == true
		if save {
			entries = append(entries, exchange.AggregateEntry{Key: item.Key, Item: item.Value, Result: one.Result})
		}
		if one.Failed() {
			// Never reached with Disposition == Ignore: outcome.Failed()
			// is false for an ignored failure, so only an unhandled one
			// stops the loop here.
			disposition = one.Response.Disposition
			stopped = true
			break
		}
	}
	if failed && !stopped {
		// The loop ran to completion despite a failure, so every one it
		// saw must have been ignored - an unhandled failure would have
		// broken out above instead, stamping its own disposition.
		disposition = exchange.Ignore
	}

	out.Response = &exchange.TaskResponse{Type: aggregateVerdict(changed, failed, allSkipped), Disposition: disposition, CheckMode: check, Potential: potential}
	out.Result = exchange.BuildAggregate(keyed, entries, changed, failed, allSkipped)
	markPreview(out.Result, previewed)
	return out
}
