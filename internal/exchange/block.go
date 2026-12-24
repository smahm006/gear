package exchange

// BlockChildEntry pairs a direct child's save name with its result.
type BlockChildEntry struct {
	Save   string
	Result Result
}

// BuildBlockAggregate includes only named children in results. All executed
// children contribute to status.
func BuildBlockAggregate(save bool, entries []BlockChildEntry, changed, failed, skipped bool) Result {
	result := Result{
		"changed": changed,
		"failed":  failed,
		"skipped": skipped,
	}
	if !save {
		return result
	}
	m := make(map[string]interface{}, len(entries))
	for _, e := range entries {
		m[e.Save] = e.Result
	}
	result["results"] = m
	return result
}

// EmptyBlockAggregate represents a block skipped by its condition.
func EmptyBlockAggregate(save bool) Result {
	result := Result{
		"changed":     false,
		"failed":      false,
		"skipped":     true,
		"skip_reason": string(SkipCondition),
	}
	if save {
		result["results"] = map[string]interface{}{}
	}
	return result
}
