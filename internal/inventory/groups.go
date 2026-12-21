// Groups form the inheritance tree for inventory variables and environment
// settings. Parent and subgroup links let the loader follow the hierarchy
// in either direction.

package inventory

type Group struct {
	Name         string
	ParentGroups map[string]*Group
	SubGroups    map[string]*Group
	Hosts        map[string]*Host
	Variables    map[string]interface{}
	Environment  map[string]string
}

func NewGroup(name string) *Group {
	return &Group{
		Name:         name,
		ParentGroups: make(map[string]*Group),
		SubGroups:    make(map[string]*Group),
		Hosts:        make(map[string]*Host),
		Variables:    make(map[string]interface{}),
		Environment:  make(map[string]string),
	}
}
