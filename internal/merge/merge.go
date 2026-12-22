// Package merge implements gear's one recursive merge operation (D18), used
// at every declarative variable boundary: inventory tiers, play vars_files,
// and role fallback layers. A single implementation means every boundary
// treats nested dictionaries, lists, scalars and null the same way.
package merge

// Layer recursively merges overlay onto base and returns a new map; neither
// input is mutated or aliased into the result. For a colliding key, nested
// maps on both sides merge recursively; lists, scalars, explicit null and
// any mismatched type replace the base value wholesale. A key only overlay
// sets is present, including when its value is null. Either argument may be
// nil.
func Layer(base, overlay map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(overlay))
	for key, value := range base {
		out[key] = deepCopy(value)
	}
	for key, value := range overlay {
		if baseMap, ok := out[key].(map[string]any); ok {
			if overlayMap, ok := value.(map[string]any); ok {
				out[key] = Layer(baseMap, overlayMap)
				continue
			}
		}
		out[key] = deepCopy(value)
	}
	return out
}

func deepCopy(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, nested := range v {
			out[key] = deepCopy(nested)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, nested := range v {
			out[i] = deepCopy(nested)
		}
		return out
	default:
		return v
	}
}
