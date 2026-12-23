package expression

// Resolver maps a name to hosts or tasks. Known names outside the current scope
// return an empty set. Unknown names return an error.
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
