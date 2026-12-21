// The inventory host supplies connection settings shared across plays.
// Each play keeps its own working copy of the host's variables so saved
// task results stay local to that play.

package inventory

import "fmt"

// Host holds inventory data shared across plays.
type Host struct {
	Name        string
	Variables   map[string]interface{}
	Environment map[string]string
}

func NewHost(name string) *Host {
	return &Host{
		Name:        name,
		Variables:   make(map[string]interface{}),
		Environment: make(map[string]string),
	}
}

// IsLocal reports whether h should be driven through the local connection
// rather than ssh (D9). gear_connection, if set, decides it outright;
// otherwise a host named "localhost" is local and everything else is ssh.
func (h *Host) IsLocal() bool {
	if connection, ok := h.Var("gear_connection"); ok {
		return fmt.Sprint(connection) == "local"
	}
	return h.Name == "localhost"
}

// Var returns h's resolved value for name and whether it was set at all -
// an unset variable is not the same as one set to nil.
func (h *Host) Var(name string) (interface{}, bool) {
	value, ok := h.Variables[name]
	return value, ok
}
