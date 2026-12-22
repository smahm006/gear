// Inventory validation checks the shape of YAML entries as they are read.
// Transport validation waits until inheritance has resolved gear_connection
// for each host.

package inventory

import (
	"errors"
	"fmt"
	"maps"
	"slices"
)

type ValidationError struct {
	Path string
	Err  error
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("validating %q:\n%v", e.Path, e.Err)
}

func (e *ValidationError) Unwrap() error { return e.Err }

func validateInventoryData(path string, i *Inventory) error {
	switch {
	case len(i.Groups) == 0:
		return &ValidationError{Path: path, Err: errors.New("no groups found")}
	case len(i.Hosts) == 0:
		return &ValidationError{Path: path, Err: errors.New("no hosts found")}
	}
	return nil
}

// validateTransport rejects a gear_connection value other than "ssh" or
// "local", caught here rather than left to surface as a confusing dial
// failure once the playbook is already running.
func validateTransport(path string, i *Inventory) error {
	for _, name := range slices.Sorted(maps.Keys(i.Hosts)) {
		host := i.Hosts[name]
		value, ok := host.Variables["gear_connection"]
		if !ok {
			continue
		}
		s, ok := value.(string)
		if !ok || (s != "ssh" && s != "local") {
			return &ValidationError{
				Path: path,
				Err:  fmt.Errorf("host %q: gear_connection must be \"ssh\" or \"local\", got %v", name, value),
			}
		}
	}
	return nil
}

// validateGearSudo rejects a gear_sudo value other than a username string
// or boolean false (D11) - true has no user to escalate to, and anything
// else is simply not a sudo setting - caught here rather than left to
// surface as a confusing type assertion failure once sudo resolution runs.
func validateGearSudo(path string, i *Inventory) error {
	for _, name := range slices.Sorted(maps.Keys(i.Hosts)) {
		host := i.Hosts[name]
		value, ok := host.Variables["gear_sudo"]
		if !ok {
			continue
		}
		switch v := value.(type) {
		case string:
		case bool:
			if v {
				return &ValidationError{
					Path: path,
					Err:  fmt.Errorf("host %q: gear_sudo must be a username or false, got true", name),
				}
			}
		default:
			return &ValidationError{
				Path: path,
				Err:  fmt.Errorf("host %q: gear_sudo must be a username or false, got %v", name, value),
			}
		}
	}
	return nil
}

func mapping(path, key string, value any) (map[string]any, error) {
	m, ok := value.(map[string]any)
	if !ok {
		return nil, &ValidationError{Path: path, Err: fmt.Errorf("invalid yaml format for key %q", key)}
	}
	return m, nil
}
