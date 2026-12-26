// Inventory validation checks the shape of YAML entries as they are read.
// Transport validation waits until inheritance has resolved gear_connection
// for each host.
//
// Gear learns which passwords to mask from the loaded inventory. An error
// raised during loading is therefore printed unmasked, so these errors name
// the host and setting but leave out the rejected value.
//
// They leave out unknown keys too. YAML reads {gear_ssh_password:hunter2},
// with no space after the colon, as a single key containing the password.

package inventory

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"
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
				Err:  fmt.Errorf("host %q: gear_connection must be \"ssh\" or \"local\"", name),
			}
		}
	}
	return nil
}

// validateGearSudo accepts usernames and explicit false.
func validateGearSudo(path string, i *Inventory) error {
	for _, name := range slices.Sorted(maps.Keys(i.Hosts)) {
		host := i.Hosts[name]
		value, ok := host.Variables["gear_sudo"]
		if !ok {
			continue
		}
		if user, ok := value.(string); ok && user != "" {
			continue
		}
		if value != false {
			return &ValidationError{Path: path, Err: fmt.Errorf("host %q: gear_sudo must be a username or false", name)}
		}
	}
	return nil
}

// validateSSHTimeout accepts whole seconds that fit in a time.Duration.
func validateSSHTimeout(path string, i *Inventory) error {
	for _, name := range slices.Sorted(maps.Keys(i.Hosts)) {
		value, ok := i.Hosts[name].Variables["gear_ssh_timeout"]
		if !ok {
			continue
		}
		seconds, ok := value.(int)
		if !ok || seconds <= 0 || int64(seconds) > int64(math.MaxInt64/time.Second) {
			return &ValidationError{Path: path, Err: fmt.Errorf("host %q: gear_ssh_timeout must be a positive integer number of seconds", name)}
		}
	}
	return nil
}

// validateSSHPassword accepts only strings. Masking skips numbers and booleans,
// so a password of another type would appear in output.
func validateSSHPassword(path string, i *Inventory) error {
	for _, name := range slices.Sorted(maps.Keys(i.Hosts)) {
		value, ok := i.Hosts[name].Variables["gear_ssh_password"]
		if !ok {
			continue
		}
		if _, ok := value.(string); !ok {
			return &ValidationError{Path: path, Err: fmt.Errorf("host %q: gear_ssh_password must be a quoted string", name)}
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
