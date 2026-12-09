package wire

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
)

func TestWriterHelloValidation(t *testing.T) {
	tests := []struct {
		name string
		arg  string
		id   string
		port int
		mode string
	}{
		{"empty name", "", testID, 5000, ModeChat},
		{"name with space", "bad name", testID, 5000, ModeChat},
		{"name too long", strings.Repeat("a", 33), testID, 5000, ModeChat},
		{"name with bar", "a|b", testID, 5000, ModeChat},
		{"short id", "bob", "abc", 5000, ModeChat},
		{"non-hex id", "bob", "zzzzzzzz", 5000, ModeChat},
		{"empty id", "bob", "", 5000, ModeChat},
		{"port zero", "bob", testID, 0, ModeChat},
		{"port too high", "bob", testID, 65536, ModeChat},
		{"bad mode", "bob", testID, 5000, "chat2"},
		{"empty mode", "bob", testID, 5000, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := NewWriter(&buf).Hello(tt.arg, tt.id, tt.port, tt.mode); !errors.Is(err, ErrMalformed) {
				t.Fatalf("Hello(%q, %q, %d, %q) = %v, want %v", tt.arg, tt.id, tt.port, tt.mode, err, ErrMalformed)
			}
			if buf.Len() != 0 {
				t.Fatalf("Hello wrote %q after rejecting the frame", buf.String())
			}
		})
	}
}

func TestWriterHelloRoundTripLowercasesID(t *testing.T) {
	var buf bytes.Buffer
	if err := NewWriter(&buf).Hello("bob", "89ABCDEF", 5001, ModeFile); err != nil {
		t.Fatalf("Hello(): %v", err)
	}
	if !strings.Contains(buf.String(), "|89abcdef|") {
		t.Fatalf("wire frame = %q, want a lowercase id", buf.String())
	}
	f, err := NewReader(&buf).Read()
	if err != nil {
		t.Fatalf("Read(): %v", err)
	}
	if f.ID != testOtherID || f.Port != 5001 || f.Mode != ModeFile {
		t.Fatalf("frame = %+v, want id %s, port 5001, mode file", f, testOtherID)
	}
}

func TestWriterMsgBoundary(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)

	// The cap is inclusive on both sides.
	if err := w.Msg(strings.Repeat("a", MaxMsg)); err != nil {
		t.Fatalf("Msg at MaxMsg: %v", err)
	}
	f, err := NewReader(&buf).Read()
	if err != nil {
		t.Fatalf("Read() at MaxMsg: %v", err)
	}
	if len(f.Text) != MaxMsg {
		t.Fatalf("text length = %d, want %d", len(f.Text), MaxMsg)
	}

	buf.Reset()
	if err := w.Msg(strings.Repeat("a", MaxMsg+1)); !errors.Is(err, ErrMsgTooLarge) {
		t.Fatalf("Msg at MaxMsg+1 = %v, want %v", err, ErrMsgTooLarge)
	}
	if buf.Len() != 0 {
		t.Fatalf("Msg wrote %d bytes after rejecting the frame", buf.Len())
	}
	if err := w.Msg("\xff"); !errors.Is(err, ErrMalformed) {
		t.Fatalf("Msg with invalid UTF-8 = %v, want %v", err, ErrMalformed)
	}
	if buf.Len() != 0 {
		t.Fatalf("Msg wrote %d bytes after rejecting invalid UTF-8", buf.Len())
	}
}

func TestWriterFileValidation(t *testing.T) {
	tests := []struct {
		name string
		file string
		size int64
		want error
	}{
		{"filename with slash", "a/b", 0, ErrBadFileName},
		{"filename with backslash", "a\\b", 0, ErrBadFileName},
		{"dot filename", ".", 0, ErrBadFileName},
		{"empty filename", "", 0, ErrBadFileName},
		{"filename too long", strings.Repeat("a", MaxFileName+1), 0, ErrBadFileName},
		{"negative size", "a.txt", -1, ErrMalformed},
		{"size too large", "a.txt", MaxFileSize + 1, ErrFileTooLarge},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			err := NewWriter(&buf).File(tt.file, tt.size, strings.NewReader(""), nil)
			if !errors.Is(err, tt.want) {
				t.Fatalf("File(%q, %d) = %v, want %v", tt.file, tt.size, err, tt.want)
			}
			if buf.Len() != 0 {
				t.Fatalf("File wrote %q after rejecting the frame", buf.String())
			}
		})
	}
}

func TestWriterFileZeroSizeRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	var progress [][2]int64
	err := NewWriter(&buf).File("empty.bin", 0, strings.NewReader(""), func(done, total int64) {
		progress = append(progress, [2]int64{done, total})
	})
	if err != nil {
		t.Fatalf("File(): %v", err)
	}
	if want := [][2]int64{{0, 0}}; len(progress) != 1 || progress[0] != want[0] {
		t.Fatalf("progress = %v, want %v", progress, want)
	}

	r := NewReader(&buf)
	f, err := r.Read()
	if err != nil {
		t.Fatalf("Read() header: %v", err)
	}
	if f.FileName != "empty.bin" || f.Size != 0 {
		t.Fatalf("frame = %+v, want empty.bin/0", f)
	}
	body, err := io.ReadAll(f.Body)
	if err != nil {
		t.Fatalf("read empty body: %v", err)
	}
	if len(body) != 0 {
		t.Fatalf("body = %q, want empty", body)
	}
	if _, err := r.Read(); !errors.Is(err, io.EOF) {
		t.Fatalf("Read() after the frame = %v, want %v", err, io.EOF)
	}
}

func TestWriterFileShortSource(t *testing.T) {
	var buf bytes.Buffer
	err := NewWriter(&buf).File("a.txt", 10, strings.NewReader("abcd"), nil)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("File() with a short source = %v, want %v", err, io.ErrUnexpectedEOF)
	}
}

func TestWriterFileProgressMonotonic(t *testing.T) {
	payload := bytes.Repeat([]byte("x"), 100<<10)
	var buf bytes.Buffer
	var calls int
	var lastDone int64
	err := NewWriter(&buf).File("big.bin", int64(len(payload)), bytes.NewReader(payload), func(done, total int64) {
		calls++
		if total != int64(len(payload)) {
			t.Errorf("progress total = %d, want %d", total, len(payload))
		}
		if done <= lastDone {
			t.Errorf("progress went from %d to %d, want strictly increasing", lastDone, done)
		}
		if done > total {
			t.Errorf("progress done = %d exceeds total = %d", done, total)
		}
		lastDone = done
	})
	if err != nil {
		t.Fatalf("File(): %v", err)
	}
	if calls == 0 {
		t.Fatal("progress was never reported")
	}
	if lastDone != int64(len(payload)) {
		t.Fatalf("final progress = %d, want %d", lastDone, len(payload))
	}

	r := NewReader(&buf)
	f, err := r.Read()
	if err != nil {
		t.Fatalf("Read() header: %v", err)
	}
	body, err := io.ReadAll(f.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if !bytes.Equal(body, payload) {
		t.Fatalf("round-tripped %d bytes, want %d identical bytes", len(body), len(payload))
	}
}

// Concurrent writers must never interleave inside a frame: every frame on the
// wire has to parse whole.
func TestWriterInterleavedFramesStayWhole(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)

	const n = 50
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < n; i++ {
			if err := w.Msg(fmt.Sprintf("m%d", i)); err != nil {
				t.Errorf("Msg(): %v", err)
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < n; i++ {
			if err := w.Bye(); err != nil {
				t.Errorf("Bye(): %v", err)
				return
			}
		}
	}()
	wg.Wait()

	r := NewReader(&buf)
	var msgs, byes int
	for {
		f, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("Read() after interleaved writes: %v", err)
		}
		switch f.Type {
		case TypeMsg:
			if !strings.HasPrefix(f.Text, "m") {
				t.Fatalf("msg = %q, want an m<index> payload", f.Text)
			}
			msgs++
		case TypeBye:
			byes++
		default:
			t.Fatalf("unexpected frame type %q", f.Type)
		}
	}
	if msgs != n || byes != n {
		t.Fatalf("parsed %d MSG and %d BYE frames, want %d each", msgs, byes, n)
	}
}
