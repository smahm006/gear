package expression

// resolverFake resolves idents against a fixed universe and membership map,
// so grammar tests do not depend on any real consumer.
type resolverFake struct {
	universe Set
	members  map[string]Set
}

func (r *resolverFake) Resolve(name string) (Set, error) {
	if set, ok := r.members[name]; ok {
		return set, nil
	}
	return nil, &UnknownNameError{Name: name}
}

func (r *resolverFake) All() (Set, error) {
	return r.universe, nil
}
