package expression

import "slices"

// Set stores sorted, unique names for deterministic evaluation.
type Set []string

// NewSet builds a Set from items, sorting and removing duplicates.
func NewSet(items ...string) Set {
	return sortedSet(slices.Clone(items))
}

func sortedSet(out Set) Set {
	if len(out) == 0 {
		return Set{}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Union returns the sorted set of names present in s or o.
func (s Set) Union(o Set) Set {
	return sortedSet(slices.Concat(s, o))
}

// Intersect returns the sorted set of names present in both s and o.
func (s Set) Intersect(o Set) Set {
	return s.filter(o, true)
}

// Diff returns the sorted set of names present in s but not in o.
func (s Set) Diff(o Set) Set {
	return s.filter(o, false)
}

func (s Set) filter(o Set, keepMatches bool) Set {
	present := make(map[string]struct{}, len(o))
	for _, v := range o {
		present[v] = struct{}{}
	}
	out := make(Set, 0, len(s))
	for _, v := range s {
		if _, ok := present[v]; ok == keepMatches {
			out = append(out, v)
		}
	}
	return out
}
