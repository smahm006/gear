package expression

// Resolver supplies the domain-specific half of evaluation: turning a leaf
// name into the set of things it denotes. limit resolves a name to hosts;
// tags resolves a name to tasks. Resolve returns an error only when name is
// not a recognized name at all - a typo. A recognized name that simply
// matches nothing in the current context (a group outside the play, a tag
// with no hits once combined with other filters) returns an empty Set with a
// nil error, so an intersection against it is empty rather than a failure.
type Resolver interface {
	Resolve(name string) (Set, error)
	// All returns the resolver's universe, used as the left side of a
	// leading NOT.
	All() (Set, error)
}

// Eval walks node, resolving leaves through r and combining them with the
// set algebra implied by Not/And/Or.
func Eval(node Node, r Resolver) (Set, error) {
	switch n := node.(type) {
	case *Ident:
		return r.Resolve(n.Name)
	case *Not:
		x, err := Eval(n.X, r)
		if err != nil {
			return nil, err
		}
		all, err := r.All()
		if err != nil {
			return nil, err
		}
		return all.Diff(x), nil
	case *And:
		x, err := Eval(n.X, r)
		if err != nil {
			return nil, err
		}
		y, err := Eval(n.Y, r)
		if err != nil {
			return nil, err
		}
		return x.Intersect(y), nil
	case *Or:
		x, err := Eval(n.X, r)
		if err != nil {
			return nil, err
		}
		y, err := Eval(n.Y, r)
		if err != nil {
			return nil, err
		}
		return x.Union(y), nil
	default:
		panic("expression: unknown node type")
	}
}
