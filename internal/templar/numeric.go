package templar

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ConversionError reports an explicit int/float/bool/string conversion that
// cannot accept its argument - wrong source type, malformed text, a value
// that does not fit the destination, or a non-finite float (D26).
type ConversionError struct {
	To     string
	Value  any
	Reason string
}

func (e *ConversionError) Error() string {
	return fmt.Sprintf("cannot convert %#v to %s: %s", e.Value, e.To, e.Reason)
}

// ArithmeticError reports an add/sub/mul/div/mod/min/max/ceil/floor/round
// call whose operands are the wrong kind, whose result overflows int64, or
// whose divisor is zero (D26).
type ArithmeticError struct {
	Op     string
	Reason string
}

func (e *ArithmeticError) Error() string {
	return fmt.Sprintf("%s: %s", e.Op, e.Reason)
}

func numericFuncs() map[string]any {
	return map[string]any{
		"int":    Func(intFunc),
		"float":  Func(floatFunc),
		"bool":   Func(boolFunc),
		"string": Func(stringFunc),
		"add":    Func(arithFunc("add", checkedAddInt, func(a, b float64) float64 { return a + b })),
		"sub":    Func(arithFunc("sub", checkedSubInt, func(a, b float64) float64 { return a - b })),
		"mul":    Func(arithFunc("mul", checkedMulInt, func(a, b float64) float64 { return a * b })),
		"div":    Func(divFunc),
		"mod":    Func(modFunc),
		"min":    Func(arithFunc("min", minInt, math.Min)),
		"max":    Func(arithFunc("max", maxInt, math.Max)),
		"ceil":   Func(roundingFunc("ceil", math.Ceil)),
		"floor":  Func(roundingFunc("floor", math.Floor)),
		"round":  Func(roundingFunc("round", math.Round)),
	}
}

// intFunc converts v to int64 (D26): an integer passes through unchanged
// (after an overflow check for a value outside int64's range); a float
// truncates toward zero; a decimal string parses strictly. Anything else,
// including bool, is rejected rather than implicitly coerced.
func intFunc(args ...any) (any, error) {
	v, err := oneArg("int", args)
	if err != nil {
		return nil, err
	}
	switch n := v.(type) {
	case string:
		i, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64)
		if err != nil {
			return nil, &ConversionError{To: "int", Value: v, Reason: "not a decimal integer"}
		}
		return i, nil
	}
	if op, ok := toOperand(v); ok {
		if op.isInt {
			return op.i, nil
		}
		return truncateToInt64("int", op.f)
	}
	return nil, &ConversionError{To: "int", Value: v, Reason: fmt.Sprintf("unsupported or out-of-range value of type %T", v)}
}

// floatFunc converts v to float64 (D26): a float or integer converts
// directly; a string parses strictly and must be finite - "NaN" and "Inf"
// are valid strconv.ParseFloat input but are rejected here along with
// overflowing literals, since gear never carries a non-finite value.
func floatFunc(args ...any) (any, error) {
	v, err := oneArg("float", args)
	if err != nil {
		return nil, err
	}
	switch n := v.(type) {
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)
		if err != nil {
			return nil, &ConversionError{To: "float", Value: v, Reason: "not a number"}
		}
		if !finite(f) {
			return nil, &ConversionError{To: "float", Value: v, Reason: "not finite"}
		}
		return f, nil
	}
	if op, ok := toOperand(v); ok {
		return op.asFloat(), nil
	}
	return nil, &ConversionError{To: "float", Value: v, Reason: fmt.Sprintf("unsupported or out-of-range value of type %T", v)}
}

// boolFunc converts v to bool (D26): a bool passes through; a string must
// be exactly "true" or "false". No numeric or other textual form (0, 1,
// yes, True) is accepted, so a malformed boolean fails loudly.
func boolFunc(args ...any) (any, error) {
	v, err := oneArg("bool", args)
	if err != nil {
		return nil, err
	}
	switch n := v.(type) {
	case bool:
		return n, nil
	case string:
		switch n {
		case "true":
			return true, nil
		case "false":
			return false, nil
		default:
			return nil, &ConversionError{To: "bool", Value: v, Reason: `must be exactly "true" or "false"`}
		}
	}
	return nil, &ConversionError{To: "bool", Value: v, Reason: fmt.Sprintf("unsupported or out-of-range value of type %T", v)}
}

// stringFunc converts v to its text form (D26): an integer, float or bool
// renders through Go's own formatting; a string passes through unchanged.
func stringFunc(args ...any) (any, error) {
	v, err := oneArg("string", args)
	if err != nil {
		return nil, err
	}
	switch n := v.(type) {
	case string:
		return n, nil
	case bool:
		return strconv.FormatBool(n), nil
	}
	if op, ok := toOperand(v); ok {
		if op.isInt {
			return strconv.FormatInt(op.i, 10), nil
		}
		return strconv.FormatFloat(op.f, 'f', -1, 64), nil
	}
	return nil, &ConversionError{To: "string", Value: v, Reason: fmt.Sprintf("unsupported or out-of-range value of type %T", v)}
}

func oneArg(name string, args []any) (any, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s requires one argument, got %d", name, len(args))
	}
	return args[0], nil
}

// operand is a numeric argument classified by its Go type, not its value:
// an int-kind value stays int even when equal to a whole float (D26's
// "mixed numeric arithmetic promotes to float" is about types in play, not
// magnitudes).
type operand struct {
	i     int64
	f     float64
	isInt bool
}

func (o operand) asFloat() float64 {
	if o.isInt {
		return float64(o.i)
	}
	return o.f
}

// toOperand classifies v as an integer or float operand. uint64 values
// outside int64's range are rejected rather than silently wrapped.
func toOperand(v any) (operand, bool) {
	switch n := v.(type) {
	case int:
		return operand{i: int64(n), isInt: true}, true
	case int8:
		return operand{i: int64(n), isInt: true}, true
	case int16:
		return operand{i: int64(n), isInt: true}, true
	case int32:
		return operand{i: int64(n), isInt: true}, true
	case int64:
		return operand{i: n, isInt: true}, true
	case uint:
		return uintOperand(uint64(n))
	case uint8:
		return operand{i: int64(n), isInt: true}, true
	case uint16:
		return operand{i: int64(n), isInt: true}, true
	case uint32:
		return operand{i: int64(n), isInt: true}, true
	case uint64:
		return uintOperand(n)
	case float32:
		return toOperand(float64(n))
	case float64:
		return operand{f: n}, finite(n)
	}
	return operand{}, false
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }

func uintOperand(n uint64) (operand, bool) {
	if n > math.MaxInt64 {
		return operand{}, false
	}
	return operand{i: int64(n), isInt: true}, true
}

// numArg classifies args[i] for op, reporting a contextual error for a
// non-numeric operand such as a string - the "implicit string arithmetic"
// case D26 requires rejected.
func numArg(op string, args []any, i int) (operand, error) {
	v := args[i]
	n, ok := toOperand(v)
	if !ok {
		return operand{}, &ArithmeticError{Op: op, Reason: fmt.Sprintf("argument %d must be a finite number in range, got %T", i+1, v)}
	}
	return n, nil
}

// arithFunc keeps integer arithmetic exact and checks float results after promotion.
func arithFunc(op string, int_op func(a, b int64) (int64, error), float_op func(a, b float64) float64) Func {
	return func(args ...any) (any, error) {
		if len(args) != 2 {
			return nil, &ArithmeticError{Op: op, Reason: fmt.Sprintf("requires two arguments, got %d", len(args))}
		}
		a, err := numArg(op, args, 0)
		if err != nil {
			return nil, err
		}
		b, err := numArg(op, args, 1)
		if err != nil {
			return nil, err
		}
		if a.isInt && b.isInt {
			return int_op(a.i, b.i)
		}
		result := float_op(a.asFloat(), b.asFloat())
		if !finite(result) {
			return nil, &ArithmeticError{Op: op, Reason: "result is not finite"}
		}
		return result, nil
	}
}

func divFunc(args ...any) (any, error) {
	const op = "div"
	if len(args) != 2 {
		return nil, &ArithmeticError{Op: op, Reason: fmt.Sprintf("requires two arguments, got %d", len(args))}
	}
	a, err := numArg(op, args, 0)
	if err != nil {
		return nil, err
	}
	b, err := numArg(op, args, 1)
	if err != nil {
		return nil, err
	}
	if a.isInt && b.isInt {
		if b.i == 0 {
			return nil, &ArithmeticError{Op: op, Reason: "division by zero"}
		}
		if a.i == math.MinInt64 && b.i == -1 {
			return nil, &ArithmeticError{Op: op, Reason: "result overflows int64"}
		}
		return a.i / b.i, nil
	}
	af, bf := a.asFloat(), b.asFloat()
	if bf == 0 {
		return nil, &ArithmeticError{Op: op, Reason: "division by zero"}
	}
	r := af / bf
	if !finite(r) {
		return nil, &ArithmeticError{Op: op, Reason: "result is not finite"}
	}
	return r, nil
}

// modFunc is the integer-only remainder (D26): a float operand on either
// side is rejected rather than truncated, since mod's contract is integers.
func modFunc(args ...any) (any, error) {
	const op = "mod"
	if len(args) != 2 {
		return nil, &ArithmeticError{Op: op, Reason: fmt.Sprintf("requires two arguments, got %d", len(args))}
	}
	a, err := numArg(op, args, 0)
	if err != nil {
		return nil, err
	}
	b, err := numArg(op, args, 1)
	if err != nil {
		return nil, err
	}
	if !a.isInt || !b.isInt {
		return nil, &ArithmeticError{Op: op, Reason: "requires integer operands"}
	}
	if b.i == 0 {
		return nil, &ArithmeticError{Op: op, Reason: "division by zero"}
	}
	return a.i % b.i, nil
}

func checkedAddInt(a, b int64) (int64, error) {
	sum := a + b
	if (b > 0 && sum < a) || (b < 0 && sum > a) {
		return 0, &ArithmeticError{Op: "add", Reason: "result overflows int64"}
	}
	return sum, nil
}

func checkedSubInt(a, b int64) (int64, error) {
	diff := a - b
	if (b < 0 && diff < a) || (b > 0 && diff > a) {
		return 0, &ArithmeticError{Op: "sub", Reason: "result overflows int64"}
	}
	return diff, nil
}

func checkedMulInt(a, b int64) (int64, error) {
	if a == 0 || b == 0 {
		return 0, nil
	}
	product := a * b
	if a == math.MinInt64 && b == -1 || b == math.MinInt64 && a == -1 {
		return 0, &ArithmeticError{Op: "mul", Reason: "result overflows int64"}
	}
	if product/b != a {
		return 0, &ArithmeticError{Op: "mul", Reason: "result overflows int64"}
	}
	return product, nil
}

func minInt(a, b int64) (int64, error) { return min(a, b), nil }

func maxInt(a, b int64) (int64, error) { return max(a, b), nil }

// roundingFunc builds ceil, floor and round: an integer argument passes
// through already whole; a float argument applies fn (math.Round ties away
// from zero, matching D26) and the result must still fit int64.
func roundingFunc(name string, fn func(float64) float64) Func {
	return func(args ...any) (any, error) {
		v, err := oneArg(name, args)
		if err != nil {
			return nil, err
		}
		op, ok := toOperand(v)
		if !ok {
			return nil, &ArithmeticError{Op: name, Reason: fmt.Sprintf("argument must be a finite number in range, got %T", v)}
		}
		if op.isInt {
			return op.i, nil
		}
		return truncateToInt64(name, fn(op.f))
	}
}

// truncateToInt64 converts a float already decided by the caller (int()'s
// toward-zero truncation, or ceil/floor/round's own rounding) into int64,
// rejecting non-finite input and magnitudes outside int64's range.
func truncateToInt64(op string, f float64) (int64, error) {
	if !finite(f) {
		return 0, &ArithmeticError{Op: op, Reason: "result is not finite"}
	}
	// MaxInt64 rounds up to 2^63 as a float64. Use an exclusive upper bound.
	truncated := math.Trunc(f)
	if truncated < math.MinInt64 || truncated >= 1<<63 {
		return 0, &ArithmeticError{Op: op, Reason: "result overflows int64"}
	}
	return int64(truncated), nil
}
