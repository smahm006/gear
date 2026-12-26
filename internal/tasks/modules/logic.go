// Package modules implements Gear's built-in modules - shell and the
// control modules - and defines their shared execution modifiers. The engine
// evaluates a module into an Action whose query decides what, if anything, runs.
package modules

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/smahm006/gear/internal/connection"
	"github.com/smahm006/gear/internal/yamlx"
)

// With holds a task's execution modifiers.
type With struct {
	Condition string `yaml:"condition"`
	// Sudo inherits when omitted. Explicit false disables escalation.
	Sudo  SudoSetting `yaml:"sudo"`
	Items *ItemsSpec  `yaml:"items"`
	Tags  []string    `yaml:"tags"`
	// DelegateTo names the execution target and may be templated per host.
	DelegateTo string `yaml:"delegate_to"`
	Subscribe  string `yaml:"subscribe"`
	// Key selects the result key for a list iteration.
	Key string `yaml:"key"`
}

// ErrorPolicy determines how to handle a failure after retries.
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

// InvalidErrorsValueError reports an unknown error policy.
type InvalidErrorsValueError struct {
	Value string
}

func (e *InvalidErrorsValueError) Error() string {
	return fmt.Sprintf("and.errors must be one of fail, ignore, abort, got %q", e.Value)
}

// InvalidRetryValueError reports a negative retry count.
type InvalidRetryValueError struct {
	Value int
}

func (e *InvalidRetryValueError) Error() string {
	return fmt.Sprintf("and.retry must not be negative, got %d", e.Value)
}

// InvalidDelayValueError reports a delay outside the supported duration range.
type InvalidDelayValueError struct {
	Value int
}

func (e *InvalidDelayValueError) Error() string {
	return fmt.Sprintf("and.delay must be between 0 and %d seconds, got %d", maxDelaySeconds, e.Value)
}

// DelayRequiresRetryError reports a delay without a retry count.
type DelayRequiresRetryError struct{}

func (e *DelayRequiresRetryError) Error() string {
	return "and.delay requires and.retry"
}

// maxDelaySeconds is the largest and.delay that time.Duration(seconds) *
// time.Second can represent without overflowing int64.
const maxDelaySeconds = math.MaxInt64 / int64(time.Second)

// defaultDelay applies when a retry count is given without a delay.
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

// UnmarshalYAML rejects unknown modifiers and preserves explicit zero values.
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

// HasRetryOrDelay detects explicit retry settings, including zero, for block
// validation.
func (a *And) HasRetryOrDelay() bool {
	return a != nil && (a.retrySet || a.Retry != 0 || a.delaySet)
}

// Policy defaults to dropping the failing host.
func (a *And) Policy() ErrorPolicy {
	if a == nil || a.Errors == "" {
		return ErrorsFail
	}
	return a.Errors
}

// EffectiveDelay returns the interval between attempts.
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

// Output holds a task's output modifiers.
type Output struct {
	Capture CaptureSetting `yaml:"capture"`
	// Sensitive withholds the task's payloads from output. A block applies it
	// to every task inside, and no child can turn it off.
	Sensitive bool `yaml:"sensitive"`
}

// InvalidSensitiveError reports a sensitivity setting that is not a boolean.
type InvalidSensitiveError struct{}

func (e *InvalidSensitiveError) Error() string {
	return "output.sensitive must be true or false"
}

// InvalidOutputError reports output given as something other than a mapping.
type InvalidOutputError struct{}

func (e *InvalidOutputError) Error() string {
	return "output must be a mapping"
}

// UnmarshalYAML rejects unknown modifiers and an empty capture.
func (o *Output) UnmarshalYAML(value *yamlx.Node) error {
	if value.Kind != yamlx.MappingNode {
		return &InvalidOutputError{}
	}
	// Decoding alone would accept null and leave the task unprotected.
	if node := findMappingValue(value, "sensitive"); node != nil && node.Tag != "!!bool" {
		return &InvalidSensitiveError{}
	}
	type rawOutput Output
	var decoded rawOutput
	if err := yamlx.Decode(value, &decoded); err != nil {
		return err
	}
	// A null value never reaches CaptureSetting's own decoding.
	if _, set := decoded.Capture.Resolved(); !set && findMappingValue(value, "capture") != nil {
		return &InvalidCaptureError{}
	}
	*o = Output(decoded)
	return nil
}

// CaptureSetting is how much of a command's stdout a task keeps. Its zero value
// inherits the enclosing setting.
type CaptureSetting struct {
	set     bool
	capture connection.Capture
}

// InvalidCaptureError reports a capture setting outside the accepted grammar. It
// omits the value, which may be a template naming private data.
type InvalidCaptureError struct{}

func (e *InvalidCaptureError) Error() string {
	return "output.capture must be full, none or a positive byte count with an optional K, KiB, M, MiB, G or GiB suffix"
}

// UnmarshalYAML accepts a scalar in the capture grammar.
func (s *CaptureSetting) UnmarshalYAML(value *yamlx.Node) error {
	if value.Kind != yamlx.ScalarNode {
		return &InvalidCaptureError{}
	}
	capture, err := parseCapture(value.Value)
	if err != nil {
		return err
	}
	*s = CaptureSetting{set: true, capture: capture}
	return nil
}

// Resolved returns the capture policy and whether the setting was explicit.
func (s CaptureSetting) Resolved() (capture connection.Capture, set bool) {
	return s.capture, s.set
}

var captureSize = regexp.MustCompile(`^([1-9][0-9]*)([A-Za-z]*)$`)

// captureUnits maps a lowercase suffix to its binary multiplier.
var captureUnits = map[string]int{
	"":  1,
	"k": 1 << 10, "kib": 1 << 10,
	"m": 1 << 20, "mib": 1 << 20,
	"g": 1 << 30, "gib": 1 << 30,
}

// parseCapture reads full, none or a byte limit.
func parseCapture(text string) (connection.Capture, error) {
	switch text {
	case "full":
		return connection.Capture{Mode: connection.CaptureComplete}, nil
	case "none":
		return connection.Capture{Mode: connection.CaptureDiscard}, nil
	}
	parts := captureSize.FindStringSubmatch(text)
	if parts == nil {
		return connection.Capture{}, &InvalidCaptureError{}
	}
	count, err := strconv.Atoi(parts[1])
	unit, known := captureUnits[strings.ToLower(parts[2])]
	if err != nil || !known || count > math.MaxInt/unit {
		return connection.Capture{}, &InvalidCaptureError{}
	}
	return connection.Capture{Mode: connection.CaptureBounded, Limit: count * unit}, nil
}

// ItemsSpec holds a literal list, dictionary or variable path.
type ItemsSpec struct {
	Literal    []interface{}
	LiteralMap map[string]interface{}
	VarName    string
}

// UnmarshalYAML distinguishes literal collections from variable references.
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
