# Functions

Gear uses Go template syntax with a fixed set of functions. Call them as
`name arg arg`, group with parentheses, or pipe: in `a | name b`, `a` becomes
the **last** argument. Other Go functions, such as `printf`, are not available.

## Where expressions appear

| Kind | Used in | Written |
| --- | --- | --- |
| Condition | `with.condition`, `report`, `!assert` checks | Without braces |
| Typed value | `!set` `vars` | One action in braces |
| Text | Other [templated parameters](../guide/template#where-templates-work) | Braces within text |

## Conditions

A condition is a single expression with a boolean result. These are refused
when the playbook loads: braces, `if`, `range`, `with`, `define`, assignment,
more than one action and unknown functions.

A missing variable, a wrong argument type or a non-boolean result fails the
host when the task runs.

## Typed values

A `!set` value that is one action and nothing else keeps the type of its
result. Any surrounding text makes it a string. Variable assignment is refused.

## Text templates

Text parameters also allow `if`, `range` and `with`. In text, `and` and `or`
follow Go's truthiness and accept any type. In conditions and typed values they
require booleans.

## Types

"Number" means an integer or a finite decimal. Integers are 64-bit, and
overflow is an error. A wrong type or number of arguments is an error.

## Comparison and logic

| Signature | Returns | Example |
| --- | --- | --- |
| `eq a b...` | Boolean: `a` equals any later value | `eq .env "dev" "test"` |
| `ne a b` | Boolean | `ne .count 0` |
| `lt a b` | Boolean | `lt .count 5` |
| `le a b` | Boolean | `le .count 5` |
| `gt a b` | Boolean | `gt (int .port) 1024` |
| `ge a b` | Boolean | `ge .load 0.5` |
| `and bool...` | Boolean, stops at the first `false` | `and (defined "n") (gt .n 0)` |
| `or bool...` | Boolean, stops at the first `true` | `or .force .changed_config` |
| `not bool` | Boolean | `not .disabled` |
| `defined "path"` | Boolean: the dotted path exists, even if null | `defined "app.port"` |

`eq` and `ne` compare numbers with numbers, otherwise values of the same type.
Null equals only null. The ordering functions take two numbers or two strings.

## Conversion

| Signature | Accepts | Example and result |
| --- | --- | --- |
| `int v` | Number, truncated toward zero, or decimal integer string | `int "42"` gives `42` |
| `float v` | Number or numeric string | `float "1.5"` gives `1.5` |
| `bool v` | Boolean, or exactly `"true"` or `"false"` | `bool "true"` gives `true` |
| `string v` | String, boolean or number | `string 80` gives `"80"` |

`int` and `float` ignore surrounding white space in strings.

## Arithmetic

Two integers give an integer. A decimal argument makes the result a decimal.

| Signature | Returns | Example and result |
| --- | --- | --- |
| `add a b` | Sum | `add 2 3` gives `5` |
| `sub a b` | Difference | `sub 5 2` gives `3` |
| `mul a b` | Product | `mul 4 0.5` gives `2`, a decimal |
| `div a b` | Quotient, truncated for integers | `div 7 2` gives `3` |
| `mod a b` | Remainder, integers only | `mod 7 2` gives `1` |
| `min a b` | Smaller | `min 3 9` gives `3` |
| `max a b` | Larger | `max 3 9` gives `9` |
| `ceil v` | Integer rounded up | `ceil 1.2` gives `2` |
| `floor v` | Integer rounded down | `floor 1.8` gives `1` |
| `round v` | Nearest integer, halves away from zero | `round 2.5` gives `3` |

Division by zero is an error, and so is a result that is not finite.

## Text

| Signature | Returns | Example and result |
| --- | --- | --- |
| `lower s` | String | `lower "Web"` gives `"web"` |
| `upper s` | String | `upper "web"` gives `"WEB"` |
| `trim s` | Without surrounding white space | `trim " a "` gives `"a"` |
| `trim_start s` | Without leading white space | `trim_start " a "` gives `"a "` |
| `trim_end s` | Without trailing white space | `trim_end " a "` gives `" a"` |
| `replace s old new` | All occurrences replaced | `replace "a.b" "." "-"` gives `"a-b"` |
| `split s sep` | List of strings | `split "a,b" ","` gives `[a b]` |
| `join list sep` | String, from a list of strings | `join .names ","` |
| `starts_with s prefix` | Boolean | `starts_with .host "web"` |
| `ends_with s suffix` | Boolean | `ends_with .file ".yml"` |

## Collections

| Signature | Returns | Example |
| --- | --- | --- |
| `len v` | Integer length of a list, mapping or string. Strings count bytes | `len .disks` |
| `index v key...` | Element, following each key in turn | `index .limits "disks" 0` |
| `contains v x` | Boolean: substring, list element or mapping key | `contains .disks "sda"` |

List indexes start at 0 and mapping keys are strings. A missing key or index is
an error.
