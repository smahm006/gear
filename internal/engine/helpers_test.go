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

// loopItems builds an engine.Task.Items resolver from a fixed, per-host
// item map - the production resolver instead reads with.items against a
// host's own variables, but the scheduling contract under test here does
// not depend on how items were sourced.
func loopItems(byHost map[string][]string, keyed bool) func(context.Context, *Host) ([]LoopItem, bool, error) {
	return func(_ context.Context, h *Host) ([]LoopItem, bool, error) {
		values := byHost[h.Name]
		items := make([]LoopItem, len(values))
		for i, v := range values {
			items[i] = LoopItem{Value: v, Key: v}
		}
		return items, keyed, nil
	}
}

// bindItemAdmit is a minimal Admit that binds vars["item"] the way
// package tasks does for a real loop attempt, without any target or
// delegation machinery to get in the way of the scheduling assertions.
func bindItemAdmit(ctx context.Context, h *Host, item any) (func(), error) {
	h.Vars = map[string]interface{}{"host": h.Name, "item": item}
	return func() {}, nil
}
