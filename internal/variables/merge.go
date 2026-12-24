// Package variables resolves variable sources and isolates mutable values across hosts.
package variables

// Merge returns a private snapshot of the layers, weakest first.
func Merge(layers ...map[string]any) map[string]any {
	out := make(map[string]any)
	for _, layer := range layers {
		Overlay(out, layer)
	}
	return out
}

// Overlay merges src into an exclusively owned destination. Only mappings
// merge recursively. Lists, scalars and explicit null replace weaker values.
func Overlay(dst, src map[string]any) {
	for key, value := range src {
		base, base_ok := dst[key].(map[string]any)
		overlay, overlay_ok := value.(map[string]any)
		if base_ok && overlay_ok {
			Overlay(base, overlay)
			continue
		}
		dst[key] = Copy(value)
	}
}

// Copy snapshots a YAML value, including maps nested in lists.
func Copy(value any) any {
	switch v := value.(type) {
	case map[string]any:
		return Merge(v)
	case map[any]any:
		// YAML uses interface keys when a nested mapping has non-string keys.
		out := make(map[any]any, len(v))
		for key, nested := range v {
			out[key] = Copy(nested)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, nested := range v {
			out[i] = Copy(nested)
		}
		return out
	default:
		return v
	}
}
