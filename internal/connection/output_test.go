package connection

import "testing"

func TestBoundedBufferWithinLimit(t *testing.T) {
	b := newBoundedBuffer(10)
	b.Write([]byte("hello"))
	if got := b.String(); got != "hello" {
		t.Errorf("String() = %q, want %q", got, "hello")
	}
}

func TestBoundedBufferAtExactLimit(t *testing.T) {
	b := newBoundedBuffer(5)
	b.Write([]byte("hello"))
	if got := b.String(); got != "hello" {
		t.Errorf("String() = %q, want %q", got, "hello")
	}
}

func TestBoundedBufferTruncates(t *testing.T) {
	b := newBoundedBuffer(5)
	n, err := b.Write([]byte("hello world"))
	if err != nil || n != len("hello world") {
		t.Fatalf("Write() = (%d, %v), want (%d, nil) - a Writer must report it accepted every byte", n, err, len("hello world"))
	}
	want := "hello\n... [truncated 6 bytes]"
	if got := b.String(); got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

func TestBoundedBufferTruncatesAcrossMultipleWrites(t *testing.T) {
	b := newBoundedBuffer(5)
	b.Write([]byte("he"))
	b.Write([]byte("llo"))
	b.Write([]byte(" world"))
	want := "hello\n... [truncated 6 bytes]"
	if got := b.String(); got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}
