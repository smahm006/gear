package tasks

import (
	"context"
	"time"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
)

// Only writes are retried. Ignore errors after the final attempt so
// ignore_errors never suppresses a retry. report wraps innermost, so a
// retried attempt reevaluates its own report override before the policy
// above it decides whether that attempt succeeded.
func decorateModule(m engine.Module, and *modules.And, report *Report) engine.Module {
	if report != nil {
		m = &reportPolicy{Module: m, report: report}
	}
	if and == nil || (and.Retry <= 0 && !and.IgnoreErrors) {
		return m
	}
	return &actionPolicy{Module: m, retries: and.Retry, delay: time.Duration(and.Delay) * time.Second, ignoreErrors: and.IgnoreErrors}
}

type actionPolicy struct {
	engine.Module
	retries      int
	delay        time.Duration
	ignoreErrors bool
}

func (p *actionPolicy) attempt(ctx context.Context, call func() (*exchange.TaskResponse, error)) (*exchange.TaskResponse, error) {
	for attempt := 0; ; attempt++ {
		resp, err := call()
		if err == nil && (resp == nil || resp.Type != exchange.Failed) {
			return resp, nil
		}
		if attempt >= p.retries {
			if p.ignoreErrors {
				return ignoredFailure(resp, err), nil
			}
			return resp, err
		}
		sleep(ctx, p.delay)
	}
}

func (p *actionPolicy) Create(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return p.attempt(ctx, func() (*exchange.TaskResponse, error) { return p.Module.Create(ctx, conn, req, vars) })
}

func (p *actionPolicy) Modify(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return p.attempt(ctx, func() (*exchange.TaskResponse, error) { return p.Module.Modify(ctx, conn, req, vars) })
}

func (p *actionPolicy) Remove(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return p.attempt(ctx, func() (*exchange.TaskResponse, error) { return p.Module.Remove(ctx, conn, req, vars) })
}

func (p *actionPolicy) Execute(ctx context.Context, conn connection.Connection, req *exchange.TaskRequest, vars map[string]interface{}) (*exchange.TaskResponse, error) {
	return p.attempt(ctx, func() (*exchange.TaskResponse, error) { return p.Module.Execute(ctx, conn, req, vars) })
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

func ignoredFailure(resp *exchange.TaskResponse, err error) *exchange.TaskResponse {
	message := "ignored error"
	switch {
	case err != nil:
		message = err.Error()
	case resp != nil && resp.Message != "":
		message = resp.Message
	}
	out := exchange.NewTaskResponse()
	out.Type = exchange.Skipped
	out.Message = message
	if resp != nil {
		out.Changes = resp.Changes
		out.CommandResult = resp.CommandResult
		out.Fields = resp.Fields
	}
	return out
}
