package variables

import "testing"

func TestIsReserved(t *testing.T) {
	for _, tt := range []struct {
		name string
		want bool
	}{
		{name: "item", want: true},
		{name: "items", want: false},
		{name: "gear_check_mode", want: true},
		{name: "gear", want: false},
		{name: "my_gear_var", want: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			name := tt.name

			got := IsReserved(name)

			if got != tt.want {
				t.Errorf("IsReserved(%q) = %v, want %v", name, got, tt.want)
			}
		})
	}
}
