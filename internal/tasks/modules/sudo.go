package modules

import (
	"fmt"
	"strconv"

	"github.com/smahm006/gear/internal/yamlx"
)

// sudoState distinguishes inheritance, explicit disablement and a username.
type sudoState int

const (
	sudoOmitted sudoState = iota
	sudoDisabled
	sudoUser
)

// SudoSetting selects the escalation user. Its zero value inherits the enclosing
// setting.
type SudoSetting struct {
	state sudoState
	user  string
}

// InvalidSudoValueError reports an invalid escalation setting.
type InvalidSudoValueError struct {
	Value string
}

func (e *InvalidSudoValueError) Error() string {
	return fmt.Sprintf("sudo must be a username or false, got %q", e.Value)
}

// UnmarshalYAML accepts a username string or boolean false and rejects
// everything else, including true and YAML 1.1 bool aliases such as "yes"
// that strconv.ParseBool does not resolve to a plain false.
func (s *SudoSetting) UnmarshalYAML(value *yamlx.Node) error {
	if value.Kind != yamlx.ScalarNode {
		return &InvalidSudoValueError{Value: value.Value}
	}
	switch value.Tag {
	case "!!bool":
		enabled, err := strconv.ParseBool(value.Value)
		if err != nil || enabled {
			return &InvalidSudoValueError{Value: value.Value}
		}
		s.state = sudoDisabled
	case "!!str":
		if value.Value == "" {
			return &InvalidSudoValueError{}
		}
		s.state = sudoUser
		s.user = value.Value
	default:
		return &InvalidSudoValueError{Value: value.Value}
	}
	return nil
}

// Resolved returns the username and whether the setting was explicit. An explicit
// empty result disables escalation.
func (s *SudoSetting) Resolved() (user string, set bool) {
	switch s.state {
	case sudoDisabled:
		return "", true
	case sudoUser:
		return s.user, true
	default:
		return "", false
	}
}

// SudoUser builds the SudoSetting a bare username decodes to - a test or
// caller convenience so production code never constructs the struct
// fields directly.
func SudoUser(user string) SudoSetting {
	return SudoSetting{state: sudoUser, user: user}
}

// SudoDisabled builds the SudoSetting with.sudo: false decodes to.
func SudoDisabled() SudoSetting {
	return SudoSetting{state: sudoDisabled}
}
