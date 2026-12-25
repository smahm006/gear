package expression

func newResolverFake() *resolverFake {
	return &resolverFake{
		universe: NewSet("a", "b", "c", "d"),
		members: map[string]Set{
			"a":     NewSet("a"),
			"b":     NewSet("b"),
			"c":     NewSet("c"),
			"d":     NewSet("d"),
			"ab":    NewSet("a", "b"),
			"empty": NewSet(),
		},
	}
}
