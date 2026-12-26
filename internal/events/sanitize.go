// Events are copied and masked before they are queued, so no subscriber sees a
// registered value and no publisher's data changes. Child stderr is the one
// field left as the process wrote it.

package events

import (
	"cmp"
	"errors"
	"fmt"
	"reflect"
	"slices"
)

func (b *Bus) sanitize(e Event) Event {
	mask := b.secrets.Mask
	switch v := e.(type) {
	case PlaybookStart:
		v.Playbook = mask(v.Playbook)
		return v
	case PlayStart:
		v.Play = mask(v.Play)
		return v
	case RoleStart:
		v.Role = mask(v.Role)
		return v
	case TaskBanner:
		v.Role, v.Task = mask(v.Role), mask(v.Task)
		return v
	case Summary:
		v.Counts = maskKeys(v.Counts, mask, func(c HostCounts) HostCounts { return c })
		return v
	case TaskCheckStatus:
		v.Role, v.Host, v.Task = mask(v.Role), mask(v.Host), mask(v.Task)
		v.Message = mask(v.Message)
		v.Changes = b.maskStrings(v.Changes)
		if v.PredictedChange != nil {
			predicted := *v.PredictedChange
			v.PredictedChange = &predicted
		}
		return v
	case TaskStatus:
		v.Role, v.Host, v.Task = mask(v.Role), mask(v.Host), mask(v.Task)
		v.Command, v.Stdout = mask(v.Command), mask(v.Stdout)
		v.Changes = b.maskStrings(v.Changes)
		return v
	case TaskFailed:
		v.Role, v.Host, v.Task = mask(v.Role), mask(v.Host), mask(v.Task)
		v.Message, v.Command, v.Stdout = mask(v.Message), mask(v.Command), mask(v.Stdout)
		return v
	case TaskEcho:
		v.Role, v.Host, v.Task = mask(v.Role), mask(v.Host), mask(v.Task)
		v.Message = mask(v.Message)
		return v
	case TaskDebug:
		v.Role, v.Host, v.Task = mask(v.Role), mask(v.Host), mask(v.Task)
		v.Message = mask(v.Message)
		if v.Vars != nil {
			v.Vars = maskKeys(v.Vars, mask, b.maskValue)
		}
		return v
	case HostConnectFailed:
		v.Role, v.Task, v.Host = mask(v.Role), mask(v.Task), mask(v.Host)
		// The chain survives only if its text is safe to show.
		if v.Err != nil && mask(v.Err.Error()) != v.Err.Error() {
			v.Err = errors.New(mask(v.Err.Error()))
		}
		return v
	case Warning:
		v.Message = mask(v.Message)
		return v
	case NotificationPreview:
		v.Host, v.Role, v.Task, v.Name = mask(v.Host), mask(v.Role), mask(v.Task), mask(v.Name)
		return v
	default:
		panic(fmt.Sprintf("events: cannot sanitize %T", e))
	}
}

func (b *Bus) maskStrings(values []string) []string {
	out := slices.Clone(values)
	for i := range out {
		out[i] = b.secrets.Mask(out[i])
	}
	return out
}

// maskValue copies a variable of any depth. Expression helpers can produce
// typed lists and maps as well as the YAML shapes.
func (b *Bus) maskValue(value any) any {
	switch v := reflect.ValueOf(value); v.Kind() {
	case reflect.String:
		return b.secrets.Mask(v.String())
	case reflect.Slice, reflect.Array:
		out := make([]any, v.Len())
		for i := range out {
			out[i] = b.maskValue(v.Index(i).Interface())
		}
		return out
	case reflect.Map:
		entries := make(map[any]any, v.Len())
		for iter := v.MapRange(); iter.Next(); {
			entries[iter.Key().Interface()] = iter.Value().Interface()
		}
		masked := maskKeys(entries, b.secrets.Mask, b.maskValue)
		if v.Type().Key().Kind() != reflect.String {
			return masked
		}
		out := make(map[string]any, len(masked))
		for key, nested := range masked {
			out[key.(string)] = nested
		}
		return out
	default:
		return value
	}
}

// maskKeys copies a map with masked string keys. Keys that would collide are
// numbered so no entry is lost.
func maskKeys[K comparable, V any](m map[K]V, mask func(string) string, value func(V) V) map[K]V {
	out := make(map[K]V, len(m))
	var hidden []K
	for key, v := range m {
		if text, ok := any(key).(string); ok && mask(text) != text {
			hidden = append(hidden, key)
			continue
		}
		out[key] = value(v)
	}
	// Sorting the originals keeps the numbering stable between runs.
	slices.SortFunc(hidden, func(a, b K) int { return cmp.Compare(fmt.Sprint(a), fmt.Sprint(b)) })
	for _, key := range hidden {
		base := mask(any(key).(string))
		name := base
		for n := 2; ; n++ {
			if _, taken := out[any(name).(K)]; !taken {
				break
			}
			name = fmt.Sprintf("%s (%d)", base, n)
		}
		out[any(name).(K)] = value(m[key])
	}
	return out
}
