package tasks

import (
	"context"
	"time"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/engine"
	"github.com/smahm006/gear/internal/tasks/exchange"
	"github.com/smahm006/gear/internal/tasks/modules"
)

// Only writes are retried. and.errors applies only after the final
// attempt, and only to a response the module itself reported as Failed -
// a Go error from the module call is always one of the fatal classes D13
// carves out (connection, template, validation, internal) and is never
// retried into ignore or abort. report wraps innermost, so a retried
// attempt reevaluates its own report override before the policy above it
// decides whether that attempt succeeded.
func decorateModule(m engine.Module, and *modules.And, report *Report) engine.Module {
	if report != nil {
		m = &reportPolicy{Module: m, report: report}
	}
	if and == nil || (and.Retry <= 0 && and.Policy() == modules.ErrorsFail) {
		return m
	}
	return &actionPolicy{Module: m, retries: and.Retry, delay: time.Duration(and.Delay) * time.Second, policy: and.Policy()}
}

type actionPolicy struct {
	engine.Module
	retries int
	delay   time.Duration
	policy  modules.ErrorPolicy
}

func (p *actionPolicy) attempt(ctx context.Context, call func() (*exchange.TaskResponse, error)) (*exchange.TaskResponse, error) {
	for attempt := 0; ; attempt++ {
		resp, err := call()
		if err == nil && (resp == nil || resp.Type != exchange.Failed) {
			return resp, nil
		}
		if attempt >= p.retries {
			if err == nil {
				resp = applyDisposition(resp, p.policy)
			}
			return resp, err
		}
		sleep(ctx, p.delay)
	}
}

// applyDisposition stamps resp with what and.errors says should happen to
// its host (D13), leaving Type, Message and every module field exactly as
// the attempt reported them - ignoring or aborting a failure must never
// hide that it happened.
func applyDisposition(resp *exchange.TaskResponse, policy modules.ErrorPolicy) *exchange.TaskResponse {
	switch policy {
	case modules.ErrorsIgnore:
		resp.Disposition = exchange.Ignore
	case modules.ErrorsAbort:
		resp.Disposition = exchange.Abort
	}
	return resp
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
