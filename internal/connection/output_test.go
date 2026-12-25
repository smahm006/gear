package connection

import "testing"

func TestBoundedBuffer(t *testing.T) {
	t.Run("exact limit", func(t *testing.T) {
		b := newBoundedBuffer(5)

		b.Write([]byte("hello"))

		if got := b.String(); got != "hello" {
			t.Errorf("String() = %q, want %q", got, "hello")
		}
	})

	t.Run("crosses the limit", func(t *testing.T) {
		b := newBoundedBuffer(5)

		for _, chunk := range []string{"he", "llo wor", "ld"} {
			n, err := b.Write([]byte(chunk))
			if err != nil || n != len(chunk) {
				t.Fatalf("Write(%q) = (%d, %v), want (%d, nil) - a Writer must report it accepted every byte", chunk, n, err, len(chunk))
			}
		}

		want := "hello\n... [truncated 6 bytes]"
		if got := b.String(); got != want {
			t.Errorf("String() = %q, want %q", got, want)
		}
	})
}
