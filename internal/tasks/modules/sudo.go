package modules

import (
	"fmt"
	"strconv"

	"github.com/smahm006/gear/internal/yamlx"
)

// sudoState distinguishes with.sudo / play sudo's three shapes (D11): an
// omitted key inherits from the next tier down, an explicit false cancels
// whatever that tier would otherwise inherit, and a username requests
// escalation as that user.
type sudoState int

const (
	sudoOmitted sudoState = iota
	sudoDisabled
	sudoUser
)

// SudoSetting is with.sudo or a play's sudo field (D11). The zero value is
// sudoOmitted, so a struct field of this type needs no pointer to tell
// "the key was absent" from "the key was given a value".
type SudoSetting struct {
	state sudoState
	user  string
}

// InvalidSudoValueError reports with.sudo or a play's sudo set to boolean
// true - there is no user to escalate to - or to anything but a username
// string or boolean false (D11).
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

// Resolved reports s's effective username and whether s was explicit at
// all. An omitted setting reports set=false so the caller falls through to
// the next precedence tier (D11); a disabled setting reports set=true with
// an empty user, distinct from an unset tier falling through.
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
