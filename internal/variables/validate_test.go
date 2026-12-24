package variables

import "testing"

func TestIsReserved(t *testing.T) {
	for name, want := range map[string]bool{"item": true, "items": false, "gear_check_mode": true, "gear": false, "my_gear_var": false} {
		if got := IsReserved(name); got != want {
			t.Errorf("IsReserved(%q) = %v, want %v", name, got, want)
		}
	}
}
