// Package modules implements Gear's built-in modules - shell and the
// control modules - and defines their shared execution modifiers. The engine
// calls Query before choosing which action, if any, to run.
package modules

import (
	"fmt"
	"math"
	"time"

	"github.com/smahm006/gear/internal/yamlx"
)

// With carries a task's execution modifiers: the per-host condition
// that decides whether it runs at all, the user to sudo as, the items to
// fan out over, the tags that select it for --tags, the inventory host
// (literal or templated) this task's connection delegates to (D10), and
// the handler bookkeeping fields. subscribe/notify are validated in
// package tasks, where subscriber scope is known.
type With struct {
	Condition string `yaml:"condition"`
	// Sudo is with.sudo (D11): omitted inherits the next precedence tier,
	// false cancels inherited escalation and a username requests it.
	Sudo  SudoSetting `yaml:"sudo"`
	Items *ItemsSpec  `yaml:"items"`
	Tags  []string    `yaml:"tags"`
	// DelegateTo is delegate_to (D10): a literal or per-host templated
	// inventory host name this task's connection, including localhost
	// and local transport aliases, runs against instead of the task's
	// own host - no extra flag required for either case. A templated
	// value resolved from remote-derived data can therefore steer a
	// command onto the controller itself; callers choosing what feeds
	// this template carry that risk.
	DelegateTo string `yaml:"delegate_to"`
	Subscribe  string `yaml:"subscribe"`
	// Key is with.key (D15): the field or selector naming each loop
	// iteration's canonical result key. Resolution and validation belong
	// to package tasks, since a loop is a scheduling concept, not a
	// module concern.
	Key string `yaml:"key"`
}

// ErrorPolicy names and.errors (D13): what happens to a host once a
// failing attempt has exhausted its retries. The empty string is the
// unparsed zero value; Policy resolves it to the fail default.
type ErrorPolicy string

const (
	// ErrorsFail drops the failing host for the current play - the
	// default when and.errors is omitted.
	ErrorsFail ErrorPolicy = "fail"
	// ErrorsIgnore keeps the failure visible in save, events and summary
	// but continues execution on every host.
	ErrorsIgnore ErrorPolicy = "ignore"
	// ErrorsAbort cancels the playbook across every host and prevents
	// later plays from starting.
	ErrorsAbort ErrorPolicy = "abort"
)

// InvalidErrorsValueError reports and.errors set to something other than
// fail, ignore or abort (D13).
type InvalidErrorsValueError struct {
	Value string
}

func (e *InvalidErrorsValueError) Error() string {
	return fmt.Sprintf("and.errors must be one of fail, ignore, abort, got %q", e.Value)
}

// InvalidRetryValueError reports and.retry set to a negative count (D14) -
// a fractional value is already rejected by the strict YAML decode into
// this field's int type before validation ever runs.
type InvalidRetryValueError struct {
	Value int
}

func (e *InvalidRetryValueError) Error() string {
	return fmt.Sprintf("and.retry must not be negative, got %d", e.Value)
}

// InvalidDelayValueError reports and.delay set to a negative number of
// seconds, or to a value so large that converting it to a time.Duration
// would overflow (D14).
type InvalidDelayValueError struct {
	Value int
}

func (e *InvalidDelayValueError) Error() string {
	return fmt.Sprintf("and.delay must be between 0 and %d seconds, got %d", maxDelaySeconds, e.Value)
}

// DelayRequiresRetryError reports and.delay set without and.retry (D14) -
// a delay between attempts means nothing without more than one attempt.
type DelayRequiresRetryError struct{}

func (e *DelayRequiresRetryError) Error() string {
	return "and.delay requires and.retry"
}

// maxDelaySeconds is the largest and.delay that time.Duration(seconds) *
// time.Second can represent without overflowing int64.
const maxDelaySeconds = math.MaxInt64 / int64(time.Second)

// defaultDelay is and.delay's value when and.retry is set but and.delay is
// omitted (D14).
const defaultDelay = time.Second

// And carries a task's error-handling modifiers.
type And struct {
	retrySet bool
	delaySet bool
	Errors   ErrorPolicy `yaml:"errors"`
	Retry    int         `yaml:"retry"`
	Delay    int         `yaml:"delay"`
	Notify   string      `yaml:"notify"`
}

// UnmarshalYAML decodes And under strict known-field rules - ignore_errors,
// retired by D13, is no longer a field this struct declares, so a
// playbook still using it fails to load with an unknown-field error - and
// validates errors against its three accepted values, rejecting anything
// else at load time rather than at the first failing host.
func (a *And) UnmarshalYAML(value *yamlx.Node) error {
	type rawAnd And
	var decoded rawAnd
	if err := yamlx.Decode(value, &decoded); err != nil {
		return err
	}
	switch decoded.Errors {
	case "":
		if findMappingValue(value, "errors") != nil {
			return &InvalidErrorsValueError{}
		}
	case ErrorsFail, ErrorsIgnore, ErrorsAbort:
	default:
		return &InvalidErrorsValueError{Value: string(decoded.Errors)}
	}
	if decoded.Retry < 0 {
		return &InvalidRetryValueError{Value: decoded.Retry}
	}
	if decoded.Delay < 0 || int64(decoded.Delay) > maxDelaySeconds {
		return &InvalidDelayValueError{Value: decoded.Delay}
	}
	decoded.delaySet = findMappingValue(value, "delay") != nil
	decoded.retrySet = findMappingValue(value, "retry") != nil
	if decoded.delaySet && !decoded.retrySet {
		return &DelayRequiresRetryError{}
	}
	*a = And(decoded)
	return nil
}

// HasRetryOrDelay reports whether a declares and.retry or and.delay at
// all (D9) - a block rejects both at load time, since it never retries
// as a unit; its children may retry independently. Safe on a nil *And.
func (a *And) HasRetryOrDelay() bool {
	return a != nil && (a.retrySet || a.Retry != 0 || a.delaySet)
}

// Policy resolves a's effective error policy, defaulting an omitted
// and.errors to fail (D13). Safe on a nil *And.
func (a *And) Policy() ErrorPolicy {
	if a == nil || a.Errors == "" {
		return ErrorsFail
	}
	return a.Errors
}

// EffectiveDelay resolves a's wait between retry attempts: and.delay in
// seconds, or the one-second default (D14) when and.retry is set but
// and.delay is omitted. Safe on a nil *And.
func (a *And) EffectiveDelay() time.Duration {
	if a == nil {
		return 0
	}
	if a.Delay == 0 && !a.delaySet {
		if a.Retry > 0 {
			return defaultDelay
		}
		return 0
	}
	return time.Duration(a.Delay) * time.Second
}

// ItemsSpec is with.items (D15): an inline list, an inline direct
// dictionary, or the name - bare or dotted - of a variable resolving to
// one of those shapes at run time. Decoding only distinguishes the
// source's shape; resolving it against a host's variables, selecting
// keys and validating them belongs to package tasks, which owns loop
// scheduling, not any one module.
type ItemsSpec struct {
	Literal    []interface{}
	LiteralMap map[string]interface{}
	VarName    string
}

// UnmarshalYAML accepts the three source shapes D15 allows: items: foo (a
// variable name, bare or dotted), items: [a, b] (an inline list, possibly
// empty) and items: {a: 1, b: 2} (an inline direct dictionary, possibly
// empty). Anything else - a number, a boolean, an explicit null - is never
// a valid items source.
func (i *ItemsSpec) UnmarshalYAML(value *yamlx.Node) error {
	switch value.Kind {
	case yamlx.ScalarNode:
		if value.Tag != "!!str" {
			return &InvalidItemsSourceError{}
		}
		i.VarName = value.Value
		return nil
	case yamlx.MappingNode:
		i.LiteralMap = map[string]interface{}{}
		return yamlx.Decode(value, &i.LiteralMap)
	case yamlx.SequenceNode:
		i.Literal = []interface{}{}
		return yamlx.Decode(value, &i.Literal)
	default:
		return &InvalidItemsSourceError{}
	}
}

// findMappingValue looks up a key in a YAML mapping's alternating key and value nodes.
func findMappingValue(mapping *yamlx.Node, key string) *yamlx.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}
