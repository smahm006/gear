package exchange

import "testing"

func TestBuildAggregateOrderedList(t *testing.T) {
	entries := []AggregateEntry{
		{Item: "a", Result: Result{"changed": false, "failed": false, "skipped": false, "out": "A"}},
		{Item: "b", Result: Result{"changed": true, "failed": false, "skipped": false, "out": "B"}},
	}
	result := BuildAggregate(false, entries, true, false, false)
	if result["changed"] != true || result["failed"] != false || result["skipped"] != false {
		t.Fatalf("rollup = %+v, want changed only", result)
	}
	list, ok := result["results"].([]interface{})
	if !ok || len(list) != 2 {
		t.Fatalf("results = %#v, want an ordered two-element list", result["results"])
	}
	first := list[0].(Result)
	if first["item"] != "a" || first["out"] != "A" {
		t.Fatalf("results[0] = %+v, want item a with out A", first)
	}
}

func TestBuildAggregateKeyedByExplicitKey(t *testing.T) {
	entries := []AggregateEntry{
		{Key: "redis", Item: "redis", Result: Result{"out": "redis-out"}},
		{Key: "nginx", Item: "nginx", Result: Result{"out": "nginx-out"}},
	}
	result := BuildAggregate(true, entries, false, false, true)
	m, ok := result["results"].(map[string]interface{})
	if !ok || len(m) != 2 {
		t.Fatalf("results = %#v, want a two-entry mapping", result["results"])
	}
	redis := m["redis"].(Result)
	if redis["out"] != "redis-out" || redis["item"] != "redis" {
		t.Fatalf("results[redis] = %+v, want out redis-out and item redis", redis)
	}
}

func TestBuildAggregateUnsavedSkipsResultsEntirely(t *testing.T) {
	// A task with no save name never needs the per-item payload - the
	// caller passes nil entries so a large loop never retains it.
	result := BuildAggregate(false, nil, false, false, true)
	if _, ok := result["results"]; ok {
		t.Fatalf("result[results] = %v, want absent for an unsaved loop", result["results"])
	}
	if result["skipped"] != true {
		t.Fatalf("skipped = %v, want true", result["skipped"])
	}
}

func TestBuildAggregateEntryIsolatesItsOwnCopy(t *testing.T) {
	shared := Result{"out": "original"}
	entries := []AggregateEntry{{Item: "a", Result: shared}}
	result := BuildAggregate(false, entries, false, false, false)
	list := result["results"].([]interface{})
	list[0].(Result)["out"] = "mutated"
	if shared["out"] != "original" {
		t.Fatalf("mutating a saved entry must never alias the original result map")
	}
}

func TestEmptyAggregateListShape(t *testing.T) {
	result := EmptyAggregate(false)
	list, ok := result["results"].([]interface{})
	if !ok || len(list) != 0 {
		t.Fatalf("results = %#v, want a non-nil empty list", result["results"])
	}
	if result["skip_reason"] != string(SkipEmptyItems) {
		t.Fatalf("skip_reason = %v, want %q", result["skip_reason"], SkipEmptyItems)
	}
}

func TestEmptyAggregateMappingShape(t *testing.T) {
	result := EmptyAggregate(true)
	m, ok := result["results"].(map[string]interface{})
	if !ok || len(m) != 0 {
		t.Fatalf("results = %#v, want a non-nil empty mapping", result["results"])
	}
}
