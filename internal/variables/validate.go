package variables

import "strings"

// IsReserved reports whether a name is managed by Gear during execution.
func IsReserved(name string) bool {
	return name == "item" || strings.HasPrefix(name, "gear_")
}
