package engine

import (
	"context"
	"errors"
	"time"

	"github.com/smahm006/gear/internal/exchange"
	"github.com/smahm006/gear/internal/templatex"
)

// runAttempts repeats preparation, evaluation, query and action after a failed response.
// Release capacity before sleeping. Go errors are terminal.
func (t Task) runAttempts(ctx context.Context, h Host, check bool, sem capacity, item any) TaskOutcome {
	out := TaskOutcome{Host: h.Name, Task: t.Name, Role: t.Role, Save: t.Save, Module: t.Module, Sensitive: t.Sensitive}
	for attempt := 1; ; attempt++ {
		out.Request, out.Response, out.Result = nil, nil, nil
		if err := ctx.Err(); err != nil {
			out.Err = err
			return out
		}
		host := h
		release, err := t.admit(ctx, &host, item)
		if err != nil {
			out.Err = err
			return out
		}
		if err := sem.acquire(ctx); err != nil {
			release()
			out.Err = err
			return out
		}
		out.Err = t.attempt(ctx, &host, check, &out)
		release()
		if out.Err == nil {
			// A command suppressed by check mode was never attempted.
			previewed := out.Response.Type == exchange.Skipped && out.Request != nil && out.Request.Type == exchange.NeedsExecution
			// A failed query has no request but was still attempted.
			attempted := out.Request != nil || out.Response.Type == exchange.Failed
			if t.Retries > 0 && attempted && !previewed {
				out.Response.Attempts = attempt
			}
			out.Result, out.Err = exchange.BuildResult(out.Request, out.Response)
			if out.Err == nil && t.Report != nil {
				out.Err = t.Report(&out, host.Vars)
			}
		}
		retry := out.Err == nil && out.Response.Type == exchange.Failed && attempt <= t.Retries
		if out.Err != nil {
			out.Result = nil
		} else if !retry && out.Response.Type == exchange.Failed {
			if out.Response.Disposition == exchange.Drop {
				out.Response.Disposition = t.OnFailure
			}
			// Cancel queued work before releasing the fork or publishing events.
			if out.Response.Disposition == exchange.Abort && t.abort != nil {
				t.abort()
			}
		}
		sem.release()
		if !retry {
			return out
		}
		if t.onDelay != nil {
			t.onDelay()
		}
		sleep(ctx, t.Delay)
	}
}

// admit locks the target before requesting a fork.
func (t Task) admit(ctx context.Context, h *Host, item any) (func(), error) {
	if t.Admit == nil {
		return func() {}, nil
	}
	return t.Admit(ctx, h, item)
}

// attempt executes one admitted operation with a fresh Action. A false
// condition never evaluates one.
func (t Task) attempt(ctx context.Context, h *Host, check bool, out *TaskOutcome) error {
	if t.Prepare != nil {
		ready, err := t.Prepare(ctx, h)
		if err != nil {
			return err
		}
		if !ready {
			out.Response = &exchange.TaskResponse{Type: exchange.Skipped, SkipReason: exchange.SkipCondition, CheckMode: check}
			return nil
		}
	}
	resolver := templatex.NewResolver(t.Kind, h.Vars, t.Secrets)
	action, err := t.Module.Evaluate(resolver, t.Secrets)
	if err != nil {
		return err
	}
	if action == nil {
		return errors.New("module returned no action")
	}
	if t.Connect != nil {
		if err := t.Connect(ctx, h); err != nil {
			return err
		}
	}
	out.Request, out.Response, err = RunTask(ctx, h.Conn, action, check)
	return err
}

// sleep waits for d, or until ctx is cancelled, whichever comes first.
func sleep(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
	}
}
