// The inventory host supplies connection settings shared across plays.
// Runtime assignments belong to the run.

package inventory

import "fmt"

// Host holds inventory data shared across plays.
type Host struct {
	Name           string
	variableLayers []map[string]any
	Variables      map[string]interface{}
	Environment    map[string]string
}

func NewHost(name string) *Host {
	return &Host{
		Name:        name,
		Variables:   make(map[string]interface{}),
		Environment: make(map[string]string),
	}
}

// IsLocal honors gear_connection when set. Otherwise only localhost uses local
// execution.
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
