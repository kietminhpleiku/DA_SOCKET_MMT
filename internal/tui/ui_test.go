package tui

import (
	"bytes"
	"strings"
	"sync"
	"testing"
)

// newQuietUI builds a UI without terminal goroutines so writes go to a buffer.
func newQuietUI(out *bytes.Buffer) *UI {
	return &UI{
		prompt: "> ",
		out:    out,
		editor: newLineEditor(),
		lines:  make(chan string, 1),
		done:   make(chan struct{}),
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestPrintfAfterCloseIsSuppressed(t *testing.T) {
	out := &bytes.Buffer{}
	u := newQuietUI(out)

	u.Printf("before close")
	u.Close()
	u.Printf("after close")
	u.Printf("second after close")
	u.SetPrompt("[peer]> ")

	got := out.String()
	if !strings.Contains(got, "before close") {
		t.Fatalf("output before close = %q, want it printed", got)
	}
	if strings.Contains(got, "after close") || strings.Contains(got, "second after close") {
		t.Fatalf("output after close = %q, want it suppressed", got)
	}
}

// The gate must also hold in raw mode, where Printf normally redraws a prompt.
func TestPrintfAfterCloseIsSuppressedInRawMode(t *testing.T) {
	out := &syncBuffer{}
	var restored bool
	u := &UI{
		prompt: "> ",
		out:    out,
		editor: newLineEditor(),
		lines:  make(chan string, 1),
		done:   make(chan struct{}),
		raw:    true,
		restore: func() {
			restored = true
		},
	}

	u.Printf("visible")
	u.Close()
	u.Printf("hidden")
	u.SetPrompt("[peer]> ")

	if !restored {
		t.Fatal("Close did not restore the terminal")
	}
	got := out.String()
	if !strings.Contains(got, "visible") {
		t.Fatalf("output before close = %q, want it printed", got)
	}
	if strings.Contains(got, "hidden") || strings.Contains(got, "[peer]>") {
		t.Fatalf("output after close = %q, want it suppressed", got)
	}
}

// Close stays idempotent: the terminal restore runs once.
func TestCloseRestoresOnce(t *testing.T) {
	out := &syncBuffer{}
	restores := 0
	u := &UI{
		prompt: "> ",
		out:    out,
		editor: newLineEditor(),
		lines:  make(chan string, 1),
		done:   make(chan struct{}),
		raw:    true,
		restore: func() {
			restores++
		},
	}

	u.Close()
	u.Close()
	if restores != 1 {
		t.Fatalf("restore ran %d times, want 1", restores)
	}
}
