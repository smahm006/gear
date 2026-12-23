// aggregate.go builds the one saved envelope a loop task binds under its
// save name (D15-D16): the rolled-up changed/failed/skipped verdict
// alongside every executed item's own result, keyed when the loop
// selected one and ordered otherwise. A task with no save name never
// needs the per-item payload at all, so a caller tracking only the
// rolled-up verdict for a large loop can skip building it entirely
// (bounded memory on large unsaved loops).

package exchange

// AggregateEntry is one loop iteration's contribution to a saved
// aggregate: the original item bound as vars["item"] during that
// iteration, alongside its completed result envelope.
type AggregateEntry struct {
	Key    string
	Item   any
	Result Result
}

// BuildAggregate assembles one loop task's saved result. entries is nil
// for a task with no save name - only the rolled-up verdict is computed
// in that case, never the per-item payload, however large the loop.
func BuildAggregate(keyed bool, entries []AggregateEntry, changed, failed, skipped bool) Result {
	result := Result{
		"changed": changed,
		"failed":  failed,
		"skipped": skipped,
	}
	if entries == nil {
		return result
	}
	result["results"] = buildResults(keyed, entries)
	return result
}

// EmptyAggregate is a loop's saved result when with.items resolved to an
// explicit, empty collection (D15): no item ever ran, but the shape of
// results - an ordered list or a mapping - still matches what the same
// source would have produced with entries.
func EmptyAggregate(keyed bool) Result {
	result := Result{
		"changed":     false,
		"failed":      false,
		"skipped":     true,
		"skip_reason": string(SkipEmptyItems),
	}
	if keyed {
		result["results"] = map[string]interface{}{}
	} else {
		result["results"] = []interface{}{}
	}
	return result
}

func buildResults(keyed bool, entries []AggregateEntry) any {
	if keyed {
		m := make(map[string]interface{}, len(entries))
		for _, e := range entries {
			m[e.Key] = itemEnvelope(e)
		}
		return m
	}
	list := make([]interface{}, len(entries))
	for i, e := range entries {
		list[i] = itemEnvelope(e)
	}
	return list
}

// itemEnvelope copies e.Result so later entries can never alias or
// mutate an earlier one, then adds the original item alongside the
// ordinary result fields.
func itemEnvelope(e AggregateEntry) Result {
	item := make(Result, len(e.Result)+1)
	for k, v := range e.Result {
		item[k] = v
	}
	item["item"] = e.Item
	return item
}
