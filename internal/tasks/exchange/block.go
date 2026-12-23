// block.go builds the one saved envelope a block task binds under its own
// save name (D16): the rolled-up changed/failed/skipped verdict for every
// executed direct child, alongside a "results" map keyed by each child's
// own save name - only for a saved block, and only the children that
// declared one themselves.

package exchange

// BlockChildEntry is one block's direct child contribution to its own
// saved aggregate (D16): Save names the key this child's Result appears
// under in the block's "results" map.
type BlockChildEntry struct {
	Save   string
	Result Result
}

// BuildBlockAggregate assembles one block's saved result. entries holds
// only the children that declared their own save name; save reports
// whether the block itself has one - an unsaved block never needs the
// "results" map at all, however many of its children saved their own.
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

// EmptyBlockAggregate is a block's saved result when its own
// with.condition evaluated false (D9) - no child ever ran.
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
