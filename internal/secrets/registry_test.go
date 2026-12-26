package secrets

import (
	"fmt"
	"sync"
	"testing"
)

func TestRegistryMask(t *testing.T) {
	for _, tc := range []struct {
		name   string
		values []string
		text   string
		want   string
	}{
		{name: "nothing registered", text: "demo-token", want: "demo-token"},
		{name: "blank values", values: []string{"", "\r\n", "\n\n"}, text: "a\nb", want: "a\nb"},
		{name: "preserved spaces", values: []string{" pw\t"}, text: "[ pw\t] pw", want: "[********] pw"},
		{name: "outer line endings", values: []string{"\r\nfirst\nsecond\n"}, text: "\nfirst\nsecond\r\n", want: "\n********\r\n"},
		{name: "fragment of multiline", values: []string{"first\nsecond"}, text: "first", want: "first"},
		{name: "unicode", values: []string{"pässwörd-🔑"}, text: "é pässwörd-🔑 é", want: "é ******** é"},
		{name: "single character", values: []string{"a"}, text: "banana", want: "b********n********n********"},
		{name: "duplicates", values: []string{"abc", "abc\n"}, text: "abc.abc", want: "********.********"},
		{name: "containment", values: []string{"password", "password123"}, text: "password123", want: "********"},
		{name: "self overlap", values: []string{"aba"}, text: "ababa", want: "********"},
		{name: "partial overlap", values: []string{"abcd", "cdef"}, text: "xabcdefx", want: "x********x"},
		{name: "adjacency", values: []string{"abc", "xyz"}, text: "abcxyz", want: "********"},
		{name: "gap", values: []string{"abc", "xyz"}, text: "abc-xyz", want: "********-********"},
		{name: "inside a URL", values: []string{"demo-token"}, text: "postgres://admin:demo-token@localhost/app", want: "postgres://admin:********@localhost/app"},
		{name: "inserted marker", values: []string{"abc", "*"}, text: "abc", want: "********"},
		{name: "template syntax", values: []string{"{{admin}}"}, text: "pw={{admin}} admin", want: "pw=******** admin"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			registry := NewRegistry()
			for _, value := range tc.values {
				registry.Register(value)
			}

			got := registry.Mask(tc.text)

			if got != tc.want {
				t.Errorf("Mask(%q) with %q = %q, want %q", tc.text, tc.values, got, tc.want)
			}
		})
	}
}

func TestRegistryConcurrency(t *testing.T) {
	t.Run("register while masking", func(t *testing.T) {
		registry := NewRegistry()
		var wg sync.WaitGroup

		for i := range 50 {
			value := fmt.Sprintf("secret-%02d;", i)
			wg.Go(func() {
				registry.Register("shared")
				registry.Register(value)
				if got := registry.Mask(value); got != mask {
					t.Errorf("Mask(%q) after Register = %q, want %q", value, got, mask)
				}
			})
			wg.Go(func() { registry.Mask(value + "shared") })
		}
		wg.Wait()

		if got := registry.Mask("secret-00;shared|secret-49;"); got != mask+"|"+mask {
			t.Errorf("Mask after all registrations = %q", got)
		}
		if got := NewRegistry().Mask("shared"); got != "shared" {
			t.Errorf("fresh registry Mask = %q, want it untouched", got)
		}
	})
}
