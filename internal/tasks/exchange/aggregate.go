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

// EmptyAggregate preserves the result shape of a skipped empty loop.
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
