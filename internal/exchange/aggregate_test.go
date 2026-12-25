package exchange

import "testing"

func TestBuildAggregate(t *testing.T) {
	t.Run("ordered list", func(t *testing.T) {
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
		first["out"] = "mutated"
		if entries[0].Result["out"] != "A" {
			t.Errorf("input out = %v after mutating a saved entry, want A", entries[0].Result["out"])
		}
	})

	t.Run("keyed", func(t *testing.T) {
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
	})

	t.Run("empty list", func(t *testing.T) {
		result := EmptyAggregate(false)

		list, ok := result["results"].([]interface{})
		if !ok || len(list) != 0 {
			t.Fatalf("results = %#v, want a non-nil empty list", result["results"])
		}
		if result["skip_reason"] != string(SkipEmptyItems) {
			t.Fatalf("skip_reason = %v, want %q", result["skip_reason"], SkipEmptyItems)
		}
	})
}
