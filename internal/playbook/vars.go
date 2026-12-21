// Each --extra-vars argument supplies one string value. Splitting at the
// first equals sign preserves any others in the value. Later assignments
// to the same key win.

package playbook

import (
	"fmt"
	"strings"
)

// ExtraVarsError wraps a malformed --extra-vars entry.
type ExtraVarsError struct {
	Entry string
}

func (e *ExtraVarsError) Error() string {
	return fmt.Sprintf("invalid --extra-vars %q: want key=value", e.Entry)
}

// parseExtraVars turns --extra-vars' repeated "key=value" entries into a
// map. It is gear's strongest variable tier.
func parseExtraVars(entries []string) (map[string]interface{}, error) {
	if len(entries) == 0 {
		return nil, nil
	}
	vars := make(map[string]interface{}, len(entries))
	for _, entry := range entries {
		key, value, found := strings.Cut(entry, "=")
		if !found || key == "" {
			return nil, &ExtraVarsError{Entry: entry}
		}
		vars[key] = value
	}
	return vars, nil
}
