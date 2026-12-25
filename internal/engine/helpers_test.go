package engine

import (
	"context"
	"sync"
)

func alwaysEnter(ctx context.Context, h *Host, item any) (bool, error) {
	h.Vars = map[string]interface{}{"host": h.Name}
	return true, nil
}

func conditionEnter(allowed map[string]bool) func(context.Context, *Host, any) (bool, error) {
	return func(ctx context.Context, h *Host, item any) (bool, error) {
		if !allowed[h.Name] {
			return false, nil
		}
		h.Vars = map[string]interface{}{"host": h.Name}
		return true, nil
	}
}

func aggregateFor(results []TaskOutcome, host, task string) *TaskOutcome {
	for i := range results {
		if results[i].Host == host && results[i].Task == task && results[i].Aggregate {
			return &results[i]
		}
	}
	return nil
}

func collectResults(results *[]TaskOutcome, mu *sync.Mutex) func(TaskOutcome) {
	return func(o TaskOutcome) {
		mu.Lock()
		*results = append(*results, o)
		mu.Unlock()
	}
}

func hostVarsAdmit() func(ctx context.Context, h *Host, item any) (func(), error) {
	return func(ctx context.Context, h *Host, item any) (func(), error) {
		h.Vars = map[string]interface{}{"host": h.Name}
		return func() {}, nil
	}
}
